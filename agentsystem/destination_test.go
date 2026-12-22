package agentsystem

import (
	"strings"
	"testing"
)

func TestExplicitInput(t *testing.T) {
	raw := `apiVersion: agentsystem/v1alpha1
kind: System
name: Team
agents:
  lead: {instructions: Lead}
  peer: {instructions: Check}
scenarios:
  review:
    input: {agent: lead, message: Hi}
    timeline: [{agent: peer, message: Check}, {agent: lead, message: Hi}]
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
	if _, err := Parse([]byte(strings.Replace(raw, "agent: lead, message: Hi}\n    timeline", "message: Hi}\n    timeline", 1))); err == nil {
		t.Fatal("implicit destination accepted")
	}
	for _, removed := range []string{"entry: lead\n", "evaluation: {schedule: daily}\n", "policies: {approvals: {send: required}}\n"} {
		if _, err := Parse([]byte(raw + removed)); err == nil {
			t.Fatal("accepted removed setting", removed)
		}
	}
	c.Timeline[1].Agent = ""
	if err := s.ValidateScenario(c); err == nil {
		t.Fatal("missing timeline destination")
	}
}
