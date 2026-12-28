package configgen

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/invopop/jsonschema"
	"github.com/samber/lo"

	"github.com/theopenlane/utils/envparse"
	"github.com/theopenlane/utils/mapx"
)

// writeConfigMap appends one env entry per setting to the header, leaving out sensitive settings, which belong in a Secret
func (g Generator) writeConfigMap(settings []envparse.VarInfo, defaults map[string]any) error {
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

	plain, secrets := splitSensitive(settings)

	var data strings.Builder

	for _, s := range plain {
		if isMap(s) {
			data.WriteString(g.mapTemplate(s))

			continue
		}

		fmt.Fprintf(&data, "  %s: %s\n", s.Key, g.valueTemplate(s, defaults))
	}

	out := strings.ReplaceAll(string(header), secretsToken, strings.Join(secrets, ", "))

	return writeFile(g.ConfigMapPath, []byte(out+data.String()))
}

// writeHelmValues writes the chart's config values, with the field comments for helm-docs, and the env keys of the sensitive settings, which the chart loads from a Secret
func (g Generator) writeHelmValues(schema *jsonschema.Schema, settings []envparse.VarInfo, defaults map[string]any) error {
	if g.HelmValuesPath == "" {
		return nil
	}

	overrides, err := toValues(g.HelmOverrides)
	if err != nil {
		return err
	}

	values := mapx.DeepMergeMapAny(defaults, overrides)
	plain, secrets := splitSensitive(settings)

	var (
		out     strings.Builder
		written []string
	)

	if g.HelmValuesComment != "" {
		fmt.Fprintf(&out, "# %s\n", g.HelmValuesComment)
	}

	fmt.Fprintf(&out, "%s:\n", g.valuesKey())

	for _, s := range plain {
		path := g.settingPath(s)
		key := path[0]

		var value any

		switch {
		case len(path) == 1:
			value = helmValue(s, values[key])
		case slices.Contains(written, key):
			continue
		default:
			// a nested struct is written once as a block of its settings
			written = append(written, key)
			value = g.nestedValues(key, values, plain)
		}

		line, err := marshalYAML(map[string]any{key: value})
		if err != nil {
			return err
		}

		if property, ok := schema.Properties.Get(key); ok && property.Description != "" {
			fmt.Fprintf(&out, "  # -- %s\n", strings.Join(strings.Fields(property.Description), " "))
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

// nestedValues is the defaults of the nested struct at key, leaving out its sensitive settings, which belong in a Secret
func (g Generator) nestedValues(key string, values map[string]any, settings []envparse.VarInfo) map[string]any {
	out := map[string]any{}

	for _, s := range settings {
		path := g.settingPath(s)
		if len(path) == 1 || path[0] != key || isSensitive(s) {
			continue
		}

		setNested(out, path[1:], helmValue(s, g.settingValue(s, values)))
	}

	return out
}

// setNested sets the value at path, creating the maps in between
func setNested(values map[string]any, path []string, value any) {
	last := len(path) - 1

	for _, k := range path[:last] {
		child := mapx.Value[map[string]any](values, k)
		if child == nil {
			child = map[string]any{}
			values[k] = child
		}

		values = child
	}

	values[path[last]] = value
}

// digKeys is a setting's path as quoted dig arguments
func (g Generator) digKeys(s envparse.VarInfo) string {
	keys := lo.Map(g.settingPath(s), func(k string, _ int) string {
		return strconv.Quote(k)
	})

	return strings.Join(keys, " ")
}

// mapTemplate writes one env var per entry of a map setting, which the service reads back as the map's keys
func (g Generator) mapTemplate(s envparse.VarInfo) string {
	return fmt.Sprintf("  {{- range $name, $value := dig %s (dict) .Values.%s }}\n  %s_{{ upper $name }}: {{ $value | quote }}\n  {{- end }}\n", g.digKeys(s), g.valuesKey(), s.Key)
}

// valueTemplate reads the setting from the chart values with dig, so false and empty values in values.yaml are kept
func (g Generator) valueTemplate(s envparse.VarInfo, defaults map[string]any) string {
	lookupKeys := g.digKeys(s)
	root := ".Values." + g.valuesKey()
	def := envValue(s, g.settingValue(s, defaults))

	switch s.Type.Kind() {
	case reflect.Slice:
		return fmt.Sprintf("{{ dig %s (list) %s | join \",\" | quote }}", lookupKeys, root)
	case reflect.Bool:
		return fmt.Sprintf("{{ dig %s %s %s | quote }}", lookupKeys, lo.CoalesceOrEmpty(def, "false"), root)
	default:
		return fmt.Sprintf("{{ dig %s %s %s | quote }}", lookupKeys, strconv.Quote(def), root)
	}
}

// helmValue is a setting's entry in values.yaml, with an empty value of its type when it has no default
func helmValue(s envparse.VarInfo, value any) any {
	if value != nil {
		return durationValue(s, value)
	}

	switch s.Type.Kind() {
	case reflect.Slice:
		return []string{}
	case reflect.Map:
		return map[string]any{}
	default:
		return reflect.Zero(s.Type).Interface()
	}
}
