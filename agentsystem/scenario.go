package agentsystem

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"reflect"
	"slices"
	"strings"
	"time"
)

type Scenario struct {
	Description string              `json:"description,omitempty" yaml:"description,omitempty"`
	Input       ScenarioInput       `json:"input" yaml:"input"`
	Timeline    []ScenarioInput     `json:"timeline,omitempty" yaml:"timeline,omitempty"`
	Scope       *Scope              `json:"scope,omitempty" yaml:"scope,omitempty"`
	Fixtures    map[string]any      `json:"fixtures,omitempty" yaml:"fixtures,omitempty"`
	Mocks       map[string]ToolMock `json:"mocks,omitempty" yaml:"mocks,omitempty"`
	Seeds       []Seed              `json:"seeds,omitempty" yaml:"seeds,omitempty"`
	Script      []ScriptStep        `json:"script,omitempty" yaml:"script,omitempty"`
	Expect      []Expectation       `json:"expect" yaml:"expect"`
	Limits      *Limits             `json:"limits,omitempty" yaml:"limits,omitempty"`
	Judge       string              `json:"judge,omitempty" yaml:"judge,omitempty"`
	Clock       string              `json:"clock,omitempty" yaml:"clock,omitempty"`
	Snapshot    string              `json:"snapshot,omitempty" yaml:"snapshot,omitempty"`
	// Usage is what agents have already used of their budget when the run starts.
	Usage map[string]Usage `json:"usage,omitempty" yaml:"usage,omitempty"`
}
type ScenarioInput struct {
	Speed    float64        `json:"speed,omitempty" yaml:"speed,omitempty"`
	OneWay   bool           `json:"one_way,omitempty" yaml:"one_way,omitempty"`
	Kind     string         `json:"kind,omitempty" yaml:"kind,omitempty" enum:"message,app_event,integration_event,webhook,schedule,activation,agent_message,api,approval,answer,failure,driver"`
	Source   string         `json:"source,omitempty" yaml:"source,omitempty"`
	Topic    string         `json:"topic,omitempty" yaml:"topic,omitempty"`
	Payload  map[string]any `json:"payload,omitempty" yaml:"payload,omitempty"`
	From     string         `json:"from,omitempty" yaml:"from,omitempty"`
	After    string         `json:"after,omitempty" yaml:"after,omitempty"`
	Decision string         `json:"decision,omitempty" yaml:"decision,omitempty" enum:"approve,reject"`
	Message  string         `json:"message,omitempty" yaml:"message,omitempty"`

	Interface string `json:"interface,omitempty" yaml:"interface,omitempty"`
	Agent     string `json:"agent,omitempty" yaml:"agent,omitempty"`

	Files []ScenarioFile `json:"files,omitempty" yaml:"files,omitempty"`
}

// MaxFiles is the number of files that one message can carry.
const MaxFiles = 10

// ScenarioFile is a small stand-in for a file that goes with a message. The
// ending of its name gives its type.
type ScenarioFile struct {
	Name string `json:"name" yaml:"name"`
	Text string `json:"text,omitempty" yaml:"text,omitempty"`
}
type Scope struct {
	Agents      []string              `json:"agents,omitempty" yaml:"agents,omitempty"`
	Group       string                `json:"group,omitempty" yaml:"group,omitempty"`
	Substitutes map[string]Substitute `json:"substitutes,omitempty" yaml:"substitutes,omitempty"`
}

// Substitute stands in for an agent. It gives fixed replies, or takes the work
// and never answers.
type Substitute struct {
	Replies []string `json:"replies,omitempty" yaml:"replies,omitempty"`
	Silent  bool     `json:"silent,omitempty" yaml:"silent,omitempty"`
	// Data goes with every reply, for an agent with a result schema.
	Data map[string]any `json:"data,omitempty" yaml:"data,omitempty"`
}
type ToolMock struct {
	Set         map[string]any `json:"set,omitempty" yaml:"set,omitempty"`
	Match       map[string]any `json:"match,omitempty" yaml:"match,omitempty"`
	Capability  string         `json:"capability,omitempty" yaml:"capability,omitempty"`
	Returns     any            `json:"returns,omitempty" yaml:"returns,omitempty"`
	Fail        string         `json:"fail,omitempty" yaml:"fail,omitempty"`
	Description string         `json:"description,omitempty" yaml:"description,omitempty"`
	Responses   []ToolResponse `json:"responses,omitempty" yaml:"responses,omitempty"`
}

