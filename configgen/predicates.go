package configgen

import (
	"reflect"
	"slices"
	"time"

	"github.com/theopenlane/utils/envparse"
)

// durationType is a time.Duration setting
var durationType = reflect.TypeFor[time.Duration]()

// isMap is true when the setting is a map, which takes one env var per entry
func isMap(s envparse.VarInfo) bool {
	return s.Type.Kind() == reflect.Map
}

// isDuration is true when the setting is a time.Duration or a pointer to one
func isDuration(s envparse.VarInfo) bool {
	return s.Type == durationType || s.Type == reflect.PointerTo(durationType)
}

// isSensitive is true when the setting, a struct it is nested in, or a field of its map or list entries is tagged sensitive
func isSensitive(s envparse.VarInfo) bool {
	return hasSensitiveTag(s.Tags) || slices.ContainsFunc(s.ParentTags, hasSensitiveTag) || hasSensitiveField(s.Type, map[reflect.Type]bool{})
}

// hasSensitiveTag is true when the struct tags mark a field sensitive:"true"
func hasSensitiveTag(tags reflect.StructTag) bool {
	return tags.Get(sensitiveTag) == "true"
}

// hasSensitiveField looks for a sensitive field in t and its element types, seen stops recursive types
func hasSensitiveField(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}

	seen[t] = true

	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Array:
		return hasSensitiveField(t.Elem(), seen)
	case reflect.Struct:
		for f := range t.Fields() {
			if hasSensitiveTag(f.Tag) || hasSensitiveField(f.Type, seen) {
				return true
			}
		}
	}

	return false
}
