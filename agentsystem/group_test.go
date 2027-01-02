package agentsystem

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const swarm = `apiVersion: agentsystem/v1alpha1
kind: System
name: Swarm
people: {anna: {description: Flies}}
capabilities: {radio: {}, map: {}}
templates: {calm: {instructions: Stay calm.}}
agents:
  lead: {instructions: Lead, communication: {send: [drone, "@anna"], delegate: [drone]}, creation: {agents: [client], max_children: 2}}
  drone:
    count: 3
    template: calm
    capabilities: [radio, map]
    permissions: {radio: {default: ask, approver: "@anna"}}
    communication: {send: [drone]}
  client: {count: 0, name: Client, instructions: Look after one client.}
triggers:
  sweep: {agent: drone, title: Sweep, message: Sweep, schedule: {every: 15m}}
  low: {agent: drone, capability: radio, events: [battery.low], conversation: guest, urgent: true, expires: 2h, message: Look}
bindings:
  capabilities: {radio: {type: connection, name: "radio-{{member}}", service: radio}, map: {type: app, name: map}}
  people: {anna: {email: anna@example.test}}
`

func TestGroupsUnfoldAndFold(t *testing.T) {
	s, err := Parse([]byte(swarm))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Agents) != 4 || len(s.Groups["drone"].Agents) != 3 || len(s.Groups["client"].Agents) != 0 || !strings.HasSuffix(s.Agents["drone-2"].Instructions, "Stay calm.\n\nYou are drone-2, one of the agents called drone.") {
		t.Fatalf("%+v", s)
	}
	if b, ok := s.Binding("drone-2", "radio"); !ok || b.Name != "radio-2" {
		t.Fatal(b)
	}
	// The unfolded form is a document as well, and stays what it is.
	raw, _ := json.Marshal(s)
	again, err := Parse(raw)
	if err != nil || len(again.Agents) != 4 {
		t.Fatal(err)
	}
	text, _ := s.YAML()
	if !strings.Contains(text, "count: 3") || !strings.Contains(text, "count: 0") || strings.Contains(text, "drone-1") || strings.Contains(text, "member:") {
		t.Fatal(text)
	}
	// An agent that differs, and one that was added, stay entries of their own.
	x := s.Agents["drone-3"]
	x.Instructions = "Stay home."
	s.Agents["drone-3"] = x
	s.Agents["acme"] = s.Member("client", "acme", "Client: Acme.")
	g := s.Groups["client"]
	g.Agents = append(g.Agents, "acme")
	s.Groups["client"] = g
	if a := s.Agents["acme"]; a.Name != "Client acme" || !strings.HasSuffix(a.Instructions, "You are acme, one of the agents called client. Client: Acme.") {
		t.Fatal(a)
	}
	text, _ = s.YAML()
	back, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err, text)
	}
	a, _ := json.Marshal(s)
	b, _ := json.Marshal(back)
	if string(a) != string(b) {
		t.Fatalf("%s\n%s", a, b)
	}
	if strings.Contains(text, "drone-1") || !strings.Contains(text, "drone-3") {
		t.Fatal(text)
	}
	// What every agent got by default does not make them different.
	five := 5
	for _, k := range s.Groups["drone"].Agents {
		a := s.Agents[k]
		a.Mode, a.Model, a.Proactivity = "cautious", "main", &five
		s.Agents[k] = a
	}
	s.Settle()
	if text, _ = s.YAML(); strings.Contains(text, "drone-1") || !strings.Contains(text, "model: main") {
		t.Fatal(text)
	}
}

func TestAddresses(t *testing.T) {
	s, err := Parse([]byte(swarm))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		from, action, to string
		want             bool
	}{
		{"lead", "send", "drone", true}, {"lead", "send", "drone-2", true}, {"lead", "request", "drone", false}, {"lead", "delegate", "drone-1", true},
		{"lead", "send", "@anna", true}, {"lead", "request", "@anna", false}, {"lead", "delegate", "@anna", false}, {"lead", "send", "@bob", false},
		{"drone-1", "send", "drone-2", true}, {"drone-1", "send", "@anna", false}, {"drone-1", "request", Owner, true}, {"drone-1", "send", "lead", false},
	} {
		if s.CanInitiate(x.from, x.action, x.to) != x.want {
			t.Error(x)
		}
	}
	for _, x := range [][2]string{
		{"count: 3", "count: 2000"}, {"count: 3", "count: many"}, {"agents: [client]", "agents: [lead]"}, {"agents: [client]", "agents: [client-1]"},
		{"  client: {", "  drone-7: {instructions: Odd}\n  client: {"}, {`approver: "@anna"`, `approver: "@bob"`}, {`"@anna"], delegate`, `"@bob"], delegate`},
		{"delegate: [drone]", `delegate: ["@anna"]`}, {"people: {anna: {description: Flies}}", "people: {anna: {}, owner: {}}"}, {"people: {anna: {description: Flies}}", "people: {anna: {}, user: {}}"},
		{"every: 15m", "every: 7m"}, {"every: 15m", `every: 15m, at: "09:00"`}, {"expires: 2h", "expires: soon"}, {"agent: drone, capability", "agent: nobody, capability"},
		{"title: Sweep, ", "title: Sweep, conversation: guest, "}, {"people: {anna: {email", "people: {bob: {email"}, {"calm: {", "calm: {count: 2, "},
	} {
		if changed := strings.Replace(swarm, x[0], x[1], 1); changed == swarm {
			t.Error("nothing replaced", x)
		} else if _, err := Parse([]byte(changed)); err == nil {
			t.Error("accepted", x)
		}
	}
	if s.Addressee("@operator") != User || s.Addressee(Owner) != Owner {
		t.Fatal("older scenarios name the user differently")
	}
	s.People["operator"] = Person{}
	if s.Addressee("@operator") != "@operator" {
		t.Fatal("a person can be called operator")
	}
}

func TestConversationsAndDurations(t *testing.T) {
	for value, want := range map[any]string{"42": "customer=42", 42: "customer=42", 42.0: "customer=42", json.Number("42"): "customer=42", " a b ": "customer=a b", "": "", 4.5: "", nil: "", "a\nb": "", true: ""} {
		if got, err := Conversation("customer", map[string]any{"customer": value}); got != want || (err == nil) != (want != "") {
			t.Error(value, got, err)
		}
	}
	if d, err := Duration("3d"); err != nil || d != 72*time.Hour {
		t.Fatal(d, err)
	}
	for _, x := range []string{"", "0s", "2", "2w", "-1h"} {
		if _, err := Duration(x); err == nil {
			t.Error("accepted", x)
		}
	}
	now := time.Date(2026, 5, 1, 9, 7, 30, 0, time.UTC)
	if s := (Schedule{Every: "15m"}); s.Validate() != nil || s.Next(now) != now.Truncate(time.Hour).Add(15*time.Minute) || s.String() != "every 15 minutes" {
		t.Fatal(s.Next(now), s)
	}
}
