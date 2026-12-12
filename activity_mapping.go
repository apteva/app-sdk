package sdk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ActivityMapping projects a single AppBus event. Paths select named object
// members only. Actions and output field names are fixed by the manifest.
type ActivityMapping struct {
	Contract    string                   `yaml:"contract" json:"contract"`
	Version     int                      `yaml:"version" json:"version"`
	When        map[string]string        `yaml:"when,omitempty" json:"when,omitempty"`
	Action      string                   `yaml:"action,omitempty" json:"action,omitempty"`
	ActionField string                   `yaml:"action_field,omitempty" json:"action_field,omitempty"`
	Actions     map[string]string        `yaml:"actions,omitempty" json:"actions,omitempty"`
	Fields      map[string]string        `yaml:"fields,omitempty" json:"fields,omitempty"`
	Snapshot    *ActivitySnapshotMapping `yaml:"snapshot,omitempty" json:"snapshot,omitempty"`
}

type ActivitySnapshotMapping struct {
	Revision  string `yaml:"revision" json:"revision"`
	Title     string `yaml:"title,omitempty" json:"title,omitempty"`
	Items     string `yaml:"items,omitempty" json:"items,omitempty"`
	Completed any    `yaml:"completed,omitempty" json:"completed,omitempty"` // integer constant or field path
	Total     any    `yaml:"total,omitempty" json:"total,omitempty"`
	Clear     string `yaml:"clear,omitempty" json:"clear,omitempty"`
}

type activityRule struct{ actions, required, optional string }