// ToolResponse is one possible answer. The first response whose match fits the
// arguments is used. Times limits how often it can answer.
type ToolResponse struct {
	Match   map[string]any `json:"match,omitempty" yaml:"match,omitempty"`
	Returns any            `json:"returns,omitempty" yaml:"returns,omitempty"`
	Fail    string         `json:"fail,omitempty" yaml:"fail,omitempty"`
	Set     map[string]any `json:"set,omitempty" yaml:"set,omitempty"`
	Times   int            `json:"times,omitempty" yaml:"times,omitempty"`
}
type Seed struct {
	App   string         `json:"app" yaml:"app"`
	Tool  string         `json:"tool" yaml:"tool"`
	Input map[string]any `json:"input,omitempty" yaml:"input,omitempty"`
}
type ScriptStep struct {
	AfterInput int `json:"after_input,omitempty" yaml:"after_input,omitempty"`

	Agent    string         `json:"agent" yaml:"agent"`
	Action   string         `json:"action" yaml:"action" enum:"send,request,delegate,reply,publish,tool,approval,advance,wait,cancel,accept,progress"`
	Title    string         `json:"title,omitempty" yaml:"title,omitempty"`
	Due      string         `json:"due,omitempty" yaml:"due,omitempty"`
	Until    string         `json:"until,omitempty" yaml:"until,omitempty"`
	To       string         `json:"to,omitempty" yaml:"to,omitempty"`
	Group    string         `json:"group,omitempty" yaml:"group,omitempty"`
	Message  string         `json:"message,omitempty" yaml:"message,omitempty"`
	Outcome  string         `json:"outcome,omitempty" yaml:"outcome,omitempty" enum:"completed,failed"`
	Tool     string         `json:"tool,omitempty" yaml:"tool,omitempty"`
	Input    map[string]any `json:"input,omitempty" yaml:"input,omitempty"`
	Parent   string         `json:"parent,omitempty" yaml:"parent,omitempty"`
	ID       string         `json:"id,omitempty" yaml:"id,omitempty"`
	Duration string         `json:"duration,omitempty" yaml:"duration,omitempty"`
	Files    []ScenarioFile `json:"files,omitempty" yaml:"files,omitempty"`
	// Data goes with a reply, for an agent with a result schema.
	Data map[string]any `json:"data,omitempty" yaml:"data,omitempty"`
}
type Observation struct {
	AfterInput int    `json:"after_input,omitempty" yaml:"after_input,omitempty"`
	Within     string `json:"within,omitempty" yaml:"within,omitempty"`
	Agent      string `json:"agent,omitempty" yaml:"agent,omitempty"`
	Tool       string `json:"tool,omitempty" yaml:"tool,omitempty"`
	Action     string `json:"action,omitempty" yaml:"action,omitempty" enum:"receive,send,request,delegate,publish,reply,remind,notice,tool,approval,failed_tool"`
}

// ProbeCheck references evidence collected by an external fixture driver.
// No executable code, local paths or credentials belong in a scenario.
type ProbeCheck struct {
	Status int    `json:"status,omitempty" yaml:"status,omitempty"`
	AtMost int    `json:"at_most,omitempty" yaml:"at_most,omitempty"`
	Within string `json:"within,omitempty" yaml:"within,omitempty"`
	ID     string `json:"id" yaml:"id"`
	Kind   string `json:"kind" yaml:"kind" enum:"completion,http,tool,response,conversation,iterations,duration,provider"`
}

