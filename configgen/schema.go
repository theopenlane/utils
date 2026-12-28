package configgen

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/invopop/jsonschema"
)

// schema reflects the config type, with Go comments as descriptions when CommentPackages is set
func (g Generator) schema(t reflect.Type) (*jsonschema.Schema, error) {
	r := jsonschema.Reflector{ExpandedStruct: true, FieldNameTag: koanfTag, RequiredFromJSONSchemaTags: true}

	for _, pkg := range g.CommentPackages {
		if err := r.AddGoComments(g.CommentRepo, pkg); err != nil {
			return nil, fmt.Errorf("adding go comments for %s: %w", pkg, err)
		}
	}

	return r.Reflect(reflect.New(t).Interface()), nil
}

// writeJSONSchema writes the schema as indented JSON
func (g Generator) writeJSONSchema(schema *jsonschema.Schema) error {
	if g.JSONSchemaPath == "" {
		return nil
	}

	data, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		return err
	}

	return writeFile(g.JSONSchemaPath, append(data, '\n'))
}
