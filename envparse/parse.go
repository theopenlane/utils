package envparse

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/stoewer/go-strcase"
)

// ErrInvalidSpecification indicates that a specification is of the wrong type.
var ErrInvalidSpecification = errors.New("specification must be a struct pointer")

// squashOption is the tag option that flattens a struct into its parent
const squashOption = "squash"

// textUnmarshalerType is the interface of types that read themselves from text
var textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()

// Config sets which struct tag names the variables and which tag value skips a field
type Config struct {
	// FieldTagName is the name of the struct tag to use for the field name
	FieldTagName string
	// Skipper is the value of the tag to skip parsing of the field
	Skipper string
}

// VarInfo maintains information about the configuration variable
type VarInfo struct {
	// FieldName is the field's name from the configured struct tag
	FieldName string
	// FullPath is the dotted path to the field, built from the prefix and the field name
	FullPath string
	// Path is the names from the configured struct tag that lead to the field, outermost first
	Path []string
	// Index is the struct field indexes that lead to the field, outermost first
	Index []int
	// Key is the uppercased environment variable name, including the prefix
	Key string
	// Type is the Go type of the field
	Type reflect.Type
	// Tags are the struct tags on the field
	Tags reflect.StructTag
	// ParentTags are the tags of the structs the variable is nested in, outermost first
	ParentTags []reflect.StructTag
}

// GatherEnvInfo gathers information about the specified struct, including defaults and environment variable names.
func (c Config) GatherEnvInfo(prefix string, spec any) ([]VarInfo, error) {
	return c.gather(prefix, spec, nil)
}

// gather is GatherEnvInfo with the struct types it is nested in, so a recursive type is not followed forever
func (c Config) gather(prefix string, spec any, parents []reflect.Type) ([]VarInfo, error) {
	s := reflect.ValueOf(spec)

	// Ensure the specification is a pointer to a struct
	if s.Kind() != reflect.Pointer {
		return nil, ErrInvalidSpecification
	}

	s = s.Elem()
	if s.Kind() != reflect.Struct {
		return nil, ErrInvalidSpecification
	}

	typeOfSpec := s.Type()
	parents = append(parents, typeOfSpec)

	// Create a slice to hold the information about the configuration variables
	var infos []VarInfo

	// Iterate over the struct fields
	for i := range s.NumField() {
		f := s.Field(i)
		ftype := typeOfSpec.Field(i)

		if !f.CanSet() {
			continue
		}

		for f.Kind() == reflect.Pointer {
			if f.IsNil() {
				if f.Type().Elem().Kind() != reflect.Struct {
					// nil pointer to a non-struct: leave it alone
					break
				}

				// nil pointer to struct: create a zero instance
				f.Set(reflect.New(f.Type().Elem()))
			}

			f = f.Elem()
		}

		// Capture information about the config variable
		fieldName, flatten := c.getFieldName(ftype)
		if fieldName == c.Skipper {
			continue
		}

		info := VarInfo{
			FieldName: fieldName,
			FullPath:  ftype.Name,
			Path:      []string{fieldName},
			Index:     []int{i},
			Type:      ftype.Type,
			Tags:      ftype.Tag,
		}

		// Default to the field name as the env var name (will be upcased)
		info.Key = info.FieldName

		if prefix != "" {
			info.Key = fmt.Sprintf("%s_%s", prefix, info.Key)
			info.FullPath = fmt.Sprintf("%s.%s", strcase.LowerCamelCase(strings.ReplaceAll(prefix, "_", ".")), info.FieldName) // nolint: gocritic
		}

		info.Key = strings.ToUpper(info.Key)

		if f.Kind() == reflect.Struct && (flatten || !UnmarshalsText(f.Type())) {
			if slices.Contains(parents, f.Type()) {
				continue
			}

			innerPrefix := prefix

			if flatten {
				info.Path = nil
			} else {
				innerPrefix = prefix + "_" + info.FieldName
			}

			embeddedPtr := f.Addr().Interface()

			// Recursively gather information about the embedded struct
			embeddedInfos, err := c.gather(innerPrefix, embeddedPtr, parents)
			if err != nil {
				return nil, err
			}

			for j := range embeddedInfos {
				embeddedInfos[j].Path = slices.Concat(info.Path, embeddedInfos[j].Path)
				embeddedInfos[j].Index = slices.Concat(info.Index, embeddedInfos[j].Index)
				embeddedInfos[j].ParentTags = append([]reflect.StructTag{ftype.Tag}, embeddedInfos[j].ParentTags...)
			}

			infos = append(infos, embeddedInfos...)

			continue
		}

		infos = append(infos, info)
	}

	return infos, nil
}

// UnmarshalsText is true when t reads itself from text, like time.Time, so a struct of that type is one variable
func UnmarshalsText(t reflect.Type) bool {
	return t.Implements(textUnmarshalerType) || reflect.PointerTo(t).Implements(textUnmarshalerType)
}

// getFieldName is the field's name without tag options, and whether its own fields are flattened into the parent
func (c Config) getFieldName(ftype reflect.StructField) (string, bool) {
	tag := ftype.Tag.Get(c.FieldTagName)
	if tag == "" {
		// default to skip if the koanf tag is not present
		return c.Skipper, false
	}

	name, options, _ := strings.Cut(tag, ",")
	if name != "" {
		return name, false
	}

	return ftype.Name, ftype.Anonymous || slices.Contains(strings.Split(options, ","), squashOption)
}
