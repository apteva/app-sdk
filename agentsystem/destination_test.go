package agentsystem

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExplicitInputMigration(t *testing.T) {
	raw := `apiVersion: agentsystem/v1alpha1
kind: System
name: Team
entry: lead
agents:
  lead: {instructions: Lead}
  peer: {instructions: Check}
scenarios:
  review:
    input: {message: Hi}
    timeline: [{agent: peer, message: Check}, {message: Hi}]
    expect: [{edge: {count: 0}}]
`
	s, e := Parse([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	c := s.Scenarios["review"]
	if c.Input.Agent != "lead" || c.Timeline[0].Agent != "peer" || c.Timeline[1].Agent != "lead" {
		t.Fatal(c)
	}
	if yaml, e := s.YAML(); e != nil || strings.Contains(yaml, "entry:") {
		t.Fatal(yaml, e)
	}
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), `"entry"`) {
		t.Fatal(string(b))
	}
	var restored System
	legacy := strings.Replace(string(b), `"kind"`, `"entry":"lead","kind"`, 1)
	legacy = strings.ReplaceAll(legacy, `"agent":"lead",`, "")
	if err := json.Unmarshal([]byte(legacy), &restored); err != nil || restored.Scenarios["review"].Timeline[1].Agent != "lead" {
		t.Fatal(restored, err)
	}
	if _, err := Parse([]byte(strings.Replace(raw, "entry: lead\n", "", 1))); err == nil {
		t.Fatal("implicit destination accepted")
	}
	c.Timeline[1].Agent = ""
	if err := s.ValidateScenario(c); err == nil {
		t.Fatal("missing timeline destination")
	}
}
