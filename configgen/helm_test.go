package configgen

import (
	"path/filepath"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/utils/envparse"
)

func TestWriteConfigMapWithoutHeader(t *testing.T) {
	g := Generator{EnvPrefix: "TEST", ConfigMapPath: filepath.Join(t.TempDir(), "configmap.yaml")}
	settings := []envparse.VarInfo{
		testSetting[string]("TEST_ADDR", ""),
		testSetting[string]("TEST_SECRET", testSensitiveTag),
	}

	assert.NilError(t, g.writeConfigMap(settings, map[string]any{"addr": ":9000", "secret": "hidden-secret"}))
	assert.Check(t, is.Equal(readFile(t, g.ConfigMapPath), "  TEST_ADDR: {{ dig \"addr\" \":9000\" .Values.config | quote }}\n"))
}

func TestWriteHelmValuesWithoutSecrets(t *testing.T) {
	g := Generator{EnvPrefix: "TEST", Defaults: &testCache{}, HelmValuesPath: filepath.Join(t.TempDir(), "values.yaml")}

	assert.NilError(t, g.Run())
	assert.Check(t, is.Equal(readFile(t, g.HelmValuesPath), "config:\n  ttl: 0s\n  verify: false\nsecretKeys: []\n"))
}

func TestNestedValues(t *testing.T) {
	g := Generator{EnvPrefix: "TEST"}
	settings := []envparse.VarInfo{
		testSetting[string]("TEST_ADDR", ""),
		testSetting[string]("TEST_SEARCH_INSTANCE", ""),
		testSetting[string]("TEST_SEARCH_APIKEY", testSensitiveTag),
		testSetting[time.Duration]("TEST_SEARCH_CACHE_TTL", ""),
		testSetting[string]("TEST_OTHER_NAME", ""),
	}
	values := map[string]any{
		"addr": ":9000",
		"search": map[string]any{
			"instance": "docs",
			"apikey":   "hidden-apikey",
			"cache":    map[string]any{"ttl": int(time.Minute)},
		},
		"other": map[string]any{"name": "other"},
	}

	assert.Check(t, is.DeepEqual(g.nestedValues("search", values, settings), map[string]any{
		"instance": "docs",
		"cache":    map[string]any{"ttl": "1m0s"},
	}))
}

func TestSetNested(t *testing.T) {
	tests := []struct {
		name     string
		values   map[string]any
		path     []string
		expected map[string]any
	}{
		{
			name:     "top level",
			values:   map[string]any{},
			path:     []string{"ttl"},
			expected: map[string]any{"ttl": "1m0s"},
		},
		{
			name:     "creates maps",
			values:   map[string]any{},
			path:     []string{"search", "cache", "ttl"},
			expected: map[string]any{"search": map[string]any{"cache": map[string]any{"ttl": "1m0s"}}},
		},
		{
			name:     "keeps siblings",
			values:   map[string]any{"cache": map[string]any{"verify": true}},
			path:     []string{"cache", "ttl"},
			expected: map[string]any{"cache": map[string]any{"verify": true, "ttl": "1m0s"}},
		},
		{
			name:     "replaces a value that is not a map",
			values:   map[string]any{"cache": "off"},
			path:     []string{"cache", "ttl"},
			expected: map[string]any{"cache": map[string]any{"ttl": "1m0s"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setNested(tt.values, tt.path, "1m0s")
			assert.Check(t, is.DeepEqual(tt.values, tt.expected))
		})
	}
}

func TestDigKeys(t *testing.T) {
	g := Generator{EnvPrefix: "TEST"}

	assert.Check(t, is.Equal(g.digKeys(testSetting[string]("TEST_ADDR", "")), `"addr"`))
	assert.Check(t, is.Equal(g.digKeys(testSetting[string]("TEST_SEARCH_CACHE_TTL", "")), `"search" "cache" "ttl"`))
}

func TestMapTemplate(t *testing.T) {
	g := Generator{EnvPrefix: "TEST", HelmValuesKey: "settings"}

	assert.Check(t, is.Equal(g.mapTemplate(testSetting[map[string]string]("TEST_LABELS", "")), `  {{- range $name, $value := dig "labels" (dict) .Values.settings }}
  TEST_LABELS_{{ upper $name }}: {{ $value | quote }}
  {{- end }}
`))
}

func TestValueTemplate(t *testing.T) {
	g := Generator{EnvPrefix: "TEST"}
	defaults := map[string]any{"addr": ":9000", "enabled": true, "scopes": []any{"read"}, "ttl": int(time.Minute)}

	tests := []struct {
		name     string
		setting  envparse.VarInfo
		expected string
	}{
		{name: "string", setting: testSetting[string]("TEST_ADDR", ""), expected: `{{ dig "addr" ":9000" .Values.config | quote }}`},
		{name: "missing string", setting: testSetting[string]("TEST_REGION", ""), expected: `{{ dig "region" "" .Values.config | quote }}`},
		{name: "bool", setting: testSetting[bool]("TEST_ENABLED", ""), expected: `{{ dig "enabled" true .Values.config | quote }}`},
		{name: "missing bool", setting: testSetting[bool]("TEST_VERIFY", ""), expected: `{{ dig "verify" false .Values.config | quote }}`},
		{name: "list", setting: testSetting[[]string]("TEST_SCOPES", ""), expected: `{{ dig "scopes" (list) .Values.config | join "," | quote }}`},
		{name: "duration", setting: testSetting[time.Duration]("TEST_TTL", ""), expected: `{{ dig "ttl" "1m0s" .Values.config | quote }}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.Equal(g.valueTemplate(tt.setting, defaults), tt.expected))
		})
	}
}

func TestHelmValue(t *testing.T) {
	tests := []struct {
		name     string
		setting  envparse.VarInfo
		value    any
		expected any
	}{
		{name: "value", setting: testSetting[string]("TEST_ADDR", ""), value: ":9000", expected: ":9000"},
		{name: "duration", setting: testSetting[time.Duration]("TEST_TTL", ""), value: int(time.Minute), expected: "1m0s"},
		{name: "missing string", setting: testSetting[string]("TEST_ADDR", ""), expected: ""},
		{name: "missing bool", setting: testSetting[bool]("TEST_ENABLED", ""), expected: false},
		{name: "missing list", setting: testSetting[[]string]("TEST_SCOPES", ""), expected: []string{}},
		{name: "missing map", setting: testSetting[map[string]string]("TEST_LABELS", ""), expected: map[string]any{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.DeepEqual(helmValue(tt.setting, tt.value), tt.expected))
		})
	}
}
