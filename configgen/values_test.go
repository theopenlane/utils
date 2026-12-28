package configgen

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/utils/envparse"
)

func TestSettingPath(t *testing.T) {
	setting := testSetting[time.Duration]("TEST_SEARCH_CACHE_TTL", "")
	expected := []string{"search", "cache", "ttl"}

	for _, prefix := range []string{"TEST", "TEST_", "test"} {
		assert.Check(t, is.DeepEqual(Generator{EnvPrefix: prefix}.settingPath(setting), expected), prefix)
	}
}

func TestSettingValue(t *testing.T) {
	g := Generator{EnvPrefix: "TEST"}
	values := map[string]any{"addr": ":9000", "search": map[string]any{"instance": "docs"}}

	assert.Check(t, is.Equal(g.settingValue(testSetting[string]("TEST_ADDR", ""), values), ":9000"))
	assert.Check(t, is.Equal(g.settingValue(testSetting[string]("TEST_SEARCH_INSTANCE", ""), values), "docs"))
	assert.Check(t, is.Nil(g.settingValue(testSetting[string]("TEST_SEARCH_MISSING", ""), values)))
	assert.Check(t, is.Nil(g.settingValue(testSetting[string]("TEST_ADDR_NESTED", ""), values)))
}

func TestSplitSensitive(t *testing.T) {
	plain, secrets := splitSensitive([]envparse.VarInfo{
		testSetting[string]("TEST_SECRET", testSensitiveTag),
		testSetting[string]("TEST_ADDR", ""),
		testSetting[map[string]testKey]("TEST_KEYS", ""),
	})

	assert.Assert(t, is.Len(plain, 1))
	assert.Check(t, is.Equal(plain[0].Key, "TEST_ADDR"))
	assert.Check(t, is.DeepEqual(secrets, []string{"TEST_SECRET", "TEST_KEYS_<NAME>"}))
}

func TestEntryKey(t *testing.T) {
	assert.Check(t, is.Equal(entryKey(testSetting[map[string]string]("TEST_LABELS", "")), "TEST_LABELS_<NAME>"))
}

func TestSecretKey(t *testing.T) {
	assert.Check(t, is.Equal(secretKey(testSetting[string]("TEST_SECRET", "")), "TEST_SECRET"))
	assert.Check(t, is.Equal(secretKey(testSetting[map[string]string]("TEST_KEYS", "")), "TEST_KEYS_<NAME>"))
}

func TestDurationValue(t *testing.T) {
	duration := testSetting[time.Duration]("TEST_TTL", "")

	assert.Check(t, is.Equal(durationValue(duration, int(3*time.Hour)), "3h0m0s"))
	assert.Check(t, is.Equal(durationValue(testSetting[*time.Duration]("TEST_TTL", ""), int(time.Minute)), "1m0s"))
	assert.Check(t, is.Equal(durationValue(duration, "1h"), "1h"))
	assert.Check(t, is.Nil(durationValue(duration, nil)))
	assert.Check(t, is.Equal(durationValue(testSetting[int]("TEST_LIMIT", ""), 5), 5))
}

func TestEnvValue(t *testing.T) {
	tests := []struct {
		name     string
		setting  envparse.VarInfo
		value    any
		expected string
	}{
		{name: "nil", setting: testSetting[string]("TEST_ADDR", "")},
		{name: "string", setting: testSetting[string]("TEST_ADDR", ""), value: ":9000", expected: ":9000"},
		{name: "bool", setting: testSetting[bool]("TEST_ENABLED", ""), value: true, expected: "true"},
		{name: "float", setting: testSetting[float64]("TEST_THRESHOLD", ""), value: 0.2, expected: "0.2"},
		{name: "large integer", setting: testSetting[int]("TEST_LIMIT", ""), value: 1000000, expected: "1000000"},
		{name: "list", setting: testSetting[[]string]("TEST_SCOPES", ""), value: []any{"read", 1}, expected: "read,1"},
		{name: "empty list", setting: testSetting[[]string]("TEST_SCOPES", ""), value: []any{}},
		{name: "duration", setting: testSetting[time.Duration]("TEST_TTL", ""), value: int(time.Minute), expected: "1m0s"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.Equal(envValue(tt.setting, tt.value), tt.expected))
		})
	}
}

func TestToValues(t *testing.T) {
	values, err := toValues(testSearch{Instance: "docs", Threshold: 0.2, Cache: testCache{TTL: 3 * time.Hour, Verify: true}})
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual(values, map[string]any{
		"instance":  "docs",
		"apikey":    "",
		"threshold": 0.2,
		"cache":     map[string]any{"ttl": int(3 * time.Hour), "verify": true},
	}))
}

func TestToValuesNilMap(t *testing.T) {
	values, err := toValues(map[string]any(nil))
	assert.NilError(t, err)
	assert.Check(t, is.Len(values, 0))
}

func TestToValuesNotAnObject(t *testing.T) {
	_, err := toValues("docs")
	assert.Check(t, is.ErrorContains(err, "cannot unmarshal"))
}

func TestRoundTripJSON(t *testing.T) {
	limits, err := roundTripJSON[any](map[string]int{"limit": 1000000})
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual(limits, map[string]any{"limit": 1000000}))

	_, err = roundTripJSON[any](make(chan int))
	assert.Check(t, is.ErrorContains(err, "unsupported type"))
}

func TestMarshalYAML(t *testing.T) {
	data, err := marshalYAML(map[string]any{"limit": 1000000, "scopes": []string{"read"}, "cache": testCache{TTL: time.Minute}})
	assert.NilError(t, err)
	assert.Check(t, is.Equal(string(data), "cache:\n  ttl: 60000000000\n  verify: false\nlimit: 1000000\nscopes:\n  - read\n"))

	_, err = marshalYAML(make(chan int))
	assert.Check(t, is.ErrorContains(err, "unsupported type"))
}

func TestWriteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dir", "config.yaml")

	assert.NilError(t, writeFile(path, []byte("first")))
	assert.NilError(t, writeFile(path, []byte("second")))
	assert.Check(t, is.Equal(readFile(t, path), "second"))

	info, err := os.Stat(path)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(info.Mode().Perm(), os.FileMode(ownerReadWrite)))
}