var activityRules = map[string]activityRule{
	"collaboration": {"sent received replied handoff failed", "sender_agent_id recipient_agent_id correlation_id", ""},
	"conversation":  {"inbound routed outbound escalated closed", "conversation_id agent_id", "previous_agent_id"},
	"workflow":      {"started blocked completed failed cancelled step_started step_blocked step_completed step_failed", "workflow_id run_id", "agent_id step_id"},
	"mission":       {"created assigned started progress blocked completed failed cancelled", "mission_id", "agent_id task_id"},
	"task":          {"created assigned started blocked completed failed cancelled reopened", "task_id", "agent_id"},
	"external":      {"started completed failed", "service request_id", "status_code"},
	"snapshot":      {"", "", ""},
}
var activityPath = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*(\.[a-zA-Z_][a-zA-Z0-9_-]*){0,7}$`)

func validPath(path string) bool { return len(path) <= 256 && activityPath.MatchString(path) }

func (m ActivityMapping) rule(app string) (activityRule, error) {
	rule, ok := activityRules[m.Contract]
	if !ok {
		suffix, custom := strings.CutPrefix(m.Contract, "custom."+app+".")
		if app == "" || !custom || len(m.Contract) > 62 || !activityName.MatchString(suffix) {
			return rule, errors.New("unknown activity contract")
		}
		rule = activityRule{"", "object_id", "agent_id"}
	}
	if m.Version != 1 {
		return rule, errors.New("unsupported activity version")
	}
	return rule, nil
}

func (m ActivityMapping) validate(app, view string) error {
	rule, err := m.rule(app)
	if err != nil {
		return err
	}
	if len(m.When) > 16 || len(m.Actions) > 64 {
		return errors.New("too many conditions or actions")
	}
	for path, value := range m.When {
		if !validPath(path) || len(value) > 128 {
			return errors.New("invalid when condition")
		}
	}
	allowed := strings.Fields(rule.required + " " + rule.optional + " trace_id")
	for name, path := range m.Fields {
		if !slices.Contains(allowed, name) || !validPath(path) {
			return fmt.Errorf("invalid field mapping %q", name)
		}
	}
	for _, name := range strings.Fields(rule.required) {
		if m.Fields[name] == "" {
			return fmt.Errorf("missing field %s", name)
		}
	}
	checkAction := func(action string) error {
		if !activityName.MatchString(action) || rule.actions != "" && !slices.Contains(strings.Fields(rule.actions), action) {
			return fmt.Errorf("invalid %s action %q", m.Contract, action)
		}
		if m.Contract == "workflow" && strings.HasPrefix(action, "step_") && m.Fields["step_id"] == "" {
			return errors.New("step action requires step_id")
		}
		if m.Contract == "task" && action == "assigned" && m.Fields["agent_id"] == "" {
			return errors.New("task assignment requires agent_id")
		}
		return nil
	}
	switch {
	case m.Contract == "snapshot":
		if m.Snapshot == nil || m.Action != "" || m.ActionField != "" || len(m.Actions) > 0 {
			return errors.New("snapshot requires a snapshot mapping without actions")
		}
	case m.Action != "":
		if m.ActionField != "" || len(m.Actions) > 0 {
			return errors.New("choose action or action_field with actions")
		}
		if err := checkAction(m.Action); err != nil {
			return err
		}
	default:
		if !validPath(m.ActionField) || len(m.Actions) == 0 {
			return errors.New("action or action_field with actions required")
		}
		for key, action := range m.Actions {
			if key == "" || len(key) > 128 {
				return errors.New("invalid action key")
			}
			if err := checkAction(action); err != nil {
				return err
			}
		}
	}
	if s := m.Snapshot; s != nil {
		if view == "" || !ValidActivityView(view) || !validPath(s.Revision) || s.Title == "" && s.Clear == "" {
			return errors.New("snapshot requires activity_view, revision and title or clear")
		}
		for _, p := range []string{s.Title, s.Items, s.Clear} {
			if p != "" && !validPath(p) {
				return errors.New("invalid snapshot field")
			}
		}
		for _, count := range []any{s.Completed, s.Total} {
			if count == nil {
				continue
			}
			if p, ok := count.(string); ok && validPath(p) {
				continue
			}
			if _, ok := activityCount(count); !ok {
				return errors.New("invalid snapshot count")
			}
		}
	}
	return nil
}

func validateActivityMappings(app string, p Provides) error {
	seen := map[string]bool{}
	for _, event := range p.Publishes {
		if event.Activity == nil {
			continue
		}
		// One exact topic owns one projection. Never project unrelated wildcard matches.
		if event.Dynamic || strings.TrimSpace(event.Name) == "" || strings.Contains(event.Name, "*") || seen[event.Name] {
			return errors.New("activity requires a unique exact topic")
		}
		seen[event.Name] = true
		if err := event.Activity.validate(app, p.ActivityView); err != nil {
			return fmt.Errorf("provides.publishes[%s].activity: %w", event.Name, err)
		}
	}
	return nil
}

// ActivityContracts is derived from the same mappings used to project events.
func (p Provides) ActivityContracts() []ActivityContract {
	var out []ActivityContract
	for _, event := range p.Publishes {
		if m := event.Activity; m != nil {
			c := ActivityContract{m.Contract, m.Version}
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

type activityData map[string]any

func (d activityData) lookup(path string) any {
	if path == "" {
		return nil
	}
	var v any = map[string]any(d)
	for _, key := range strings.Split(path, ".") {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[key]
	}
	return v
}
func activityScalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case json.Number:
		return x.String(), true
	}
	return "", false
}
func activityCount(v any) (int, bool) {
	var n int
	switch x := v.(type) {
	case int:
		n = x
	case float64:
		if x != float64(int(x)) {
			return 0, false
		}
		n = int(x)
	case json.Number:
		var err error
		n, err = strconv.Atoi(x.String())
		if err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return n, n >= 0 && n <= 1000000000
}

func (m ActivitySnapshotMapping) project(d activityData) (*ActivitySnapshot, error) {
	invalid := errors.New("invalid activity snapshot")
	revision, ok := d.lookup(m.Revision).(json.Number)
	if !ok {
		return nil, invalid
	}
	n, err := revision.Int64()
	if err != nil {
		return nil, invalid
	}
	s := &ActivitySnapshot{Revision: n}
	if v := d.lookup(m.Clear); v != nil {
		if s.Clear, ok = v.(bool); !ok {
			return nil, invalid
		}
	}
	if !s.Clear {
		s.Title, _ = d.lookup(m.Title).(string)
		if raw := d.lookup(m.Items); raw != nil {
			items, ok := raw.([]any)
			if !ok || len(items) > 6 {
				return nil, invalid
			}
			for _, item := range items {
				label, ok := item.(string)
				if !ok {
					return nil, invalid
				}
				s.Items = append(s.Items, label)
			}
		}
		count := func(source any) (int, bool) {
			if source == nil {
				return 0, true
			}
			if path, ok := source.(string); ok {
				source = d.lookup(path)
			}
			return activityCount(source)
		}
		if s.Completed, ok = count(m.Completed); !ok {
			return nil, invalid
		}
		if s.Total, ok = count(m.Total); !ok {
			return nil, invalid
		}
	}
	if !s.valid() {
		return nil, invalid
	}
	return s, nil
}

// ProjectedActivity contains only the typed projection. Server supplies the
// authenticated installation, event identity and project after authorization.
type ProjectedActivity struct {
	Type            string
	AgentID, PeerID int64
	Metadata        ActivityMetadata
}

// ProjectActivity returns nil for unrelated topics, failed predicates or
// unmapped states. Invalid data never becomes a partially populated event.
func (p Provides) ProjectActivity(app, topic string, raw json.RawMessage) (*ProjectedActivity, error) {
	var mapping *ActivityMapping
	for _, event := range p.Publishes {
		if event.Name == topic && event.Activity != nil {
			mapping = event.Activity
			break
		}
	}
	if mapping == nil {
		return nil, nil
	}
	if err := validateActivityMappings(app, p); err != nil {
		return nil, err
	}
	var d activityData
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&d) != nil || d == nil {
		return nil, errors.New("expected an event object")
	}
	for path, want := range mapping.When {
		if got, ok := activityScalar(d.lookup(path)); !ok || got != want {
			return nil, nil
		}
	}
	action := mapping.Action
	if mapping.ActionField != "" {
		key, ok := activityScalar(d.lookup(mapping.ActionField))
		if !ok || mapping.Actions[key] == "" {
			return nil, nil
		}
		action = mapping.Actions[key]
	}
	if mapping.Contract == "snapshot" {
		action = "updated"
	}
	out := &ProjectedActivity{Type: mapping.Contract + "." + action}
	m := &out.Metadata
	m.Contract, m.Version = mapping.Contract, mapping.Version
	if mapping.Snapshot != nil {
		var err error
		if m.Snapshot, err = mapping.Snapshot.project(d); err != nil {
			return nil, err
		}
	}
	rule, _ := mapping.rule(app)
	required := strings.Fields(rule.required)
	if mapping.Contract == "workflow" && strings.HasPrefix(action, "step_") {
		required = append(required, "step_id")
	}
	if mapping.Contract == "task" && action == "assigned" {
		required = append(required, "agent_id")
	}
	ids := map[string]string{}
	numbers := map[string]int64{}
	for name, path := range mapping.Fields {
		value := d.lookup(path)
		must := slices.Contains(required, name)
		if value == nil && !must {
			continue
		}
		invalid := fmt.Errorf("invalid activity field %s", name)
		if name == "status_code" {
			n, ok := activityCount(value)
			if !ok || n != 0 && (n < 100 || n > 599) {
				return nil, invalid
			}
			numbers[name] = int64(n)
			continue
		}
		str, ok := activityScalar(value)
		if _, boolean := value.(bool); !ok || boolean {
			return nil, invalid
		}
		if strings.HasSuffix(name, "agent_id") {
			n, err := strconv.ParseInt(str, 10, 64)
			if err != nil || n < 0 || must && n == 0 {
				return nil, invalid
			}
			numbers[name] = n
			continue
		}
		if str == "" && !must {
			continue
		}
		if !activityID.MatchString(str) || name == "service" && !activityName.MatchString(str) {
			return nil, invalid
		}
		ids[name] = str
	}
	m.TraceID = ids["trace_id"]
	agent := numbers["agent_id"]
	out.AgentID = agent
	switch m.Contract {
	case "collaboration":
		out.AgentID, out.PeerID = numbers["sender_agent_id"], numbers["recipient_agent_id"]
		if out.AgentID == out.PeerID {
			return nil, errors.New("collaboration requires distinct agents")
		}
		m.Collaboration = &CollaborationActivity{Action: action, SenderAgentID: out.AgentID, RecipientAgentID: out.PeerID, CorrelationID: ids["correlation_id"]}
	case "conversation":
		out.PeerID = numbers["previous_agent_id"]
		m.Conversation = &ConversationActivity{Action: action, ConversationID: ids["conversation_id"], AgentID: agent, PreviousAgentID: out.PeerID}
	case "workflow":
		m.Workflow = &WorkflowActivity{Action: action, WorkflowID: ids["workflow_id"], RunID: ids["run_id"], StepID: ids["step_id"], AgentID: agent}
	case "mission":
		m.Mission = &MissionActivity{Action: action, MissionID: ids["mission_id"], TaskID: ids["task_id"], AgentID: agent}
	case "task":
		m.Task = &TaskActivity{Action: action, TaskID: ids["task_id"], AgentID: agent}
	case "external":
		m.External = &ExternalActivity{Action: action, Service: ids["service"], RequestID: ids["request_id"], StatusCode: int(numbers["status_code"])}
	case "snapshot":
	default:
		m.Custom = &CustomActivity{Action: action, ObjectID: ids["object_id"], AgentID: agent}
	}
	return out, nil
}
