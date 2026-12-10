package sdk

import (
	"encoding/json"
	"testing"
)

func TestPlatformAgentCarriesLabelsOriginAndPause(t *testing.T) {
	raw := `{"id":7,"name":"Worker","status":"running","labels":{"mission":"12"},"origin":{"via":"agent","agent_id":3},"paused":true}`
	var agent PlatformAgent
	if err := json.Unmarshal([]byte(raw), &agent); err != nil {
		t.Fatal(err)
	}
	if agent.Labels["mission"] != "12" || agent.Origin == nil || agent.Origin.Via != "agent" || agent.Origin.AgentID != 3 || !agent.Paused {
		t.Fatalf("decoded %+v origin=%+v", agent, agent.Origin)
	}
	// An older server sends none of them, and none are written back empty.
	var old PlatformAgent
	if err := json.Unmarshal([]byte(`{"id":7,"name":"Worker"}`), &old); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(old)
	for _, key := range []string{"labels", "origin", "paused"} {
		if json.Valid(out) && containsKey(out, key) {
			t.Fatalf("empty %s was encoded: %s", key, out)
		}
	}
}

func containsKey(raw []byte, key string) bool {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	_, ok := m[key]
	return ok
}
