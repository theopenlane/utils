package configgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

type testCache struct {
	TTL    time.Duration `json:"ttl" koanf:"ttl"`
	Verify bool          `json:"verify" koanf:"verify"`
}

type testSearch struct {
	Instance  string    `json:"instance" koanf:"instance" default:"docs"`
	APIKey    string    `json:"apikey" koanf:"apikey" sensitive:"true"`
	Threshold float64   `json:"threshold" koanf:"threshold"`
	Cache     testCache `json:"cache" koanf:"cache"`
}

type testKey struct {
	Secret string `json:"secret" koanf:"secret" sensitive:"true"`
	Status string `json:"status" koanf:"status"`
}

type testAuth struct {
	Token string `json:"token" koanf:"token"`
}

type testConfig struct {
	Addr       string             `json:"addr" koanf:"addr" default:"127.0.0.1:9000" jsonschema_description:"Addr is the listen address\nuse :9000 to listen on every interface"`
	Enabled    bool               `json:"enabled" koanf:"enabled" default:"true"`
	Scopes     []string           `json:"scopes" koanf:"scopes"`
	Region     string             `json:"region" koanf:"region"`
	Secret     string             `json:"secret" koanf:"secret" sensitive:"true"`
	Search     testSearch         `json:"search" koanf:"search"`
	Labels     map[string]string  `json:"labels" koanf:"labels"`
	Regions    map[string]string  `json:"regions" koanf:"regions"`
	CallerKeys map[string]string  `json:"callerkeys" koanf:"callerkeys" sensitive:"true"`
	Keys       map[string]testKey `json:"keys" koanf:"keys"`
	Auth       testAuth           `json:"auth" koanf:"auth" sensitive:"true"`
	Ignored    string             `json:"ignored" koanf:"-"`
}

func testDefaults() *testConfig {
	return &testConfig{
		Addr:    "127.0.0.1:9000",
		Enabled: true,
		Scopes:  []string{"read", "write"},
		Region:  "us-east-1",
		Secret:  "hidden-secret",
		Search: testSearch{
			Instance:  "docs",
			APIKey:    "hidden-apikey",
			Threshold: 0.2,
			Cache:     testCache{TTL: 3 * time.Hour, Verify: true},
		},
		Labels:     map[string]string{"team": "docs", "app": "search"},
		CallerKeys: map[string]string{"core": "hidden-caller"},
		Keys:       map[string]testKey{"v1": {Secret: "hidden-key", Status: "active"}},
		Auth:       testAuth{Token: "hidden-token"},
	}
}

