package configgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/invopop/jsonschema"
	yaml "go.yaml.in/yaml/v3"

	"github.com/theopenlane/utils/envparse"
)

const (
	koanfTag         = "koanf"
	skipper          = "-"
	defaultTag       = "default"
	sensitiveTag     = "sensitive"
	secretKeysKey    = "secretKeys"
	secretsToken     = "{{SECRETS}}"
	defaultValuesKey = "config"
	ownerReadWrite   = 0o600
	ownerAll         = 0o700
	// yamlIndent is yamlfmt's indent, so pre-commit leaves generated YAML alone
	yamlIndent = 2
)

// ErrInvalidDefaults is returned when Defaults is not a pointer to a struct
var ErrInvalidDefaults = errors.New("configgen: Defaults must be a pointer to a struct")

// Generator writes config artifacts from a config struct, skipping any output whose path is empty
type Generator struct {
	// EnvPrefix starts every env var, e.g. FASTLANE
	EnvPrefix string
	// Defaults is a pointer to the config with defaults already set
	Defaults any
	// CommentRepo is the module path passed to jsonschema AddGoComments
	CommentRepo string
	// CommentPackages are the packages whose Go comments become schema descriptions
	CommentPackages []string
	// JSONSchemaPath is where the JSON schema is written
	JSONSchemaPath string
	// ExamplePath is where the example YAML config is written
	ExamplePath string
	// EnvExamplePath is where the .env.example is written
	EnvExamplePath string
	// ConfigMapHeader is the ConfigMap template header, with {{SECRETS}} replaced by the sensitive env keys
	ConfigMapHeader string
	// ConfigMapPath is where the helm ConfigMap template is written
	ConfigMapPath string
	// HelmValuesPath is where the helm values are written
	HelmValuesPath string
	// HelmValuesKey is the top-level key in values.yaml, default config
	HelmValuesKey string
	// HelmValuesComment is written as a comment on the first line of values.yaml when set
	HelmValuesComment string
	// HelmOverrides are top-level values that differ in the chart, e.g. addr: ":9000"
	HelmOverrides map[string]any
}

// Run writes every output whose path is set
func (g Generator) Run() error {
	t := reflect.TypeOf(g.Defaults)
	if t == nil || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return ErrInvalidDefaults
	}

	schema, err := g.schema(t.Elem())
	if err != nil {
		return err
	}

	settings, err := envparse.Config{FieldTagName: koanfTag, Skipper: skipper}.GatherEnvInfo(g.prefix(), reflect.New(t.Elem()).Interface())
	if err != nil {
		return err
	}

	values, err := toValues(g.Defaults)
	if err != nil {
		return err
	}

	if err := g.writeJSONSchema(schema); err != nil {
		return err
	}

	if err := g.writeExampleConfig(); err != nil {
		return err
	}

	if err := g.writeEnvExample(settings, values); err != nil {
		return err
	}

	if err := g.writeConfigMap(settings); err != nil {
		return err
	}

	return g.writeHelmValues(schema, settings, values)
}

// prefix is EnvPrefix without a trailing underscore
func (g Generator) prefix() string {
	return strings.TrimSuffix(g.EnvPrefix, "_")
}

// valuesKey is the top-level key the config sits under in values.yaml
func (g Generator) valuesKey() string {
	if g.HelmValuesKey == "" {
		return defaultValuesKey
	}

	return g.HelmValuesKey
}

// schema reflects the config type, with Go comments as descriptions when CommentPackages is set
func (g Generator) schema(t reflect.Type) (*jsonschema.Schema, error) {
	r := jsonschema.Reflector{ExpandedStruct: true, FieldNameTag: koanfTag, RequiredFromJSONSchemaTags: true}

	for _, pkg := range g.CommentPackages {
		if err := r.AddGoComments(g.CommentRepo, pkg); err != nil {
			return nil, fmt.Errorf("adding go comments for %s: %w", pkg, err)
		}
	}

	return r.Reflect(reflect.New(t).Interface()), nil
}

