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
	Evaluation       *Evaluation           `json:"evaluation,omitempty" yaml:"evaluation,omitempty"`
	Evolution        *Evolution            `json:"evolution,omitempty" yaml:"evolution,omitempty"`
	Scenarios        map[string]Scenario   `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`
	APIVersion       string                `json:"apiVersion" yaml:"apiVersion" enum:"agentsystem/v1alpha1"`
	Kind             string                `json:"kind" yaml:"kind" enum:"System"`
	Name             string                `json:"name" yaml:"name"`
	Description      string                `json:"description,omitempty" yaml:"description,omitempty"`

	Agents       map[string]Agent      `json:"agents" yaml:"agents"`
	Templates    map[string]Agent      `json:"templates,omitempty" yaml:"templates,omitempty"`
	Groups       map[string]Group      `json:"groups,omitempty" yaml:"groups,omitempty"`
	Interfaces   map[string]Interface  `json:"interfaces,omitempty" yaml:"interfaces,omitempty"`
	Capabilities map[string]Capability `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	Policies     *Policies             `json:"policies,omitempty" yaml:"policies,omitempty"`
	Bindings     *Bindings             `json:"bindings,omitempty" yaml:"bindings,omitempty"`
}
type PermissionSet struct {
	Default string           `json:"default" yaml:"default" enum:"allow,deny"`
	Rules   []PermissionRule `json:"rules,omitempty" yaml:"rules,omitempty"`
}
type PermissionRule struct {
	Effect     string `json:"effect" yaml:"effect" enum:"allow,deny"`
	Permission string `json:"permission" yaml:"permission"`
	Resource   string `json:"resource" yaml:"resource"`
}
type Agent struct {
	Permissions   map[string]PermissionSet `json:"permissions,omitempty" yaml:"permissions,omitempty"`
	Name          string                   `json:"name,omitempty" yaml:"name,omitempty"`
	Instructions  string                   `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	Template      string                   `json:"template,omitempty" yaml:"template,omitempty"`
	Model         string                   `json:"model,omitempty" yaml:"model,omitempty"`
	Reasoning     *Reasoning               `json:"reasoning,omitempty" yaml:"reasoning,omitempty"`
	Mode          string                   `json:"mode,omitempty" yaml:"mode,omitempty" enum:"cautious,learn,autonomous"`
	Proactivity   *int                     `json:"proactivity,omitempty" yaml:"proactivity,omitempty" max:"100"`
	Capabilities  []string                 `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
	Communication *Communication           `json:"communication,omitempty" yaml:"communication,omitempty"`
	Creation      *Creation                `json:"creation,omitempty" yaml:"creation,omitempty"`
}
type Reasoning struct {
	Effort string `json:"effort" yaml:"effort" enum:"auto,none,minimal,low,medium,high,xhigh,max,ultra,persistent"`
}
type Group struct {
	Agents []string `json:"agents" yaml:"agents"`
}
type Interface struct {
	Type  string `json:"type" yaml:"type" enum:"conversation,event,api"`
	Agent string `json:"agent" yaml:"agent"`
}
type Capability struct {
	Operations []string `json:"operations,omitempty" yaml:"operations,omitempty"`
}
type Bindings struct {
	Models       map[string]Model   `json:"models,omitempty" yaml:"models,omitempty"`
	Capabilities map[string]Binding `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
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
	Templates      []string `json:"templates,omitempty" yaml:"templates,omitempty"`
	AllowGenerated bool     `json:"allow_generated,omitempty" yaml:"allow_generated,omitempty"`
	MaxChildren    int      `json:"max_children" yaml:"max_children"`
}
type Policies struct {
	Communication    string     `json:"communication,omitempty" yaml:"communication,omitempty" enum:"deny,allow"`
	Approvals        []Approval `json:"approvals,omitempty" yaml:"approvals,omitempty"`
	MaxAgents        *int       `json:"max_agents,omitempty" yaml:"max_agents,omitempty"`
	MaxCreationDepth *int       `json:"max_creation_depth,omitempty" yaml:"max_creation_depth,omitempty"`
}
type Approval struct {
	Operations []string `json:"operations" yaml:"operations"`
	Required   bool     `json:"required" yaml:"required"`
}

