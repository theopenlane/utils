package configgen

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestSchema(t *testing.T) {
	schema, err := Generator{}.schema(reflect.TypeFor[testConfig]())
	assert.NilError(t, err)

	addr, ok := schema.Properties.Get("addr")
	assert.Assert(t, ok)
	assert.Check(t, is.Equal(addr.Description, "Addr is the listen address\nuse :9000 to listen on every interface"))

	_, ok = schema.Properties.Get("Ignored")
	assert.Check(t, !ok)
	assert.Check(t, is.Len(schema.Required, 0))
}

func TestSchemaGoComments(t *testing.T) {
	g := Generator{CommentRepo: "github.com/theopenlane/utils/configgen", CommentPackages: []string{"./"}}

	schema, err := g.schema(reflect.TypeFor[Generator]())
	assert.NilError(t, err)

	prefix, ok := schema.Properties.Get("EnvPrefix")
	assert.Assert(t, ok)
	assert.Check(t, is.Equal(prefix.Description, "EnvPrefix starts every env var, e.g. FASTLANE"))
}

func TestSchemaMissingCommentPackage(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	_, err := Generator{CommentPackages: []string{missing}}.schema(reflect.TypeFor[testConfig]())
	assert.Check(t, is.ErrorIs(err, os.ErrNotExist))
	assert.Check(t, is.ErrorContains(err, "adding go comments for "+missing))
}

func TestWriteJSONSchema(t *testing.T) {
	g := Generator{JSONSchemaPath: filepath.Join(t.TempDir(), "config.json")}

	schema, err := g.schema(reflect.TypeFor[testCache]())
	assert.NilError(t, err)
	assert.NilError(t, g.writeJSONSchema(schema))

	data := readFile(t, g.JSONSchemaPath)
	assert.Check(t, is.Contains(data, "\n  \"properties\": {\n    \"ttl\": {"))
	assert.Check(t, is.Equal(data[len(data)-2:], "}\n"))
}