func (g Generator) writeJSONSchema(schema *jsonschema.Schema) error {
	if g.JSONSchemaPath == "" {
		return nil
	}

	data, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return err
	}

	return writeFile(g.JSONSchemaPath, append(data, '\n'))
}

// writeExampleConfig writes the defaults as YAML, keyed by the json tags
func (g Generator) writeExampleConfig() error {
	if g.ExamplePath == "" {
		return nil
	}

	data, err := marshalYAML(g.Defaults)
	if err != nil {
		return err
	}

	return writeFile(g.ExamplePath, data)
}

// writeEnvExample writes one KEY="default" line per setting, leaving sensitive settings empty
func (g Generator) writeEnvExample(settings []envparse.VarInfo, values map[string]any) error {
	if g.EnvExamplePath == "" {
		return nil
	}

	var out strings.Builder

	for _, s := range settings {
		if isSensitive(s) {
			fmt.Fprintf(&out, "# %s is sensitive and should be set securely\n%s=\"\"\n", s.Key, s.Key)

			continue
		}

		fmt.Fprintf(&out, "%s=%s\n", s.Key, strconv.Quote(envValue(s, lookup(values, g.settingPath(s)))))
	}

	return writeFile(g.EnvExamplePath, []byte(out.String()))
}

// writeConfigMap appends one env entry per setting to the header, leaving out sensitive settings, which belong in a Secret
func (g Generator) writeConfigMap(settings []envparse.VarInfo) error {
	if g.ConfigMapPath == "" {
		return nil
	}

	var header []byte

	if g.ConfigMapHeader != "" {
		var err error

		header, err = os.ReadFile(g.ConfigMapHeader)
		if err != nil {
			return err
		}
	}

	var (
		data    strings.Builder
		secrets []string
	)

	for _, s := range settings {
		if isSensitive(s) {
			secrets = append(secrets, s.Key)

			continue
		}

		fmt.Fprintf(&data, "  %s: %s\n", s.Key, g.valueTemplate(s))
	}

	out := strings.ReplaceAll(string(header), secretsToken, strings.Join(secrets, ", "))

	return writeFile(g.ConfigMapPath, []byte(out+data.String()))
}

// writeHelmValues writes the chart's config values, with the field comments for helm-docs, and the env keys of the sensitive settings, which the chart loads from a Secret
func (g Generator) writeHelmValues(schema *jsonschema.Schema, settings []envparse.VarInfo, defaults map[string]any) error {
	if g.HelmValuesPath == "" {
		return nil
	}

	values := make(map[string]any, len(defaults)+len(g.HelmOverrides))
	for k, v := range defaults {
		values[k] = v
	}

	for k, v := range g.HelmOverrides {
		values[k] = v
	}

	var (
		out     strings.Builder
		secrets []string
		written []string
	)

	if g.HelmValuesComment != "" {
		fmt.Fprintf(&out, "# %s\n", g.HelmValuesComment)
	}

	fmt.Fprintf(&out, "%s:\n", g.valuesKey())

	for _, s := range settings {
		if isSensitive(s) {
			secrets = append(secrets, s.Key)

			continue
		}

		path := g.settingPath(s)
		key := path[0]

		var value any

		switch {
		case len(path) == 1:
			value = values[key]
			if value == nil && s.Type.Kind() == reflect.Slice {
				value = []string{}
			}
		case slices.Contains(written, key):
			continue
		default:
			// a nested struct is written once as a block of its settings
			written = append(written, key)
			value = g.nestedValues(key, values, settings)
		}

		line, err := marshalYAML(map[string]any{key: value})
		if err != nil {
			return err
		}

		if property, ok := schema.Properties.Get(key); ok && property.Description != "" {
			fmt.Fprintf(&out, "  # -- %s\n", property.Description)
		}

		// nest every line under the values key, not only the first
		fmt.Fprintf(&out, "  %s\n", strings.ReplaceAll(strings.TrimSuffix(string(line), "\n"), "\n", "\n  "))
	}

	keys, err := marshalYAML(map[string]any{secretKeysKey: secrets})
	if err != nil {
		return err
	}

	out.Write(keys)

	return writeFile(g.HelmValuesPath, []byte(out.String()))
}