type Expectation struct {
	Probe    *ProbeCheck  `json:"probe,omitempty" yaml:"probe,omitempty"`
	Observed *Observation `json:"observed,omitempty" yaml:"observed,omitempty"`

	AgentDelegated    *Pair          `json:"agent_delegated,omitempty" yaml:"agent_delegated,omitempty"`
	MessageSent       *Pair          `json:"message_sent,omitempty" yaml:"message_sent,omitempty"`
	AgentRequested    *Pair          `json:"agent_requested,omitempty" yaml:"agent_requested,omitempty"`
	ResponseReceived  *Pair          `json:"response_received,omitempty" yaml:"response_received,omitempty"`
	ToolCalled        *ToolCheck     `json:"tool_called,omitempty" yaml:"tool_called,omitempty"`
	NoToolCalled      *ToolCheck     `json:"no_tool_called,omitempty" yaml:"no_tool_called,omitempty"`
	ApprovalRequested *ApprovalCheck `json:"approval_requested,omitempty" yaml:"approval_requested,omitempty"`
	State             *StateCheck    `json:"state,omitempty" yaml:"state,omitempty"`
	Work              *WorkCheck     `json:"work,omitempty" yaml:"work,omitempty"`
	BudgetReached     *BudgetCheck   `json:"budget_reached,omitempty" yaml:"budget_reached,omitempty"`
	Edge              *EdgeCheck     `json:"edge,omitempty" yaml:"edge,omitempty"`
	Critical          bool           `json:"critical,omitempty" yaml:"critical,omitempty"`
}

// WorkCheck passes when one work item of the owner has this status at the end.
type WorkCheck struct {
	Owner  string `json:"owner" yaml:"owner"`
	Status string `json:"status" yaml:"status" enum:"open,working,waiting,done,failed,cancelled"`
	Title  string `json:"title,omitempty" yaml:"title,omitempty"`
	// Progress is text that one of its updates must contain.
	Progress string `json:"progress,omitempty" yaml:"progress,omitempty"`
	// File is text that the name of one file of the result must contain.
	File string `json:"file,omitempty" yaml:"file,omitempty"`
}

// BudgetCheck passes when the agent used at least this share of its budget.
type BudgetCheck struct {
	Agent   string `json:"agent" yaml:"agent"`
	Percent int    `json:"percent" yaml:"percent" max:"100"`
}
type Pair struct {
	From     string `json:"from" yaml:"from"`
	To       string `json:"to,omitempty" yaml:"to,omitempty"`
	Contains string `json:"contains,omitempty" yaml:"contains,omitempty"`
	// Equals and StartsWith ignore surrounding whitespace.
	Equals      string `json:"equals,omitempty" yaml:"equals,omitempty"`
	StartsWith  string `json:"starts_with,omitempty" yaml:"starts_with,omitempty"`
	NotContains string `json:"not_contains,omitempty" yaml:"not_contains,omitempty"`
	// File is text that the name of one attached file must contain.
	File string `json:"file,omitempty" yaml:"file,omitempty"`
}

func validFiles(files []ScenarioFile) error {
	if len(files) > MaxFiles {
		return fmt.Errorf("at most %d files", MaxFiles)
	}
	for _, f := range files {
		if strings.TrimSpace(f.Name) == "" || len(f.Name) > 255 || strings.ContainsAny(f.Name, "/\\\x00\r\n") {
			return fmt.Errorf("a file needs a name without folders")
		}
	}
	return nil
}

// Matches reports whether one message satisfies the text conditions.
func (p Pair) Matches(message string) bool {
	text := strings.TrimSpace(message)
	return strings.Contains(message, p.Contains) &&
		(p.Equals == "" || text == strings.TrimSpace(p.Equals)) &&
		strings.HasPrefix(text, strings.TrimSpace(p.StartsWith)) &&
		(p.NotContains == "" || !strings.Contains(message, p.NotContains))
}