// Normalize old saved definitions at the boundary. An omitted follow-up
// targeted the original default even when the first input targeted someone else.
func migrateEntry(raw map[string]any) error {
	v, exists := raw["entry"]
	if !exists {
		return nil
	}
	name, ok := v.(string)
	agents, _ := raw["agents"].(map[string]any)
	if !ok || name == "" || agents[name] == nil {
		return fmt.Errorf("invalid legacy entry agent")
	}
	delete(raw, "entry")
	fill := func(v any) {
		in, ok := v.(map[string]any)
		if !ok {
			return
		}
		_, agent := in["agent"]
		_, iface := in["interface"]
		if !agent && !iface {
			in["agent"] = name
		}
	}
	scenarios, _ := raw["scenarios"].(map[string]any)
	for _, v := range scenarios {
		c, _ := v.(map[string]any)
		fill(c["input"])
		timeline, _ := c["timeline"].([]any)
		for _, in := range timeline {
			fill(in)
		}
	}
	return nil
}

// Stored JSON revisions bypass the YAML importer. Keep their original bytes
// and IDs intact while exposing only the canonical form to readers.
func (s *System) UnmarshalJSON(data []byte) error {
	type document System
	if bytes.Contains(data, []byte(`"entry"`)) {
		var raw map[string]any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if _, ok := raw["entry"]; ok {
			if err := migrateEntry(raw); err != nil {
				return err
			}
			var err error
			data, err = json.Marshal(raw)
			if err != nil {
				return err
			}
		}
	}
	return json.Unmarshal(data, (*document)(s))
}

func (s System) YAML() (string, error) { b, e := yaml.Marshal(s); return string(b), e }

// Normalize YAML into JSON values first. Reject aliases, non-string keys,
// ambiguous duplicates and coercion of strings into numbers or booleans.
func Parse(data []byte) (System, error) {
	var s System
	if e := decodeDocument(data, &s); e != nil {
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
	if _, ok := dst.(*System); ok {
		if rawMap, ok := raw.(map[string]any); ok {
			if err := migrateEntry(rawMap); err != nil {
				return err
			}
		}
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
			if t.Elem().Kind() != reflect.Interface && !key.MatchString(k) {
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
				if seen[k] && field.Name != "Replies" {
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
	if a.Reasoning == nil {
		a.Reasoning = t.Reasoning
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
	for k, x := range s.Interfaces {
		if e := targets("interfaces."+k, x.Agent); e != nil {
			return e
		}
	}
	validOp := func(op string) bool {
		k, v, has := strings.Cut(op, ".")
		c, ok := s.Capabilities[k]
		if !has {
			return ok
		}
		for _, x := range c.Operations {
			if x == v {
				return true
			}
		}
		return false
	}
	if s.Policies != nil {
		for _, rule := range s.Policies.Approvals {
			for _, op := range rule.Operations {
				if !validOp(op) {
					return fmt.Errorf("unknown approval operation %q", op)
				}
			}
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
	}
	for _, set := range []struct {
		a        map[string]Agent
		template bool
	}{{s.Templates, true}, {s.Agents, false}} {
		for k, a := range set.a {
			if a.Template != "" {
				if _, ok := s.Templates[a.Template]; set.template || !ok {
					return fmt.Errorf("%s: invalid template", k)
				}
			}
			if a.Instructions == "" && a.Template == "" {
				return fmt.Errorf("%s: instructions or template required", k)
			}
			if a.Model != "" && !key.MatchString(a.Model) {
				return fmt.Errorf("%s: invalid model alias", k)
			}
			for name := range a.Permissions {
				if !slices.Contains(a.Capabilities, name) {
					return fmt.Errorf("%s: permission requires attached capability %q", k, name)
				}
			}
			for _, x := range a.Capabilities {
				if !validOp(x) {
					return fmt.Errorf("%s: unknown capability %q", k, x)
				}
			}
			if c := a.Communication; c != nil {
				for _, ids := range [][]string{c.Send, c.Request, c.Delegate} {
					if e := targets(k, ids...); e != nil {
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
			}
		}
	}
	return nil
}
