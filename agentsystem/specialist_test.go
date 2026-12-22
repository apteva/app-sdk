package agentsystem

import (
	"encoding/json"
	"testing"
)

func TestGeneratedSpecialistPermission(t *testing.T) {
	for _, tc := range []struct {
		rule    string
		enabled bool
	}{
		{"max_children: 1, allow_generated: true", true},
		{"max_children: 1, templates: [helper]", false},
		{"max_children: 1, templates: [helper], allow_generated: true", true},
	} {
		doc, err := Parse([]byte("apiVersion: agentsystem/v1alpha1\nkind: System\nname: Project\ntemplates: {helper: {instructions: Assist}}\nagents: {lead: {instructions: Manage, creation: {" + tc.rule + "}}}\n"))
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := Parse(encoded)
		if err != nil || parsed.Agents["lead"].Creation.AllowGenerated != tc.enabled {
			t.Fatal(parsed, err)
		}
	}
}
