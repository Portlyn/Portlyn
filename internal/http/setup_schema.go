package http

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

// SetupSchema describes the file for editors.
func SetupSchema() ([]byte, error) {
	properties := map[string]any{setup.Settings: map[string]any{
		"type": "object", "additionalProperties": false, "properties": schemaFields(setupSettingFields(), nil),
	}}
	for i := range setupKinds {
		kind := &setupKinds[i]
		required := []string{}
		for _, field := range kind.fields() {
			if isRequired(field) && kind.defaults[field.name] == nil && field.name != "password" {
				required = append(required, field.name)
			}
		}
		fields := schemaFields(kind.fields(), kind.defaults)
		if kind.section == setup.DNSProviders {
			types := []string{}
			for _, item := range dnsprovider.Types() {
				types = append(types, item.Type)
			}
			fields["type"] = map[string]any{"enum": types}
		}
		properties[kind.section] = map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "additionalProperties": false, "required": required, "properties": fields,
		}}
	}
	data, err := json.MarshalIndent(map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$id":                  setup.SchemaURL,
		"title":                "Portlyn setup",
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
		"$defs": map[string]any{"text": map[string]any{"anyOf": []any{
			map[string]any{"type": "string"},
			schemaReference("env"),
			schemaReference("file"),
		}}},
	}, "", "  ")
	return append(data, '\n'), err
}

func isRequired(field setupField) bool {
	rule, _, _ := strings.Cut(field.tag, ",")
	return rule == "required"
}

func schemaReference(kind string) map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{kind},
		"properties": map[string]any{kind: map[string]any{"type": "string", "minLength": 1}},
	}
}

func schemaFields(fields []setupField, defaults map[string]any) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		var item map[string]any
		switch {
		case field.ref != nil && field.typ.Kind() == reflect.Slice:
			item = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
		case field.ref != nil:
			item = map[string]any{"type": "string"}
		default:
			item = schemaType(field.typ, field.tag)
		}
		if field.name == "container" {
			// An empty one ends following.
			delete(item, "required")
		}
		if value, ok := defaults[field.name]; ok {
			item["default"] = value
		}
		out[field.name] = item
	}
	return out
}

func schemaType(typ reflect.Type, tag string) map[string]any {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Uint:
		out := map[string]any{"type": "integer"}
		for _, rule := range strings.Split(tag, ",") {
			name, value, _ := strings.Cut(rule, "=")
			number, err := strconv.Atoi(value)
			if err != nil {
				continue
			}
			switch name {
			case "min", "gte":
				out["minimum"] = number
			case "max", "lte":
				out["maximum"] = number
			}
		}
		return out
	case reflect.Slice:
		return map[string]any{"type": "array", "items": schemaType(typ.Elem(), "")}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaType(typ.Elem(), "")}
	case reflect.Struct:
		if typ == reflect.TypeFor[time.Time]() {
			return map[string]any{"type": "string", "format": "date-time"}
		}
		fields := requestFields(typ, func(field *setupField) bool { return !slices.Contains(setupInnerSkip, field.name) })
		properties, required := schemaFields(fields, nil), []string{}
		if typ == reflect.TypeFor[domain.ServiceRedirect]() {
			properties["on"] = map[string]any{"type": "boolean"}
		}
		for _, field := range fields {
			name := field.name
			if ref, ok := setupInnerRefs[name]; ok {
				delete(properties, name)
				name = ref.field
				properties[name] = map[string]any{"type": "string"}
				if field.typ.Kind() == reflect.Slice {
					properties[name] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
				}
			}
			if isRequired(field) {
				required = append(required, name)
			}
		}
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": properties}
	}
	for _, rule := range strings.Split(tag, ",") {
		if values, ok := strings.CutPrefix(rule, "oneof="); ok {
			return map[string]any{"enum": strings.Split(strings.ReplaceAll(values, "''", ""), " ")}
		}
	}
	return map[string]any{"$ref": "#/$defs/text"}
}
