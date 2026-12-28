package configgen

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testSearch struct {
	Instance  string  `json:"instance" koanf:"instance" default:"docs"`
	APIKey    string  `json:"apikey" koanf:"apikey" sensitive:"true"`
	Threshold float64 `json:"threshold" koanf:"threshold"`
}

type testConfig struct {
	Addr    string     `json:"addr" koanf:"addr" default:"127.0.0.1:9000"`
	Enabled bool       `json:"enabled" koanf:"enabled" default:"true"`
	Scopes  []string   `json:"scopes" koanf:"scopes"`
	Region  string     `json:"region" koanf:"region"`
	Secret  string     `json:"secret" koanf:"secret" sensitive:"true"`
	Search  testSearch `json:"search" koanf:"search"`
	Ignored string     `json:"ignored" koanf:"-"`
}

func testDefaults() *testConfig {
	return &testConfig{
		Addr:    "127.0.0.1:9000",
		Enabled: true,
		Scopes:  []string{"read", "write"},
		Region:  "us-east-1",
		Search:  testSearch{Instance: "docs", Threshold: 0.2},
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
	require.NoError(t, err)

	return string(data)
}

func TestRun(t *testing.T) {
	dir := t.TempDir()

	header := filepath.Join(dir, "configmap.tmpl")
	require.NoError(t, os.WriteFile(header, []byte("# secrets: {{SECRETS}}\ndata:\n"), 0o600))

	g := testGenerator(dir)
	g.ConfigMapHeader = header

	require.NoError(t, g.Run())

	schema := readFile(t, g.JSONSchemaPath)
	assert.Contains(t, schema, `"addr"`)
	assert.Contains(t, schema, `"search"`)
	assert.NotContains(t, schema, `"ignored"`)

	example := readFile(t, g.ExamplePath)
	assert.Contains(t, example, "addr: 127.0.0.1:9000\n")
	assert.Contains(t, example, "region: us-east-1\n")
	assert.Contains(t, example, "scopes:\n  - read\n  - write\n")
	assert.Contains(t, example, "search:\n  apikey: \"\"\n  instance: docs\n  threshold: 0.2\n")

	env := readFile(t, g.EnvExamplePath)
	assert.Equal(t, `TEST_ADDR="127.0.0.1:9000"
TEST_ENABLED="true"
TEST_SCOPES="read,write"
TEST_REGION="us-east-1"
# TEST_SECRET is sensitive and should be set securely
TEST_SECRET=""
TEST_SEARCH_INSTANCE="docs"
# TEST_SEARCH_APIKEY is sensitive and should be set securely
TEST_SEARCH_APIKEY=""
TEST_SEARCH_THRESHOLD="0.2"
`, env)

	configMap := readFile(t, g.ConfigMapPath)
	assert.Contains(t, configMap, "# secrets: TEST_SECRET, TEST_SEARCH_APIKEY\ndata:\n")
	assert.Contains(t, configMap, `  TEST_ADDR: {{ dig "addr" "127.0.0.1:9000" .Values.config | quote }}`)
	assert.Contains(t, configMap, `  TEST_ENABLED: {{ dig "enabled" true .Values.config | quote }}`)
	assert.Contains(t, configMap, `  TEST_SCOPES: {{ dig "scopes" (list) .Values.config | join "," | quote }}`)
	assert.Contains(t, configMap, `  TEST_SEARCH_INSTANCE: {{ dig "search" "instance" "docs" .Values.config | quote }}`)
	assert.NotContains(t, configMap, "TEST_SECRET:")
	assert.NotContains(t, configMap, "TEST_SEARCH_APIKEY:")

	assert.Equal(t, `# generated, do not edit
config:
  addr: :9000
  enabled: true
  scopes:
    - read
    - write
  region: us-east-1
  search:
    instance: docs
    threshold: 0.2
secretKeys:
  - TEST_SECRET
  - TEST_SEARCH_APIKEY
`, readFile(t, g.HelmValuesPath))
}

func TestRunSkipsEmptyPaths(t *testing.T) {
	dir := t.TempDir()

	g := Generator{EnvPrefix: "TEST", Defaults: testDefaults(), EnvExamplePath: filepath.Join(dir, ".env.example")}

	require.NoError(t, g.Run())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestRunHelmValuesKey(t *testing.T) {
	dir := t.TempDir()

	g := testGenerator(dir)
	g.HelmValuesKey = "settings"

	require.NoError(t, g.Run())

	assert.Contains(t, readFile(t, g.HelmValuesPath), "\nsettings:\n  addr: :9000\n")
	assert.Contains(t, readFile(t, g.ConfigMapPath), `{{ dig "addr" "127.0.0.1:9000" .Values.settings | quote }}`)
}

func TestRunInvalidDefaults(t *testing.T) {
	assert.ErrorIs(t, Generator{Defaults: testConfig{}}.Run(), ErrInvalidDefaults)
	assert.ErrorIs(t, Generator{}.Run(), ErrInvalidDefaults)
}

func TestRunMissingConfigMapHeader(t *testing.T) {
	dir := t.TempDir()

	g := testGenerator(dir)
	g.ConfigMapHeader = filepath.Join(dir, "missing.tmpl")

	assert.Error(t, g.Run())
}