type ToolCheck struct {
	// With lists arguments that one call must carry. Unlisted arguments are ignored.
	With   map[string]any `json:"with,omitempty" yaml:"with,omitempty"`
	Suffix bool           `json:"suffix,omitempty" yaml:"suffix,omitempty"`
	Tool   string         `json:"tool" yaml:"tool"`
	Agent  string         `json:"agent,omitempty" yaml:"agent,omitempty"`
	Before string         `json:"before,omitempty" yaml:"before,omitempty"`
}
type ApprovalCheck struct {
	Before string `json:"before" yaml:"before"`
	Agent  string `json:"agent,omitempty" yaml:"agent,omitempty"`
}
type StateCheck struct {
	App      string         `json:"app" yaml:"app"`
	Tool     string         `json:"tool" yaml:"tool"`
	Path     string         `json:"path,omitempty" yaml:"path,omitempty"`
	Input    map[string]any `json:"input,omitempty" yaml:"input,omitempty"`
	Expected any            `json:"expected,omitempty" yaml:"expected,omitempty"`
	Contains string         `json:"contains,omitempty" yaml:"contains,omitempty"`
	MinCount *int           `json:"min_count,omitempty" yaml:"min_count,omitempty"`
	MaxCount *int           `json:"max_count,omitempty" yaml:"max_count,omitempty"`
}
type EdgeCheck struct {
	Host   string `json:"host,omitempty" yaml:"host,omitempty"`
	Path   string `json:"path,omitempty" yaml:"path,omitempty"`
	Method string `json:"method,omitempty" yaml:"method,omitempty"`
	Count  int    `json:"count" yaml:"count"`
}
type Limits struct {
	Duration  string `json:"duration,omitempty" yaml:"duration,omitempty"`
	Turns     int    `json:"turns,omitempty" yaml:"turns,omitempty"`
	Tokens    int    `json:"tokens,omitempty" yaml:"tokens,omitempty"`
	CostCents int    `json:"cost_cents,omitempty" yaml:"cost_cents,omitempty"`
}

// Answers normalizes the short single-response form.
func (m ToolMock) Answers() []ToolResponse {
	if len(m.Responses) > 0 {
		return m.Responses
	}
	return []ToolResponse{{Match: m.Match, Returns: m.Returns, Fail: m.Fail, Set: m.Set}}
}

