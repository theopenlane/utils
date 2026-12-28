package configgen

import (
	"reflect"
	"strings"

	"github.com/samber/lo"

	"github.com/theopenlane/utils/envparse"
)

const (
	// koanfTag is the struct tag that names a setting
	koanfTag = "koanf"
	// skipper is the koanf tag value that leaves a field out
	skipper = "-"
	// sensitiveTag is the struct tag that marks a setting as a secret
	sensitiveTag = "sensitive"
	// secretKeysKey is the values.yaml key that lists the sensitive env keys
	secretKeysKey = "secretKeys"
	// secretsToken is replaced with the sensitive env keys in the ConfigMap header
	secretsToken = "{{SECRETS}}"
	// defaultValuesKey is the top-level key in values.yaml when HelmValuesKey is empty
	defaultValuesKey = "config"
	// ownerReadWrite is the file mode of the generated files
	ownerReadWrite = 0o600
	// ownerAll is the mode of the directories created for the generated files
	ownerAll = 0o700
	// yamlIndent is yamlfmt's indent, so pre-commit leaves generated YAML alone
	yamlIndent = 2
)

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
	// HelmOverrides are values that differ in the chart, merged into the defaults, e.g. addr: ":9000"
	HelmOverrides map[string]any
}

// Run writes every output whose path is set
func (g Generator) Run() error {
	t := reflect.TypeOf(g.Defaults)
	if t == nil || t.Kind() != reflect.Pointer || t.Elem().Kind() != reflect.Struct {
		return ErrInvalidDefaults
	}

	if g.prefix() == "" {
		return ErrMissingEnvPrefix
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

	if err := g.writeConfigMap(settings, values); err != nil {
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
	return lo.CoalesceOrEmpty(g.HelmValuesKey, defaultValuesKey)
}
