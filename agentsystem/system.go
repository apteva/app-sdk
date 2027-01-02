// Package agentsystem defines the portable v1alpha1 agent system format.
// Deployment bindings contain references only. Implementations resolve them locally.
package agentsystem

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

const Version = "agentsystem/v1alpha1"
const MaxBytes = 2 << 20
const KeyPattern = "^[a-z][a-z0-9_-]{0,95}$"

var key = regexp.MustCompile(KeyPattern)

type System struct {
	Quality          *QualityPolicy        `json:"quality,omitempty" yaml:"quality,omitempty"`
	Evaluations      map[string]Evaluation `json:"evaluations,omitempty" yaml:"evaluations,omitempty"`
	EvaluationAccess *EvaluationAccess     `json:"evaluation_access,omitempty" yaml:"evaluation_access,omitempty"`
	Evolution        *Evolution            `json:"evolution,omitempty" yaml:"evolution,omitempty"`
	Scenarios        map[string]Scenario   `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`
	APIVersion       string                `json:"apiVersion" yaml:"apiVersion" enum:"agentsystem/v1alpha1"`
	Kind             string                `json:"kind" yaml:"kind" enum:"System"`
	Name             string                `json:"name" yaml:"name"`
	Description      string                `json:"description,omitempty" yaml:"description,omitempty"`

	Agents map[string]Agent `json:"agents" yaml:"agents"`
	// People are others than the owner that agents can write to, as @name.
	People       map[string]Person     `json:"people,omitempty" yaml:"people,omitempty"`
	Templates    map[string]Agent      `json:"templates,omitempty" yaml:"templates,omitempty"`
	Groups       map[string]Group      `json:"groups,omitempty" yaml:"groups,omitempty"`
	Interfaces   map[string]Interface  `json:"interfaces,omitempty" yaml:"interfaces,omitempty"`
	Capabilities map[string]Capability `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	Policies     *Policies             `json:"policies,omitempty" yaml:"policies,omitempty"`
	Bindings     *Bindings             `json:"bindings,omitempty" yaml:"bindings,omitempty"`
	// Triggers start an agent at set times, or when an app or connection reports an event. A
	// definition without this field keeps the triggers a project already has.
	Triggers map[string]Trigger `json:"triggers,omitempty" yaml:"triggers,omitempty"`
}

// PermissionSet is the policy of one agent on one capability. Rules win over
// the default, and deny wins over ask, which wins over allow. A default of ask
// leaves tools that only read alone.
type PermissionSet struct {
	Review  *ToolReview      `json:"review,omitempty" yaml:"review,omitempty"`
	Default string           `json:"default" yaml:"default" enum:"allow,ask,deny"`
	Rules   []PermissionRule `json:"rules,omitempty" yaml:"rules,omitempty"`
	// Approver decides the calls that ask, such as @anna. It is the owner by default.
	Approver string `json:"approver,omitempty" yaml:"approver,omitempty"`
}

// PermissionTool is the built-in permission that names tools directly. Its
// resource is a tool name, where * matches any text.
const PermissionTool = "tool"

// PermissionRule with effect ask holds a call back until the owner approves it.
type PermissionRule struct {
	Effect     string `json:"effect" yaml:"effect" enum:"allow,ask,deny"`
	Permission string `json:"permission" yaml:"permission"`
	Resource   string `json:"resource" yaml:"resource"`
}
type Agent struct {
	Permissions map[string]PermissionSet `json:"permissions,omitempty" yaml:"permissions,omitempty"`
	Name        string                   `json:"name,omitempty" yaml:"name,omitempty"`
	// Count makes the entry a group of this many agents that are alike: drone-1,
	// drone-2 and so on. Parse replaces it by the group and its agents.
	Count        *int       `json:"count,omitempty" yaml:"count,omitempty"`
	Instructions string     `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	Template     string     `json:"template,omitempty" yaml:"template,omitempty"`
	Model        string     `json:"model,omitempty" yaml:"model,omitempty"`
	Reasoning    *Reasoning `json:"reasoning,omitempty" yaml:"reasoning,omitempty"`
	Mode         string     `json:"mode,omitempty" yaml:"mode,omitempty" enum:"cautious,learn,autonomous"`
	// Memory is the level only. Remembered content is private and never exported.
	Memory        string         `json:"memory,omitempty" yaml:"memory,omitempty" enum:"off,notes,notes+flush,retrieval,learning"`
	Proactivity   *int           `json:"proactivity,omitempty" yaml:"proactivity,omitempty" max:"100"`
	Capabilities  []string       `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	Communication *Communication `json:"communication,omitempty" yaml:"communication,omitempty"`
	Creation      *Creation      `json:"creation,omitempty" yaml:"creation,omitempty"`
	Budget        *Budget        `json:"budget,omitempty" yaml:"budget,omitempty"`
	// SpendsFor names an agent whose budget this one uses. An agent with a new
	// role spends for the agent that added it.
	SpendsFor string `json:"spends_for,omitempty" yaml:"spends_for,omitempty"`
	// Result is the JSON Schema of the data that finished work of this agent
	// must carry. The Server refuses other data and tells the agent why.
	Result map[string]any `json:"result,omitempty" yaml:"result,omitempty"`
}
type Reasoning struct {
	Effort string `json:"effort" yaml:"effort" enum:"auto,none,minimal,low,medium,high,xhigh,max,ultra,persistent"`
}
type Group struct {
	Agents []string `json:"agents" yaml:"agents"`
	// Member is what the agents of the group have in common, if they are alike.
	Member *Agent `json:"member,omitempty" yaml:"member,omitempty"`
}

// Person is somebody other than the owner who works with the agents.
type Person struct {
	Name        string `json:"name,omitempty" yaml:"name,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}
type Interface struct {
	Type  string `json:"type" yaml:"type" enum:"conversation,event,api"`
	Agent string `json:"agent" yaml:"agent"`
}

// Capability names an app or connection. Attaching it grants the whole tool
// surface. Narrow access with permissions, which the target app enforces.
type Capability struct {
	Events map[string]EventDefinition `json:"events,omitempty" yaml:"events,omitempty"`
}

// EventDefinition uses the same bounded JSON Schema subset as work results.
type EventDefinition struct {
	Payload map[string]any `json:"payload,omitempty" yaml:"payload,omitempty"`
}
type Bindings struct {
	Models       map[string]Model   `json:"models,omitempty" yaml:"models,omitempty"`
	Capabilities map[string]Binding `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	// People says which member of the project somebody is. The owner stands in
	// for everybody without one.
	People map[string]Member `json:"people,omitempty" yaml:"people,omitempty"`
}

// Member names the account of a person in the project.
type Member struct {
	Email string `json:"email" yaml:"email"`
}
type Model struct {
	Provider string `json:"provider" yaml:"provider"`
	Model    string `json:"model,omitempty" yaml:"model,omitempty"`
}
type Binding struct {
	Type    string `json:"type" yaml:"type" enum:"app,connection"`
	Name    string `json:"name" yaml:"name"`
	Service string `json:"service,omitempty" yaml:"service,omitempty"`
	Scope   string `json:"scope,omitempty" yaml:"scope,omitempty" enum:"project,global"`
}
type Communication struct {
	Send     []string `json:"send,omitempty" yaml:"send,omitempty"`
	Request  []string `json:"request,omitempty" yaml:"request,omitempty"`
	Delegate []string `json:"delegate,omitempty" yaml:"delegate,omitempty"`
}
type Creation struct {
	// Template grants never imply authority to propose original instructions.
	Templates []string `json:"templates,omitempty" yaml:"templates,omitempty"`
	// Agents names groups with a count. The agent can add more of the same to
	// them, and remove those that it added, without a question.
	Agents         []string `json:"agents,omitempty" yaml:"agents,omitempty"`
	AllowGenerated bool     `json:"allow_generated,omitempty" yaml:"allow_generated,omitempty"`
	// AnyInstructions also lets it add an agent with a new role without a
	// question. That one never gets more rights than the agent that adds it.
	AnyInstructions bool `json:"any_instructions,omitempty" yaml:"any_instructions,omitempty"`
	MaxChildren     int  `json:"max_children" yaml:"max_children"`
}
type Policies struct {
	Parallel         *int   `json:"parallel,omitempty" yaml:"parallel,omitempty"`
	Communication    string `json:"communication,omitempty" yaml:"communication,omitempty" enum:"deny,allow"`
	MaxAgents        *int   `json:"max_agents,omitempty" yaml:"max_agents,omitempty"`
	MaxCreationDepth *int   `json:"max_creation_depth,omitempty" yaml:"max_creation_depth,omitempty"`
	// Budget covers all agents of the project together.
	Budget *Budget `json:"budget,omitempty" yaml:"budget,omitempty"`
}

// YAML is the document as people write it.
func (s System) YAML() (string, error) { b, e := yaml.Marshal(s.Fold()); return string(b), e }

// Normalize YAML into JSON values first. Reject aliases, non-string keys,
// ambiguous duplicates and coercion of strings into numbers or booleans.
func Parse(data []byte) (System, error) {
	var s System
	if e := decodeDocument(data, &s); e != nil {
		return s, e
	}
	if e := s.unfold(); e != nil {
		return s, e
	}
	return s, s.references()
}
func decodeDocument(data []byte, dst any) error {
	if len(data) > MaxBytes {
		return fmt.Errorf("definition exceeds 2 MiB")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || dec.Decode(&yaml.Node{}) != io.EOF {
		return fmt.Errorf("expected one YAML or JSON document")
	}
	var visit func(*yaml.Node, int) error
	visit = func(n *yaml.Node, depth int) error {
		if depth > 40 || n.Kind == yaml.AliasNode || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
			return fmt.Errorf("unsupported YAML at line %d", n.Line)
		}
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 && c.ShortTag() != "!!str" {
				return fmt.Errorf("expected string key at line %d", c.Line)
			}
			if err := visit(c, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(doc.Content[0], 0); err != nil {
		return err
	}
	var raw any
	if doc.Decode(&raw) != nil {
		return fmt.Errorf("duplicate keys or invalid document")
	}
	if err := shape(reflect.TypeOf(dst).Elem(), raw, "system", reflect.StructField{}); err != nil {
		return err
	}
	b, e := json.Marshal(raw)
	if e != nil {
		return e
	}
	if json.Unmarshal(b, dst) != nil {
		return fmt.Errorf("invalid field type")
	}
	return nil
}

func shape(t reflect.Type, v any, path string, field reflect.StructField) error {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	bad := fmt.Errorf("%s: invalid %s", path, t)
	switch t.Kind() {
	case reflect.Interface:
		return nil
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			return bad
		}
		known := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			k, optional := strings.CutSuffix(f.Tag.Get("json"), ",omitempty")
			known[k] = true
			x, has := m[k]
			if !has {
				if optional {
					continue
				}
				return fmt.Errorf("%s.%s is required", path, k)
			}
			if e := shape(f.Type, x, path+"."+k, f); e != nil {
				return e
			}
		}
		for k := range m {
			if !known[k] {
				return fmt.Errorf("%s: unknown field %q", path, k)
			}
		}
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return bad
		}
		for k, x := range m {
			if t.Elem().Kind() != reflect.Interface && t.Elem() != reflect.TypeOf(EventDefinition{}) && !key.MatchString(k) {
				return fmt.Errorf("%s: invalid identifier %q", path, k)
			}
			if e := shape(t.Elem(), x, path+"."+k, field); e != nil {
				return e
			}
		}
	case reflect.Slice:
		if t == reflect.TypeOf(ScenarioSelector{}) {
			if k, ok := v.(string); ok {
				v = []any{k}
			}
			if keys, ok := v.([]any); ok && len(keys) == 0 {
				return bad
			}
		}
		a, ok := v.([]any)
		if !ok {
			return bad
		}
		seen := map[string]bool{}
		for i, x := range a {
			if k, ok := x.(string); ok {
				if seen[k] && field.Name != "Replies" && field.Name != "Responses" {
					return fmt.Errorf("%s: duplicate reference", path)
				}
				seen[k] = true
			}
			if e := shape(t.Elem(), x, fmt.Sprintf("%s[%d]", path, i), field); e != nil {
				return e
			}
		}
	case reflect.String:
		x, ok := v.(string)
		if !ok || strings.TrimSpace(x) == "" || strings.ContainsRune(x, 0) {
			return bad
		}
		if choices := field.Tag.Get("enum"); choices != "" {
			for _, k := range strings.Split(choices, ",") {
				if k == x {
					return nil
				}
			}
			return fmt.Errorf("%s: expected one of %s", path, choices)
		}
	case reflect.Float64:
		switch n := v.(type) {
		case int:
			if n < 0 {
				return bad
			}
		case float64:
			if n < 0 {
				return bad
			}
		default:
			return bad
		}
	case reflect.Int:
		n, ok := v.(int)
		if !ok || n < 0 || n > 2147483647 || field.Tag.Get("max") != "" && n > 100 {
			return bad
		}
	case reflect.Bool:
		if _, ok := v.(bool); !ok {
			return bad
		}
	}
	return nil
}

// Resolve expands a single template. Capabilities and permissions are exact
// per-agent grants and never inherited implicitly.
func (s System) Resolve(id string) Agent {
	a := s.Agents[id]
	t := s.Templates[a.Template]
	if a.Name == "" {
		a.Name = id
	}
	if a.Instructions == "" {
		a.Instructions = t.Instructions
	}
	if a.Model == "" {
		a.Model = t.Model
	}
	if a.Mode == "" {
		a.Mode = t.Mode
	}
	if a.Proactivity == nil {
		a.Proactivity = t.Proactivity
	}
	if a.Memory == "" {
		a.Memory = t.Memory
	}
	if a.Reasoning == nil {
		a.Reasoning = t.Reasoning
	}
	if a.Result == nil {
		a.Result = t.Result
	}
	return a
}
func (s System) Validate() error {
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = Parse(body)
	return err
}
func (s System) references() error {
	if err := s.validateEvaluation(); err != nil {
		return err
	}
	if err := s.validateEvolution(); err != nil {
		return err
	}
	for id, c := range s.Scenarios {
		if c.Input.Kind == "driver" {
			return fmt.Errorf("scenario %s: driver scenarios require an inline fixture run", id)
		}
		if e := s.ValidateScenario(c); e != nil {
			return fmt.Errorf("scenario %s: %w", id, e)
		}
	}
	if s.APIVersion != Version || s.Kind != "System" || s.Agents == nil || s.Name == "" {
		return fmt.Errorf("invalid system header or agents")
	}
	targets := func(path string, ids ...string) error {
		for _, id := range ids {
			if _, ok := s.Agents[id]; !ok {
				return fmt.Errorf("%s: unknown agent %q", path, id)
			}
		}
		return nil
	}
	for k, g := range s.Groups {
		if e := targets("groups."+k, g.Agents...); e != nil {
			return e
		}
	}
	if e := s.members(); e != nil {
		return e
	}
	// Whoever can get a message: agents, groups and, for some, people.
	addresses := func(path string, people bool, ids ...string) error {
		for _, id := range ids {
			if _, ok := s.Groups[id]; ok || people && s.knowsPerson(id) {
				continue
			}
			if e := targets(path, id); e != nil {
				return e
			}
		}
		return nil
	}
	if _, ok := s.People["owner"]; ok {
		return fmt.Errorf("people: %s is always the owner of the project", Owner)
	}
	for _, taken := range []string{"user", "app", "schedule", "event", "system"} {
		if _, ok := s.People[taken]; ok {
			return fmt.Errorf("people: the name %s is taken", taken)
		}
	}
	if s.Policies != nil {
		if n := s.Policies.Parallel; n != nil && (*n < 1 || *n > 10000) {
			return fmt.Errorf("policies.parallel must be between 1 and 10000")
		}
		if e := s.Policies.Budget.validate(); e != nil {
			return fmt.Errorf("policies: %w", e)
		}
	}
	for cap, v := range s.Capabilities {
		for name, ev := range v.Events {
			if len(name) > 200 || strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n") {
				return fmt.Errorf("invalid event name in %s", cap)
			}
			if err := validateResult(ev.Payload); err != nil {
				return fmt.Errorf("%s.events.%s.payload: %w", cap, name, err)
			}
		}
	}
	for k, x := range s.Triggers {
		if e := addresses("triggers."+k, false, x.Agent); e != nil {
			return e
		}
		if e := s.validateTrigger(x); e != nil {
			return fmt.Errorf("triggers.%s: %w", k, e)
		}
	}
	for k, x := range s.Interfaces {
		if e := targets("interfaces."+k, x.Agent); e != nil {
			return e
		}
	}
	if s.Bindings != nil {
		for k, b := range s.Bindings.Capabilities {
			if _, ok := s.Capabilities[k]; !ok {
				return fmt.Errorf("unrecognized binding %q", k)
			}
			if (b.Type == "connection") != (b.Service != "") {
				return fmt.Errorf("%s: service required only for connection", k)
			}
		}
		for k := range s.Bindings.People {
			if _, ok := s.People[k]; !ok {
				return fmt.Errorf("bindings.people: unknown person %q", k)
			}
		}
	}
	common := map[string]Agent{}
	for k, g := range s.Groups {
		if g.Member != nil {
			common["groups."+k] = *g.Member
		}
	}
	for _, set := range []struct {
		a        map[string]Agent
		template bool
	}{{s.Templates, true}, {s.Agents, false}, {common, false}} {
		for k, a := range set.a {
			if a.Template != "" {
				if _, ok := s.Templates[a.Template]; set.template || !ok {
					return fmt.Errorf("%s: invalid template", k)
				}
			}
			if set.template && a.Count != nil {
				return fmt.Errorf("%s: a template has no count", k)
			}
			if a.Instructions == "" && a.Template == "" {
				return fmt.Errorf("%s: instructions or template required", k)
			}
			if a.Model != "" && !key.MatchString(a.Model) {
				return fmt.Errorf("%s: invalid model alias", k)
			}
			if e := a.Budget.validate(); e != nil {
				return fmt.Errorf("%s: %w", k, e)
			}
			if a.SpendsFor != "" {
				if _, ok := s.Agents[a.SpendsFor]; !ok || a.SpendsFor == k || a.Budget != nil {
					return fmt.Errorf("%s: spends_for names another agent, and only one without a budget of its own", k)
				}
			}
			if e := validateResult(a.Result); e != nil {
				return fmt.Errorf("%s: %w", k, e)
			}
			for name, p := range a.Permissions {
				if !slices.Contains(a.Capabilities, name) {
					return fmt.Errorf("%s: permission requires attached capability %q", k, name)
				}
				if p.Approver != "" && !s.knowsPerson(p.Approver) {
					return fmt.Errorf("%s: unknown approver %q", k, p.Approver)
				}
			}
			for _, x := range a.Capabilities {
				if _, ok := s.Capabilities[x]; !ok {
					return fmt.Errorf("%s: unknown capability %q", k, x)
				}
			}
			if c := a.Communication; c != nil {
				for i, ids := range [][]string{c.Send, c.Request, c.Delegate} {
					if e := addresses(k, i < 2, ids...); e != nil {
						return e
					}
				}
			}
			if c := a.Creation; c != nil {
				for _, id := range c.Templates {
					if _, ok := s.Templates[id]; !ok {
						return fmt.Errorf("%s: unknown spawn template %q", k, id)
					}
				}
				for _, id := range c.Agents {
					if s.Groups[id].Member == nil {
						return fmt.Errorf("%s: creation.agents names entries with a count, and %q is none", k, id)
					}
				}
			}
		}
	}
	return s.validateReviewers()
}
