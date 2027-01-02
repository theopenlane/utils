package envparse

import (
	"reflect"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

type testDB struct {
	MaxConns int `json:"maxConns" koanf:"max_conns"`
}

type TestShared struct {
	Region string `koanf:"region"`
}

type TestNamed struct {
	Token string `koanf:"token"`
}

type testConfig struct {
	TestShared `koanf:",squash"`
	TestNamed  `koanf:"auth" sensitive:"true"`

	DB       *testDB     `json:"database,omitempty" koanf:"db"`
	Unnamed  string      `koanf:",omitempty"`
	Start    time.Time   `koanf:"start"`
	Next     *testConfig `koanf:"next"`
	Skipped  string      `koanf:"-"`
	Untagged string
}

func TestGatherEnvInfo(t *testing.T) {
	infos, err := Config{FieldTagName: "koanf", Skipper: "-"}.GatherEnvInfo("TEST", &testConfig{})
	assert.NilError(t, err)

	expected := []struct {
		key   string
		path  []string
		index []int
	}{
		{key: "TEST_REGION", path: []string{"region"}, index: []int{0, 0}},
		{key: "TEST_AUTH_TOKEN", path: []string{"auth", "token"}, index: []int{1, 0}},
		{key: "TEST_DB_MAX_CONNS", path: []string{"db", "max_conns"}, index: []int{2, 0}},
		{key: "TEST_UNNAMED", path: []string{"Unnamed"}, index: []int{3}},
		{key: "TEST_START", path: []string{"start"}, index: []int{4}},
	}

	assert.Assert(t, is.Len(infos, len(expected)))

	for i, want := range expected {
		assert.Check(t, is.Equal(infos[i].Key, want.key))
		assert.Check(t, is.DeepEqual(infos[i].Path, want.path))
		assert.Check(t, is.DeepEqual(infos[i].Index, want.index))
	}

	assert.Check(t, is.DeepEqual(infos[1].ParentTags, []reflect.StructTag{`koanf:"auth" sensitive:"true"`}))
}

func TestGatherEnvInfoInvalidSpec(t *testing.T) {
	for _, spec := range []any{testConfig{}, new(string)} {
		_, err := Config{FieldTagName: "koanf", Skipper: "-"}.GatherEnvInfo("TEST", spec)
		assert.Check(t, is.ErrorIs(err, ErrInvalidSpecification))
	}
}

func TestUnmarshalsText(t *testing.T) {
	assert.Check(t, UnmarshalsText(reflect.TypeFor[time.Time]()))
	assert.Check(t, !UnmarshalsText(reflect.TypeFor[testDB]()))
}
