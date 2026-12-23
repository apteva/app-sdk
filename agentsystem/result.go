package agentsystem

import (
	"encoding/json"
	"fmt"
	"slices"
)

// maxResultSchema keeps the schema short. The agent reads it with every work.
const maxResultSchema = 8192

// The part of JSON Schema that the Server checks and every model understands.
var resultKeywords = map[string][]string{
	"object":  {"properties", "required", "additionalProperties"},
	"array":   {"items", "minItems", "maxItems"},
	"string":  {"minLength", "maxLength"},
	"number":  {"minimum", "maximum"},
	"integer": {"minimum", "maximum"},
	"boolean": {},
}

func validateResult(schema map[string]any) error {
	if schema == nil {
		return nil
	}
	if raw, err := json.Marshal(schema); err != nil || len(raw) > maxResultSchema {
		return fmt.Errorf("result: the schema is longer than %d bytes", maxResultSchema)
	}
	if schema["type"] != "object" {
		return fmt.Errorf("result: the schema must describe an object")
	}
	return validateResultPart("result", schema, 0)
}

func validateResultPart(path string, v any, depth int) error {
	s, _ := v.(map[string]any)
	kind, _ := s["type"].(string)
	allowed, ok := resultKeywords[kind]
	if !ok || depth > 10 {
		return fmt.Errorf("%s: a schema needs one type: object, array, string, number, integer or boolean", path)
	}
	properties, _ := s["properties"].(map[string]any)
	for k, x := range s {
		valid := true
		switch k {
		case "type":
		case "title", "description":
			_, valid = x.(string)
		case "enum":
			list, _ := x.([]any)
			valid = len(list) > 0
		default:
			if !slices.Contains(allowed, k) {
				return fmt.Errorf("%s: %q cannot be used for %s", path, k, kind)
			}
			switch k {
			case "items":
				if err := validateResultPart(path+"[]", x, depth+1); err != nil {
					return err
				}
			case "properties":
				valid = properties != nil
			case "additionalProperties":
				_, valid = x.(bool)
			case "required":
				list, isList := x.([]any)
				valid = isList && !slices.ContainsFunc(list, func(v any) bool {
					name, _ := v.(string)
					_, known := properties[name]
					return !known
				})
			default:
				n, isNumber := x.(float64)
				valid = isNumber && (k == "minimum" || k == "maximum" || n >= 0)
			}
		}
		if !valid {
			return fmt.Errorf("%s: invalid %s", path, k)
		}
	}
	for k, x := range properties {
		if err := validateResultPart(path+"."+k, x, depth+1); err != nil {
			return err
		}
	}
	return nil
}
