package agentsystem

import "testing"

func TestRepeatsAndPassRates(t *testing.T) {
	for _, c := range [][3]int{{3, 66, 2}, {3, 100, 3}, {1, 66, 1}, {5, 66, 4}, {3, 0, 0}} {
		if got := RequiredPasses(c[0], c[1]); got != c[2] {
			t.Errorf("%d runs at %d%%: %d", c[0], c[1], got)
		}
	}
	for _, c := range []struct {
		v    Verification
		mode string
		want int
	}{{Verification{}, "scripted", 1}, {Verification{}, "simulated", 3}, {Verification{}, "sandbox", 3}, {Verification{Repetitions: 2}, "simulated", 2}} {
		if got := c.v.RunsPerScenario(c.mode); got != c.want {
			t.Error(c.mode, got)
		}
	}
}

func TestMessageChecks(t *testing.T) {
	for _, c := range []struct {
		pair Pair
		want bool
	}{
		{Pair{Contains: "is ready"}, true},
		{Pair{Equals: "Invoice 7 is ready"}, true},
		{Pair{Equals: "Invoice 7"}, false},
		{Pair{StartsWith: "Invoice"}, true},
		{Pair{StartsWith: "ready"}, false},
		{Pair{NotContains: "password"}, true},
		{Pair{Contains: "Invoice", NotContains: "ready"}, false},
	} {
		if got := c.pair.Matches(" Invoice 7 is ready\n"); got != c.want {
			t.Errorf("%+v: %v", c.pair, got)
		}
	}
}

func TestSeveralResponsesPerTool(t *testing.T) {
	d, e := Parse([]byte(`apiVersion: agentsystem/v1alpha1
kind: System
name: CRM
agents: {desk: {instructions: Help., capabilities: [crm]}}
capabilities: {crm: {}}
bindings: {capabilities: {crm: {type: app, name: crm}}}
scenarios:
  lookup:
    input: {agent: desk, message: Find Ana}
    mocks:
      crm_find:
        responses:
          - {match: {name: Ana}, returns: {id: 1}}
          - {match: {name: Bob}, fail: not found}
      crm_list: {returns: []}
    expect: [{tool_called: {tool: crm_find, with: {name: Ana}}}]
`))
	if e != nil {
		t.Fatal(e)
	}
	mocks := d.Scenarios["lookup"].Mocks
	if n := len(mocks["crm_find"].Answers()); n != 2 {
		t.Fatal(n)
	}
	if n := len(mocks["crm_list"].Answers()); n != 1 {
		t.Fatal(n)
	}
}
