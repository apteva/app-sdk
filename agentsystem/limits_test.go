package agentsystem

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const workTeam = `apiVersion: agentsystem/v1alpha1
kind: System
name: Team
capabilities: {crm: {}}
agents:
  lead: {instructions: Lead, communication: {delegate: [desk]}}
  desk:
    instructions: Help
    capabilities: [crm]
    budget: {tokens: 200000, period: day}
    permissions: {crm: {default: allow, rules: [{effect: ask, permission: tool, resource: "delete_*"}]}}
triggers:
  customer: {agent: desk, capability: crm, events: [customer.created], match: {region: eu}}
policies: {budget: {cost_usd: 5, period: month}}
`

func TestWorkRulesTriggersAndBudgets(t *testing.T) {
	s, err := Parse([]byte(workTeam))
	if err != nil {
		t.Fatal(err)
	}
	if s.Triggers["customer"].Match["region"] != "eu" || s.Resolve("desk").Budget.Tokens != 200000 || s.Policies.Budget.CostUSD != 5 {
		t.Fatalf("%+v", s)
	}
	for _, x := range [][2]string{{"capability: crm, events", "capability: mail, events"}, {"agent: desk", "agent: other"}, {"[customer.created]", "[]"},
		{"tokens: 200000, ", ""}, {"cost_usd: 5, ", ""}, {"period: day", "period: hour"}, {"effect: ask", "effect: maybe"}} {
		if _, err := Parse([]byte(strings.Replace(workTeam, x[0], x[1], 1))); err == nil {
			t.Error("accepted", x)
		}
	}
	if !s.CanInitiate("lead", "request", Owner) || s.CanInitiate("lead", "delegate", Owner) || !s.CanInitiate("lead", "send", Owner) {
		t.Fatal("the owner takes messages and requests, never work")
	}
	base := Scenario{Input: ScenarioInput{Agent: "lead", Message: "Go"}, Expect: []Expectation{{Work: &WorkCheck{Owner: "desk", Status: "done"}}}}
	if err := s.ValidateScenario(base); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Scenario){
		"usage":  func(c *Scenario) { c.Usage = map[string]Usage{"other": {Tokens: 1}} },
		"answer": func(c *Scenario) { c.Timeline = []ScenarioInput{{Kind: "answer", Agent: "lead"}} },
		"wait":   func(c *Scenario) { c.Script = []ScriptStep{{Agent: "desk", Action: "wait", Message: "x"}} },
		"progress": func(c *Scenario) {
			c.Script = []ScriptStep{{Agent: "desk", Action: "progress", Message: "Half"}}
		},
		"accept": func(c *Scenario) { c.Script = []ScriptStep{{Agent: "desk", Action: "accept"}} },
		"delegate": func(c *Scenario) {
			c.Script = []ScriptStep{{Agent: "lead", Action: "delegate", To: Owner, Message: "x"}}
		},
		"due": func(c *Scenario) {
			c.Script = []ScriptStep{{Agent: "lead", Action: "delegate", To: "desk", Message: "x", Due: "tomorrow"}}
		},
		"work":        func(c *Scenario) { c.Expect = []Expectation{{Work: &WorkCheck{Owner: "x", Status: "done"}}} },
		"file folder": func(c *Scenario) { c.Input.Files = []ScenarioFile{{Name: "../a.pdf"}} },
		"file step": func(c *Scenario) {
			c.Script = []ScriptStep{{Agent: "desk", Action: "accept", Title: "x", Files: []ScenarioFile{{Name: "a.pdf"}}}}
		},
		"budget": func(c *Scenario) { c.Expect = []Expectation{{BudgetReached: &BudgetCheck{Agent: "desk"}}} },
	} {
		c := base
		change(&c)
		if raw, _ := json.Marshal(c); s.ValidateScenario(c) == nil {
			t.Error(name, string(raw))
		}
	}
}

func TestBudgetPeriodsAndShares(t *testing.T) {
	now := time.Date(2026, 1, 31, 23, 30, 0, 0, time.FixedZone("", -3600))
	day, month := Budget{Tokens: 100, Period: "day"}, Budget{CostUSD: 2, Tokens: 100, Period: "month"}
	if day.Start(now) != time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC) || day.End(now) != time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC) || month.End(now) != time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) {
		t.Fatal(day.Start(now), day.End(now), month.End(now))
	}
	if month.Percent(Usage{CostUSD: 1, Tokens: 90}, 0) != 90 || month.Percent(Usage{CostUSD: 3}, 1) != 75 || (*Budget)(nil).Percent(Usage{Tokens: 1}, 0) != 0 || day.Percent(Usage{Tokens: 80}, 0) != 80 {
		t.Fatal("wrong share")
	}
	if month.String() != "$2.00 or 100 tokens per month" {
		t.Fatal(month.String())
	}
}