// settingPath is a setting's key path, the env key without the prefix split on underscores
func (g Generator) settingPath(s envparse.VarInfo) []string {
	key := s.Key
	if p := g.prefix(); p != "" {
		key = strings.TrimPrefix(key, p+"_")
	}

	return strings.Split(strings.ToLower(key), "_")
}

// nestedValues is the defaults of the nested struct at key, leaving out its sensitive settings, which belong in a Secret
func (g Generator) nestedValues(key string, values map[string]any, settings []envparse.VarInfo) map[string]any {
	defaults, _ := values[key].(map[string]any)
	out := map[string]any{}

	for _, s := range settings {
		path := g.settingPath(s)
		if len(path) != 2 || path[0] != key || isSensitive(s) {
			continue
		}

		out[path[1]] = defaults[path[1]]
	}

	return out
}

// valueTemplate reads the setting from the chart values with dig, so false and empty values in values.yaml are kept
func (g Generator) valueTemplate(s envparse.VarInfo) string {
	path := g.settingPath(s)

	keys := make([]string, len(path))
	for i, k := range path {
		keys[i] = strconv.Quote(k)
	}

	lookupKeys := strings.Join(keys, " ")
	root := ".Values." + g.valuesKey()
	def := s.Tags.Get(defaultTag)

	switch s.Type.Kind() {
	case reflect.Slice:
		return fmt.Sprintf("{{ dig %s (list) %s | join \",\" | quote }}", lookupKeys, root)
	case reflect.Bool:
		if def == "" {
			def = "false"
		}

		return fmt.Sprintf("{{ dig %s %s %s | quote }}", lookupKeys, def, root)
	default:
		return fmt.Sprintf("{{ dig %s %s %s | quote }}", lookupKeys, strconv.Quote(def), root)
	}
}

func isSensitive(s envparse.VarInfo) bool {
	return s.Tags.Get(sensitiveTag) == "true"
}

// toValues is v as a map keyed by its json tags
func toValues(v any) (map[string]any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	values := map[string]any{}
	if err := yaml.Unmarshal(data, &values); err != nil {
		return nil, err
	}

	return values, nil
}

// lookup walks values along path, returning nil when a key is missing
func lookup(values map[string]any, path []string) any {
	var current any = values

	for _, k := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}

		current = m[k]
	}

	return current
}

// envValue formats a default the way the service reads it back from an env var, lists comma-separated
func envValue(s envparse.VarInfo, value any) string {
	if s.Type == reflect.TypeFor[time.Duration]() {
		if n, ok := value.(int); ok {
			return time.Duration(n).String()
		}
	}

	switch v := value.(type) {
	case nil:
		return ""
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			items[i] = fmt.Sprint(item)
		}

		return strings.Join(items, ",")
	case map[string]any:
		data, err := json.Marshal(v)
		if err != nil {
			return ""
		}

		return string(data)
	default:
		return fmt.Sprint(v)
	}
}

// marshalYAML marshals v keyed by its json tags with yamlfmt's 2-space indent, so pre-commit leaves the output alone
func marshalYAML(v any) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	var obj any
	if err := yaml.Unmarshal(data, &obj); err != nil {
		return nil, err
	}

	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(yamlIndent)

	if err := enc.Encode(obj); err != nil {
		return nil, err
	}

	if err := enc.Close(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// writeFile writes data to path, creating its directory first
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), ownerAll); err != nil {
		return err
	}

	// #nosec G306 G703 - the path comes from the caller's generator config
	return os.WriteFile(path, data, ownerReadWrite)
}
