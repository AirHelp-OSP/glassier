package schema

import (
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Schema represents a JSON Schema document.
type Schema struct {
	SchemaURI            string             `json:"$schema,omitempty"`
	Title                string             `json:"title,omitempty"`
	Description          string             `json:"description,omitempty"`
	Type                 string             `json:"type,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	Required             []string           `json:"required,omitempty"`
	Pattern              string             `json:"pattern,omitempty"`
	MinItems             *int               `json:"minItems,omitempty"`
	MinLength            *int               `json:"minLength,omitempty"`
	Minimum              *int               `json:"minimum,omitempty"`
	AdditionalProperties *bool              `json:"additionalProperties,omitempty"`
}

// Generate builds a JSON Schema from a Go struct using yaml struct tags.
// It also reads jsonschema struct tags for additional constraints.
func Generate(v any) *Schema {
	s := generateType(reflect.TypeOf(v), "")
	s.SchemaURI = "http://json-schema.org/draft-07/schema#"
	return s
}

func generateType(t reflect.Type, jsTag string) *Schema {
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}

	if t == reflect.TypeOf(time.Duration(0)) {
		s := &Schema{
			Type:    "string",
			Pattern: `^\d+[hms](\d+[hms])*$`,
		}
		applySchemaTag(s, jsTag)
		return s
	}

	switch t.Kind() {
	case reflect.String:
		s := &Schema{Type: "string"}
		applySchemaTag(s, jsTag)
		return s
	case reflect.Bool:
		s := &Schema{Type: "boolean"}
		applySchemaTag(s, jsTag)
		return s
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		s := &Schema{Type: "integer"}
		applySchemaTag(s, jsTag)
		return s
	case reflect.Float32, reflect.Float64:
		s := &Schema{Type: "number"}
		applySchemaTag(s, jsTag)
		return s
	case reflect.Slice:
		s := &Schema{
			Type:  "array",
			Items: generateType(t.Elem(), ""),
		}
		applySchemaTag(s, jsTag)
		return s
	case reflect.Struct:
		s := generateStruct(t)
		applySchemaTag(s, jsTag)
		return s
	default:
		return &Schema{}
	}
}

func generateStruct(t reflect.Type) *Schema {
	props := make(map[string]*Schema)
	var required []string
	noAdditional := false

	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		tag := field.Tag.Get("yaml")
		if tag == "" || tag == "-" {
			continue
		}

		name, opts := parseTag(tag)
		if name == "" {
			name = strings.ToLower(field.Name)
		}

		jsTag := field.Tag.Get("jsonschema")
		prop := generateType(field.Type, jsTag)
		props[name] = prop
		noAdditional = true

		if !strings.Contains(opts, "omitempty") {
			required = append(required, name)
		}
	}

	s := &Schema{
		Type:       "object",
		Properties: props,
	}
	if len(required) > 0 {
		s.Required = required
	}
	if noAdditional {
		f := false
		s.AdditionalProperties = &f
	}
	return s
}

func parseTag(tag string) (name string, opts string) {
	parts := strings.SplitN(tag, ",", 2)
	name = parts[0]
	if len(parts) > 1 {
		opts = parts[1]
	}
	return
}

func applySchemaTag(s *Schema, tag string) {
	if tag == "" {
		return
	}
	for _, part := range strings.Split(tag, ",") {
		k, v, _ := strings.Cut(part, "=")
		switch k {
		case "description":
			s.Description = v
		case "title":
			s.Title = v
		case "pattern":
			s.Pattern = v
		case "minItems":
			if n, err := strconv.Atoi(v); err == nil {
				s.MinItems = &n
			}
		case "minLength":
			if n, err := strconv.Atoi(v); err == nil {
				s.MinLength = &n
			}
		case "minimum":
			if n, err := strconv.Atoi(v); err == nil {
				s.Minimum = &n
			}
		}
	}
}
