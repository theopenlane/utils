package configgen

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/utils/envparse"
)

type testEmbedded struct {
	testKey

	Password string `sensitive:"true"`
	Note     string
}

func TestWriteExampleConfig(t *testing.T) {
	g := Generator{
		Defaults:    &testSearch{Instance: "docs", APIKey: "hidden-apikey", Threshold: 0.2},
		ExamplePath: filepath.Join(t.TempDir(), "config.example.yaml"),
	}

	assert.NilError(t, g.writeExampleConfig())
	assert.Check(t, is.Equal(readFile(t, g.ExamplePath), "apikey: \"\"\ncache:\n  ttl: 0\n  verify: false\ninstance: docs\nthreshold: 0.2\n"))
}

func TestWriteEnvExample(t *testing.T) {
	g := Generator{EnvPrefix: "TEST", EnvExamplePath: filepath.Join(t.TempDir(), ".env.example")}
	settings := []envparse.VarInfo{
		testSetting[string]("TEST_ADDR", ""),
		testSetting[string]("TEST_SECRET", testSensitiveTag),
	}

	assert.NilError(t, g.writeEnvExample(settings, map[string]any{"addr": ":9000", "secret": "hidden-secret"}))
	assert.Check(t, is.Equal(readFile(t, g.EnvExamplePath), "TEST_ADDR=\":9000\"\n# TEST_SECRET is sensitive and should be set securely\nTEST_SECRET=\"\"\n"))
}

func TestEnvLines(t *testing.T) {
	tests := []struct {
		name     string
		setting  envparse.VarInfo
		value    any
		expected string
	}{
		{
			name:     "string is quoted",
			setting:  testSetting[string]("TEST_NAME", ""),
			value:    `say "hi"`,
			expected: `TEST_NAME="say \"hi\""` + "\n",
		},
		{
			name:     "missing value",
			setting:  testSetting[string]("TEST_NAME", ""),
			expected: "TEST_NAME=\"\"\n",
		},
		{
			name:     "duration",
			setting:  testSetting[time.Duration]("TEST_TTL", ""),
			value:    int(time.Minute),
			expected: "TEST_TTL=\"1m0s\"\n",
		},
		{
			name:     "sensitive",
			setting:  testSetting[string]("TEST_SECRET", testSensitiveTag),
			value:    "hidden-secret",
			expected: "# TEST_SECRET is sensitive and should be set securely\nTEST_SECRET=\"\"\n",
		},
		{
			name:     "sensitive map",
			setting:  testSetting[map[string]string]("TEST_KEYS", testSensitiveTag),
			value:    map[string]any{"core": "hidden-caller"},
			expected: "# TEST_KEYS_<NAME> is sensitive and should be set securely\n# TEST_KEYS_<NAME>=\"\"\n",
		},
		{
			name:     "map entries are sorted",
			setting:  testSetting[map[string]string]("TEST_LABELS", ""),
			value:    map[string]any{"team": "docs", "app": "search"},
			expected: "TEST_LABELS_APP=\"search\"\nTEST_LABELS_TEAM=\"docs\"\n",
		},
		{
			name:     "empty map",
			setting:  testSetting[map[string]string]("TEST_LABELS", ""),
			expected: "# TEST_LABELS_<NAME>=\"\"\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.Equal(envLines(tt.setting, tt.value), tt.expected))
		})
	}
}

func TestRedact(t *testing.T) {
	tests := []struct {
		name     string
		value    any
		typ      reflect.Type
		expected any
	}{
		{
			name:     "pointer to struct",
			value:    map[string]any{"secret": "hidden", "status": "active"},
			typ:      reflect.TypeFor[*testKey](),
			expected: map[string]any{"secret": "", "status": "active"},
		},
		{
			name:     "map entries",
			value:    map[string]any{"v1": map[string]any{"secret": "hidden", "status": "active"}},
			typ:      reflect.TypeFor[map[string]testKey](),
			expected: map[string]any{"v1": map[string]any{"secret": "", "status": "active"}},
		},
		{
			name:     "list entries",
			value:    []any{map[string]any{"secret": "hidden", "status": "active"}},
			typ:      reflect.TypeFor[[]testKey](),
			expected: []any{map[string]any{"secret": "", "status": "active"}},
		},
		{
			name:     "list value for another type",
			value:    []any{"read"},
			typ:      reflect.TypeFor[string](),
			expected: []any{"read"},
		},
		{
			name:     "plain value",
			value:    "docs",
			typ:      reflect.TypeFor[string](),
			expected: "docs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			redact(tt.value, tt.typ)
			assert.Check(t, is.DeepEqual(tt.value, tt.expected))
		})
	}
}

func TestRedactFields(t *testing.T) {
	values := map[string]any{"secret": "hidden", "status": "active", "Password": "hidden", "Note": "docs"}

	redactFields(values, reflect.TypeFor[testEmbedded]())
	assert.Check(t, is.DeepEqual(values, map[string]any{"secret": "", "status": "active", "Password": "", "Note": "docs"}))
}

func TestRedactFieldsMissingKey(t *testing.T) {
	values := map[string]any{"status": "active"}

	redactFields(values, reflect.TypeFor[testKey]())
	assert.Check(t, is.DeepEqual(values, map[string]any{"status": "active"}))
}
