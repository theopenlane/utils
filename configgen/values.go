package configgen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/samber/lo"
	yaml "go.yaml.in/yaml/v3"

	"github.com/theopenlane/utils/envparse"
	"github.com/theopenlane/utils/jsonx"
	"github.com/theopenlane/utils/mapx"
)

// settingPath is a setting's key path, the env key without the prefix split on underscores
func (g Generator) settingPath(s envparse.VarInfo) []string {
	key := strings.TrimPrefix(s.Key, strings.ToUpper(g.prefix())+"_")

	return strings.Split(strings.ToLower(key), "_")
}

// settingValue is the setting's entry in values, nil when a key is missing
func (g Generator) settingValue(s envparse.VarInfo, values map[string]any) any {
	value, _ := mapx.ValueAtPath(values, strings.Join(g.settingPath(s), "."))

	return value
}

// splitSensitive separates the settings safe to write from the env keys of the sensitive ones
func splitSensitive(settings []envparse.VarInfo) ([]envparse.VarInfo, []string) {
	sensitive, plain := lo.FilterReject(settings, func(s envparse.VarInfo, _ int) bool {
		return isSensitive(s)
	})

	return plain, lo.Map(sensitive, func(s envparse.VarInfo, _ int) string {
		return secretKey(s)
	})
}

// entryKey is the env key of a map setting's entries
func entryKey(s envparse.VarInfo) string {
	return s.Key + "_<NAME>"
}

// secretKey is the env key a sensitive setting is set with, a map setting takes one key per entry
func secretKey(s envparse.VarInfo) string {
	if isMap(s) {
		return entryKey(s)
	}

	return s.Key
}

// durationValue is a duration setting's value as a string like 3h0m0s, any other value is unchanged
func durationValue(s envparse.VarInfo, value any) any {
	if !isDuration(s) {
		return value
	}

	n, ok := value.(int)
	if !ok {
		return value
	}

	return time.Duration(n).String()
}

// envValue formats a default the way the service reads it back from an env var, lists comma-separated
func envValue(s envparse.VarInfo, value any) string {
	switch v := durationValue(s, value).(type) {
	case nil:
		return ""
	case []any:
		items := lo.Map(v, func(item any, _ int) string {
			return fmt.Sprint(item)
		})

		return strings.Join(items, ",")
	default:
		return fmt.Sprint(v)
	}
}

// toValues is v as a map keyed by its json tags
func toValues(v any) (map[string]any, error) {
	return roundTripJSON[map[string]any](v)
}

// roundTripJSON is jsonx.RoundTrip but keeps integers as ints, by parsing the JSON as YAML
func roundTripJSON[T any](v any) (T, error) {
	var out T

	data, err := jsonx.ToRawMessage(v)
	if err != nil {
		return out, err
	}

	err = yaml.Unmarshal(data, &out)

	return out, err
}

// marshalYAML marshals v keyed by its json tags with yamlfmt's 2-space indent, so pre-commit leaves the output alone
func marshalYAML(v any) ([]byte, error) {
	obj, err := roundTripJSON[any](v)
	if err != nil {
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