func testGenerator(dir string) Generator {
	return Generator{
		EnvPrefix:         "TEST",
		Defaults:          testDefaults(),
		JSONSchemaPath:    filepath.Join(dir, "schema", "config.json"),
		ExamplePath:       filepath.Join(dir, "config.example.yaml"),
		EnvExamplePath:    filepath.Join(dir, ".env.example"),
		ConfigMapPath:     filepath.Join(dir, "helm", "templates", "configmap.yaml"),
		HelmValuesPath:    filepath.Join(dir, "helm", "values.yaml"),
		HelmValuesComment: "generated, do not edit",
		HelmOverrides:     map[string]any{"addr": ":9000"},
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	assert.NilError(t, err)

	return string(data)
}

func TestRun(t *testing.T) {
	dir := t.TempDir()

	header := filepath.Join(dir, "configmap.tmpl")
	assert.NilError(t, os.WriteFile(header, []byte("# secrets: {{SECRETS}}\ndata:\n"), 0o600))

	g := testGenerator(dir)
	g.ConfigMapHeader = header

	assert.NilError(t, g.Run())

	schema := readFile(t, g.JSONSchemaPath)
	assert.Check(t, is.Contains(schema, `"addr"`))
	assert.Check(t, is.Contains(schema, `"search"`))
	assert.Check(t, !strings.Contains(schema, `"ignored"`))

	example := readFile(t, g.ExamplePath)
	assert.Check(t, is.Contains(example, "addr: 127.0.0.1:9000\n"))
	assert.Check(t, is.Contains(example, "region: us-east-1\n"))
	assert.Check(t, is.Contains(example, "scopes:\n  - read\n  - write\n"))
	assert.Check(t, is.Contains(example, "search:\n  apikey: \"\"\n  cache:\n    ttl: 10800000000000\n    verify: true\n  instance: docs\n  threshold: 0.2\n"))
	assert.Check(t, is.Contains(example, "keys:\n  v1:\n    secret: \"\"\n    status: active\n"))
	assert.Check(t, is.Contains(example, "auth:\n  token: \"\"\n"))

	env := readFile(t, g.EnvExamplePath)
	assert.Check(t, is.Equal(env, `TEST_ADDR="127.0.0.1:9000"
TEST_ENABLED="true"
TEST_SCOPES="read,write"
TEST_REGION="us-east-1"
# TEST_SECRET is sensitive and should be set securely
TEST_SECRET=""
TEST_SEARCH_INSTANCE="docs"
# TEST_SEARCH_APIKEY is sensitive and should be set securely
TEST_SEARCH_APIKEY=""
TEST_SEARCH_THRESHOLD="0.2"
TEST_SEARCH_CACHE_TTL="3h0m0s"
TEST_SEARCH_CACHE_VERIFY="true"
TEST_LABELS_APP="search"
TEST_LABELS_TEAM="docs"
# TEST_REGIONS_<NAME>=""
# TEST_CALLERKEYS_<NAME> is sensitive and should be set securely
# TEST_CALLERKEYS_<NAME>=""
# TEST_KEYS_<NAME> is sensitive and should be set securely
# TEST_KEYS_<NAME>=""
# TEST_AUTH_TOKEN is sensitive and should be set securely
TEST_AUTH_TOKEN=""
`))

	configMap := readFile(t, g.ConfigMapPath)
	assert.Check(t, is.Contains(configMap, "# secrets: TEST_SECRET, TEST_SEARCH_APIKEY, TEST_CALLERKEYS_<NAME>, TEST_KEYS_<NAME>, TEST_AUTH_TOKEN\ndata:\n"))
	assert.Check(t, is.Contains(configMap, `  TEST_ADDR: {{ dig "addr" "127.0.0.1:9000" .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_ENABLED: {{ dig "enabled" true .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_SCOPES: {{ dig "scopes" (list) .Values.config | join "," | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_REGION: {{ dig "region" "us-east-1" .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_SEARCH_INSTANCE: {{ dig "search" "instance" "docs" .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_SEARCH_CACHE_TTL: {{ dig "search" "cache" "ttl" "3h0m0s" .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  TEST_SEARCH_CACHE_VERIFY: {{ dig "search" "cache" "verify" true .Values.config | quote }}`))
	assert.Check(t, is.Contains(configMap, `  {{- range $name, $value := dig "labels" (dict) .Values.config }}
  TEST_LABELS_{{ upper $name }}: {{ $value | quote }}
  {{- end }}
`))

	for _, key := range []string{"TEST_SECRET", "TEST_SEARCH_APIKEY", "TEST_CALLERKEYS", "TEST_KEYS", "TEST_AUTH_TOKEN"} {
		assert.Check(t, !strings.Contains(configMap, "  "+key), key)
	}

	assert.Check(t, is.Equal(readFile(t, g.HelmValuesPath), `# generated, do not edit
config:
  # -- Addr is the listen address use :9000 to listen on every interface
  addr: :9000
  enabled: true
  scopes:
    - read
    - write
  region: us-east-1
  search:
    cache:
      ttl: 3h0m0s
      verify: true
    instance: docs
    threshold: 0.2
  labels:
    app: search
    team: docs
  regions: {}
secretKeys:
  - TEST_SECRET
  - TEST_SEARCH_APIKEY
  - TEST_CALLERKEYS_<NAME>
  - TEST_KEYS_<NAME>
  - TEST_AUTH_TOKEN
`))
}

func TestRunNeverWritesSecrets(t *testing.T) {
	g := testGenerator(t.TempDir())

	assert.NilError(t, g.Run())

	for _, path := range []string{g.JSONSchemaPath, g.ExamplePath, g.EnvExamplePath, g.ConfigMapPath, g.HelmValuesPath} {
		assert.Check(t, !strings.Contains(readFile(t, path), "hidden-"), path)
	}
}

func TestRunMergesNestedHelmOverrides(t *testing.T) {
	g := testGenerator(t.TempDir())
	g.HelmOverrides = map[string]any{"search": map[string]any{"instance": "chart", "cache": map[string]any{"ttl": time.Minute}}}

	assert.NilError(t, g.Run())

	assert.Check(t, is.Contains(readFile(t, g.HelmValuesPath), "  search:\n    cache:\n      ttl: 1m0s\n      verify: true\n    instance: chart\n    threshold: 0.2\n"))
}

func TestRunSkipsEmptyPaths(t *testing.T) {
	dir := t.TempDir()

	g := Generator{EnvPrefix: "TEST", Defaults: testDefaults(), EnvExamplePath: filepath.Join(dir, ".env.example")}

	assert.NilError(t, g.Run())

	entries, err := os.ReadDir(dir)
	assert.NilError(t, err)
	assert.Check(t, is.Len(entries, 1))
}

func TestRunHelmValuesKey(t *testing.T) {
	dir := t.TempDir()

	g := testGenerator(dir)
	g.HelmValuesKey = "settings"

	assert.NilError(t, g.Run())

	assert.Check(t, is.Contains(readFile(t, g.HelmValuesPath), "\nsettings:\n  # -- Addr is the listen address use :9000 to listen on every interface\n  addr: :9000\n"))
	assert.Check(t, is.Contains(readFile(t, g.ConfigMapPath), `{{ dig "addr" "127.0.0.1:9000" .Values.settings | quote }}`))
}

func TestRunInvalidDefaults(t *testing.T) {
	assert.Check(t, is.ErrorIs(Generator{Defaults: testConfig{}}.Run(), ErrInvalidDefaults))
	assert.Check(t, is.ErrorIs(Generator{}.Run(), ErrInvalidDefaults))
}

func TestRunMissingEnvPrefix(t *testing.T) {
	assert.Check(t, is.ErrorIs(Generator{Defaults: testDefaults()}.Run(), ErrMissingEnvPrefix))
}

func TestRunMissingConfigMapHeader(t *testing.T) {
	dir := t.TempDir()

	g := testGenerator(dir)
	g.ConfigMapHeader = filepath.Join(dir, "missing.tmpl")

	assert.Check(t, is.ErrorIs(g.Run(), os.ErrNotExist))
}

func TestPrefix(t *testing.T) {
	assert.Check(t, is.Equal(Generator{EnvPrefix: "TEST"}.prefix(), "TEST"))
	assert.Check(t, is.Equal(Generator{EnvPrefix: "TEST_"}.prefix(), "TEST"))
	assert.Check(t, is.Equal(Generator{EnvPrefix: "_"}.prefix(), ""))
}

func TestValuesKey(t *testing.T) {
	assert.Check(t, is.Equal(Generator{}.valuesKey(), "config"))
	assert.Check(t, is.Equal(Generator{HelmValuesKey: "settings"}.valuesKey(), "settings"))
}
