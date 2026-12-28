package configgen

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/theopenlane/utils/envparse"
	"github.com/theopenlane/utils/jsonx"
)

// writeExampleConfig writes the defaults as YAML, keyed by the json tags, leaving sensitive settings empty
func (g Generator) writeExampleConfig() error {
	if g.ExamplePath == "" {
		return nil
	}

	values, err := toValues(g.Defaults)
	if err != nil {
		return err
	}

	redact(values, reflect.TypeOf(g.Defaults))

	data, err := marshalYAML(values)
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
		out.WriteString(envLines(s, g.settingValue(s, values)))
	}

	return writeFile(g.EnvExamplePath, []byte(out.String()))
}

// envLines is a setting's .env.example lines, a map setting takes one per entry
func envLines(s envparse.VarInfo, value any) string {
	switch {
	case isSensitive(s) && isMap(s):
		return fmt.Sprintf("# %s is sensitive and should be set securely\n# %s=\"\"\n", secretKey(s), secretKey(s))
	case isSensitive(s):
		return fmt.Sprintf("# %s is sensitive and should be set securely\n%s=\"\"\n", s.Key, s.Key)
	case !isMap(s):
		return fmt.Sprintf("%s=%s\n", s.Key, strconv.Quote(envValue(s, value)))
	}

	entries, _ := value.(map[string]any)
	if len(entries) == 0 {
		return fmt.Sprintf("# %s=\"\"\n", entryKey(s))
	}

	var out strings.Builder

	for _, name := range slices.Sorted(maps.Keys(entries)) {
		fmt.Fprintf(&out, "%s_%s=%s\n", s.Key, strings.ToUpper(name), strconv.Quote(fmt.Sprint(entries[name])))
	}

	return out.String()
}

// redact zeroes the sensitive fields in value, which is a t decoded from JSON
func redact(value any, t reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	switch v := value.(type) {
	case []any:
		if t.Kind() != reflect.Slice && t.Kind() != reflect.Array {
			return
		}

		for _, item := range v {
			redact(item, t.Elem())
		}
	case map[string]any:
		switch t.Kind() {
		case reflect.Map:
			for _, item := range v {
				redact(item, t.Elem())
			}
		case reflect.Struct:
			redactFields(v, t)
		}
	}
}

// redactFields zeroes the sensitive fields of the struct type t in values, which is keyed by the json tags
func redactFields(values map[string]any, t reflect.Type) {
	for f := range t.Fields() {
		name := jsonx.TagName(f.Tag)

		if f.Anonymous && name == "" {
			redact(values, f.Type)

			continue
		}

		if name == "" {
			name = f.Name
		}

		value, ok := values[name]

		switch {
		case !ok:
			continue
		case hasSensitiveTag(f.Tag):
			values[name] = reflect.Zero(f.Type).Interface()
		default:
			redact(value, f.Type)
		}
	}
}
