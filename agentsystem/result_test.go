package agentsystem

import (
	"strings"
	"testing"
)

func TestResultSchema(t *testing.T) {
	doc := func(result string) string {
		return "apiVersion: " + Version + "\nkind: System\nname: Test\nagents:\n  desk:\n    instructions: You measure.\n    result: " + result + "\n"
	}
	s, err := Parse([]byte(doc(`{type: object, required: [meters], properties: {meters: {type: number, minimum: 0}, rooms: {type: array, maxItems: 3, items: {type: string, enum: [hall, garage]}}}}`)))
	if err != nil {
		t.Fatal(err)
	}
	if s.Resolve("desk").Result["type"] != "object" {
		t.Fatal("the schema got lost")
	}
	for name, bad := range map[string]string{
		"no object":        `{type: string}`,
		"unknown keyword":  `{type: object, patternProperties: {a: {type: string}}}`,
		"wrong keyword":    `{type: object, properties: {a: {type: string, minimum: 1}}}`,
		"unknown required": `{type: object, required: [a]}`,
		"no type":          `{type: object, properties: {a: {}}}`,
		"empty enum":       `{type: object, properties: {a: {type: string, enum: []}}}`,
		"limit as text":    `{type: object, properties: {a: {type: string, maxLength: "3"}}}`,
		"too long":         `{type: object, description: ` + strings.Repeat("a", maxResultSchema) + `}`,
	} {
		if _, err := Parse([]byte(doc(bad))); err == nil || !strings.Contains(err.Error(), "result") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
