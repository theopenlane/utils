package configgen

import (
	"reflect"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/utils/envparse"
)

const testSensitiveTag reflect.StructTag = `sensitive:"true"`

type testNode struct {
	Name     string
	Children []testNode
}

type testSecretNode struct {
	Next   *testSecretNode
	Secret string `sensitive:"true"`
}

func testSetting[T any](key string, tags reflect.StructTag) envparse.VarInfo {
	return envparse.VarInfo{Key: key, Type: reflect.TypeFor[T](), Tags: tags}
}

func TestIsMap(t *testing.T) {
	assert.Check(t, isMap(testSetting[map[string]string]("TEST_LABELS", "")))
	assert.Check(t, !isMap(testSetting[string]("TEST_ADDR", "")))
	assert.Check(t, !isMap(testSetting[[]string]("TEST_SCOPES", "")))
}

func TestIsDuration(t *testing.T) {
	assert.Check(t, isDuration(testSetting[time.Duration]("TEST_TTL", "")))
	assert.Check(t, isDuration(testSetting[*time.Duration]("TEST_TTL", "")))
	assert.Check(t, !isDuration(testSetting[int64]("TEST_LIMIT", "")))
}

func TestIsSensitive(t *testing.T) {
	nested := testSetting[string]("TEST_AUTH_TOKEN", "")
	nested.ParentTags = []reflect.StructTag{`koanf:"auth"`, testSensitiveTag}

	tests := []struct {
		name     string
		setting  envparse.VarInfo
		expected bool
	}{
		{name: "untagged", setting: testSetting[string]("TEST_ADDR", "")},
		{name: "tagged false", setting: testSetting[string]("TEST_ADDR", `sensitive:"false"`)},
		{name: "tagged", setting: testSetting[string]("TEST_SECRET", testSensitiveTag), expected: true},
		{name: "tagged parent", setting: nested, expected: true},
		{name: "map entry field", setting: testSetting[map[string]testKey]("TEST_KEYS", ""), expected: true},
		{name: "list entry field", setting: testSetting[[]testKey]("TEST_KEYS", ""), expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.Equal(isSensitive(tt.setting), tt.expected))
		})
	}
}

func TestHasSensitiveTag(t *testing.T) {
	assert.Check(t, hasSensitiveTag(testSensitiveTag))
	assert.Check(t, !hasSensitiveTag(`sensitive:"false"`))
	assert.Check(t, !hasSensitiveTag(`koanf:"secret"`))
	assert.Check(t, !hasSensitiveTag(""))
}

func TestHasSensitiveField(t *testing.T) {
	tests := []struct {
		name     string
		typ      reflect.Type
		expected bool
	}{
		{name: "string", typ: reflect.TypeFor[string]()},
		{name: "struct without secrets", typ: reflect.TypeFor[testCache]()},
		{name: "recursive struct without secrets", typ: reflect.TypeFor[testNode]()},
		{name: "struct", typ: reflect.TypeFor[testKey](), expected: true},
		{name: "pointer", typ: reflect.TypeFor[*testKey](), expected: true},
		{name: "array", typ: reflect.TypeFor[[2]testKey](), expected: true},
		{name: "nested in map of lists", typ: reflect.TypeFor[map[string][]testKey](), expected: true},
		{name: "recursive struct", typ: reflect.TypeFor[testSecretNode](), expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Check(t, is.Equal(hasSensitiveField(tt.typ, map[reflect.Type]bool{}), tt.expected))
		})
	}
}