// ParseScenario accepts a standalone scenario with the same strict decoding
// and reference checks as an embedded scenario.
func (s System) ParseScenario(data []byte) (Scenario, error) {
	var c Scenario
	if err := decodeDocument(data, &c); err != nil {
		return c, err
	}
	return c, s.ValidateScenario(c)
}
func (s System) ValidateScenario(c Scenario) error {
	known := func(k string) bool { _, ok := s.Agents[k]; return ok }
	if len(c.Timeline) > 63 {
		return fmt.Errorf("at most 64 inputs")
	}
	for i, in := range append([]ScenarioInput{c.Input}, c.Timeline...) {
		who, ok := s.Destination(in.Agent, in.Interface)
		if !ok {
			return fmt.Errorf("input %d: select exactly one known agent or interface", i+1)
		}
		if in.After != "" {
			d, e := time.ParseDuration(in.After)
			if e != nil || d <= 0 {
				return fmt.Errorf("invalid input delay")
			}
		}
		if in.Decision != "" && in.Kind != "approval" || in.From != "" && in.Kind != "agent_message" {
			return fmt.Errorf("unexpected sender or decision at input %d", i+1)
		}
		if e := validFiles(in.Files); e != nil {
			return fmt.Errorf("input %d: %w", i+1, e)
		}
		if len(in.Files) > 0 && in.Kind != "" && in.Kind != "message" && in.Kind != "agent_message" {
			return fmt.Errorf("input %d: only a message carries files", i+1)
		}
		if in.Speed != 0 && (in.Kind != "driver" || in.Speed < 1 || in.Speed > 1e6) {
			return fmt.Errorf("invalid driver clock speed")
		}
		switch in.Kind {
		case "driver":
			if !in.OneWay || !key.MatchString(in.Topic) || in.Agent == "" || in.Message != "" || in.After != "" || len(c.Timeline) > 0 || c.Scope == nil || !slices.Contains(c.Scope.Agents, in.Agent) || len(c.Scope.Substitutes) > 0 || len(c.Mocks)+len(c.Fixtures)+len(c.Script)+len(c.Seeds) > 0 || c.Snapshot != "" || c.Judge != "" || c.Clock != "" {
				return fmt.Errorf("driver requires one scoped, one-way input without simulated actions")
			}
		case "", "message", "failure", "agent_message":
			if strings.TrimSpace(in.Message) == "" {
				return fmt.Errorf("input %d requires a message", i+1)
			}
			if in.Kind == "agent_message" && (!known(in.From) || in.From == who) {
				return fmt.Errorf("invalid agent sender")
			}
		case "answer":
			if i == 0 || strings.TrimSpace(in.Message) == "" {
				return fmt.Errorf("answer requires a prior question and a message")
			}
		case "approval":
			if i == 0 || (in.Decision != "approve" && in.Decision != "reject") || strings.TrimSpace(in.Topic) == "" {
				return fmt.Errorf("approval requires a prior request, tool and decision")
			}
		case "app_event", "integration_event", "webhook":
			if strings.TrimSpace(in.Source) == "" || strings.TrimSpace(in.Topic) == "" || strings.Contains(in.Topic, "*") {
				return fmt.Errorf("input %d requires a source and concrete event", i+1)
			}
		case "api", "schedule", "activation":
			if strings.TrimSpace(in.Topic) == "" {
				return fmt.Errorf("input %d requires an operation or trigger name", i+1)
			}
			// The topic of a schedule input can name a time trigger of the
			// definition. Its message then arrives as it does live.
			if t, ok := s.Triggers[in.Topic]; ok && in.Kind == "schedule" {
				if t.Schedule == nil || t.Agent != who || in.Message != "" || in.OneWay {
					return fmt.Errorf("input %d: trigger %s must have a schedule, go to the same agent and bring its own message", i+1, in.Topic)
				}
			}
		default:
			return fmt.Errorf("unknown input kind")
		}
	}
	if len(c.Expect) == 0 || len(c.Expect) > 100 || len(c.Script) > 256 || len(c.Seeds) > 100 || len(c.Mocks) > 100 {
		return fmt.Errorf("require 1–100 assertions, at most 256 steps and 100 seeds or mocks")
	}
	if c.Scope != nil {
		if c.Scope.Group != "" && (len(c.Scope.Agents) > 0 || len(s.Groups[c.Scope.Group].Agents) == 0) {
			return fmt.Errorf("invalid group scope")
		}
		for _, id := range c.Scope.Agents {
			if !known(id) {
				return fmt.Errorf("unknown participant %s", id)
			}
		}
		for id, sub := range c.Scope.Substitutes {
			if !known(id) || (len(sub.Replies) == 0) != sub.Silent {
				return fmt.Errorf("invalid substitute %s", id)
			}
		}
	}
	if c.Clock != "" {
		if _, e := time.Parse(time.RFC3339, c.Clock); e != nil {
			return fmt.Errorf("clock must be RFC3339")
		}
	}
	if l := c.Limits; l != nil {
		if l.Duration != "" {
			d, e := time.ParseDuration(l.Duration)
			if e != nil || d <= 0 {
				return fmt.Errorf("duration must be positive")
			}
			if c.Input.Kind == "driver" {
				if c.Input.Speed > 1 && float64(d)*c.Input.Speed >= float64(1<<63) {
					return fmt.Errorf("driver clock would overflow")
				}
			} else if d > time.Hour {
				return fmt.Errorf("simulation duration must be at most one hour")
			}
		}
		if l.Turns > 1000 && c.Input.Kind != "driver" {
			return fmt.Errorf("maximum 1000 turns")
		}
	}
	for name := range c.Usage {
		if !known(name) {
			return fmt.Errorf("usage of unknown agent %s", name)
		}
	}
	for name, m := range c.Mocks {
		if strings.HasPrefix(name, "system_") {
			return fmt.Errorf("reserved system tool %s", name)
		}
		if len(m.Responses) > 20 {
			return fmt.Errorf("%s: at most 20 responses", name)
		}
		if len(m.Responses) > 0 && (m.Returns != nil || m.Fail != "" || len(m.Match)+len(m.Set) > 0) {
			return fmt.Errorf("%s: put returns, fail, match and set inside responses", name)
		}
		for _, x := range m.Answers() {
			if x.Fail != "" && len(x.Set) != 0 {
				return fmt.Errorf("failed mock cannot change state")
			}
			if (x.Returns == nil) == (x.Fail == "") {
				return fmt.Errorf("%s requires returns or fail", name)
			}
		}
		if m.Capability != "" {
			if _, ok := s.Capabilities[m.Capability]; !ok {
				return fmt.Errorf("unknown capability %s", m.Capability)
			}
		}
	}
	ids := map[string]bool{"input": true}
	last := 1
	for i, step := range c.Script {
		n := step.AfterInput
		if n == 0 {
			n = 1
		}
		if n < last || n > len(c.Timeline)+1 {
			return fmt.Errorf("invalid input sequence at step %d", i+1)
		}
		last = n
		if !known(step.Agent) || step.Parent != "" && !ids[step.Parent] || step.ID != "" && ids[step.ID] {
			return fmt.Errorf("invalid agent, parent or id at step %d", i+1)
		}
		if e := validFiles(step.Files); e != nil {
			return fmt.Errorf("step %d: %w", i+1, e)
		}
		if len(step.Files) > 0 && !slices.Contains([]string{"send", "request", "delegate", "reply", "publish"}, step.Action) {
			return fmt.Errorf("step %d: only a message carries files", i+1)
		}
		switch step.Action {
		case "advance":
			d, e := time.ParseDuration(step.Duration)
			if e != nil || d <= 0 {
				return fmt.Errorf("invalid time advance")
			}
		case "tool", "approval":
			if step.Tool == "" {
				return fmt.Errorf("missing tool")
			}
		case "wait", "cancel":
			if step.Parent == "" || strings.TrimSpace(step.Message) == "" {
				return fmt.Errorf("%s requires a parent and a reason at step %d", step.Action, i+1)
			}
			if e := validDate(step.Until); e != nil {
				return e
			}
		case "progress":
			if step.Parent == "" || strings.TrimSpace(step.Message) == "" {
				return fmt.Errorf("progress requires a parent and a message at step %d", i+1)
			}
		case "accept":
			if strings.TrimSpace(step.Title) == "" {
				return fmt.Errorf("accept requires a title at step %d", i+1)
			}
			if e := validDate(step.Due); e != nil {
				return e
			}
			if step.ID != "" {
				ids[step.ID] = true
			}
		default:
			if e := validDate(step.Due); e != nil {
				return e
			}
			if step.Message == "" || slices.Contains([]string{"send", "request", "delegate"}, step.Action) && !known(step.To) && s.Groups[step.To].Agents == nil && (!s.knowsPerson(step.To) || step.Action == "delegate") || step.Action == "publish" && len(s.Groups[step.Group].Agents) == 0 {
				return fmt.Errorf("invalid message at step %d", i+1)
			}
			if step.ID != "" {
				ids[step.ID] = true
			}
		}
	}
	probes := map[string]bool{}
	completion := false
	for _, a := range c.Expect {
		if p := a.Probe; p != nil {
			if c.Input.Kind != "driver" || !key.MatchString(p.ID) || probes[p.ID] || !slices.Contains([]string{"completion", "http", "tool", "response", "conversation", "iterations", "duration", "provider"}, p.Kind) {
				return fmt.Errorf("invalid driver probe")
			}
			if p.Status != 0 && (p.Kind != "http" || p.Status < 100 || p.Status > 599) || p.AtMost != 0 && (p.Kind != "iterations" || p.AtMost < 1) {
				return fmt.Errorf("invalid probe constraint")
			}
			if p.Within != "" {
				if d, e := time.ParseDuration(p.Within); p.Kind != "duration" || e != nil || d <= 0 {
					return fmt.Errorf("invalid probe duration")
				}
			}
			probes[p.ID] = true
			completion = completion || p.Kind == "completion"
		} else if c.Input.Kind == "driver" && a.ToolCalled == nil && a.NoToolCalled == nil {
			return fmt.Errorf("driver supports only probes and tool checks")
		}
		if x := a.Observed; x != nil {
			if !slices.Contains([]string{"receive", "send", "request", "delegate", "publish", "reply", "remind", "notice", "tool", "approval", "failed_tool"}, x.Action) || x.AfterInput < 1 || x.AfterInput > len(c.Timeline)+1 || x.Agent != "" && !known(x.Agent) {
				return fmt.Errorf("invalid observation")
			}
			if x.Tool != "" && !slices.Contains([]string{"tool", "approval", "failed_tool"}, x.Action) {
				return fmt.Errorf("tool filter requires a tool observation")
			}
			if x.Within != "" {
				if d, e := time.ParseDuration(x.Within); e != nil || d <= 0 {
					return fmt.Errorf("invalid observation window")
				}
			}
		}
		n := 0
		v := reflect.ValueOf(a)
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).Kind() == reflect.Pointer && !v.Field(i).IsNil() {
				n++
			}
		}
		if n != 1 {
			return fmt.Errorf("each expectation needs exactly one check")
		}
		for _, pair := range []*Pair{a.AgentDelegated, a.AgentRequested, a.MessageSent, a.ResponseReceived} {
			if pair != nil && (!known(pair.From) && !s.knowsPerson(pair.From) || pair.To != "" && pair.To != User && pair.To != formerUser && !s.knowsPerson(pair.To) && pair.To != Scheduler && !known(pair.To)) {
				return fmt.Errorf("unknown interaction participant")
			}
		}
		for _, check := range []*ToolCheck{a.ToolCalled, a.NoToolCalled} {
			if check != nil && c.Input.Kind == "driver" && check.Agent != "" && !slices.Contains(c.Scope.Agents, check.Agent) {
				return fmt.Errorf("tool check outside driver scope")
			}
			if check != nil && len(check.With) > 0 && (check.Before != "" || c.Input.Kind == "driver") {
				return fmt.Errorf("argument checks do not take ordering or fixture runs")
			}
			if check != nil && check.Suffix && (strings.TrimSpace(check.Tool) == "" || check.Before != "") {
				return fmt.Errorf("suffix requires a tool without ordering")
			}
			if check != nil && check.Agent != "" && !known(check.Agent) {
				return fmt.Errorf("unknown tool agent")
			}
		}
		if x := a.NoToolCalled; x != nil && x.Before != "" {
			return fmt.Errorf("no_tool_called does not take before")
		}
		if x := a.State; x != nil && x.MinCount != nil && x.MaxCount != nil && *x.MaxCount < *x.MinCount {
			return fmt.Errorf("invalid state count range")
		}
		if x := a.Work; x != nil && !known(x.Owner) {
			return fmt.Errorf("unknown work owner")
		}
		if x := a.BudgetReached; x != nil && (!known(x.Agent) || x.Percent < 1) {
			return fmt.Errorf("budget check requires a known agent and a percentage")
		}
		if x := a.ApprovalRequested; x != nil && x.Agent != "" && !known(x.Agent) {
			return fmt.Errorf("unknown approval agent")
		}
		if x := a.State; x != nil && x.Expected == nil && x.Contains == "" && x.MinCount == nil && x.MaxCount == nil {
			return fmt.Errorf("state check requires an expectation")
		}
	}
	if c.Input.Kind == "driver" && !completion {
		return fmt.Errorf("driver requires completion evidence")
	}
	return nil
}

func (s Scenario) YAML() (string, error) { b, e := yaml.Marshal(s); return string(b), e }
