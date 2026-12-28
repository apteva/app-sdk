package agentsystem

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// An agent entry with a count stands for several agents that are alike. Parse
// turns it into a group: Agents lists every single agent, such as drone-1, and
// Group.Member keeps what the entry said. Fold is the way back. People write and
// read the entry, everything else works with single agents.

// MaxCount is the largest count of one entry.
const MaxCount = 1000

// eachMember stands for one agent of a group in the name of a binding, so that
// each can have a connection of its own.
const eachMember = "{{member}}"

var numbered = regexp.MustCompile(`^(.+)-([1-9][0-9]*)$`)

// MemberName is how one agent of a group is called in text: 3 for drone-3, and
// its own name if somebody chose that.
func MemberName(group, agent string) string {
	if m := numbered.FindStringSubmatch(agent); m != nil && m[1] == group {
		return m[2]
	}
	return agent
}

// GroupOf is the group with members that are alike to which an agent belongs.
func (s System) GroupOf(agent string) string {
	for _, k := range slices.Sorted(maps.Keys(s.Groups)) {
		if g := s.Groups[k]; g.Member != nil && slices.Contains(g.Agents, agent) {
			return k
		}
	}
	return ""
}

// Members are the agents behind an address: the agent itself, or all of a group.
func (s System) Members(address string) []string {
	if _, ok := s.Agents[address]; ok {
		return []string{address}
	}
	return s.Groups[address].Agents
}

// Member is one more agent of a group. Whoever adds it only chooses its name
// and says what it is about, such as "Client: Acme".
func (s System) Member(group, name, about string) Agent {
	a := *s.Groups[group].Member
	a.Count = nil
	if a.Instructions == "" {
		a.Instructions = s.Templates[a.Template].Instructions
	}
	told := fmt.Sprintf("You are %s, one of the agents called %s.", name, group)
	if about = strings.TrimSpace(about); about != "" {
		told += " " + about
	}
	a.Instructions = strings.TrimSpace(a.Instructions) + "\n\n" + told
	if a.Name == "" {
		a.Name = name
	} else {
		a.Name += " " + MemberName(group, name)
	}
	return a
}

// unfold replaces entries with a count by their agents. An agent that is listed
// as well, such as drone-3, keeps its own entry.
func (s *System) unfold() error {
	for _, k := range slices.Sorted(maps.Keys(s.Agents)) {
		a := s.Agents[k]
		if a.Count == nil {
			continue
		}
		if *a.Count > MaxCount {
			return fmt.Errorf("%s: count can be up to %d", k, MaxCount)
		}
		own := s.Groups[k].Agents
		n := *a.Count
		a.Count = nil
		delete(s.Agents, k)
		if s.Groups == nil {
			s.Groups = map[string]Group{}
		}
		g := Group{Member: &a, Agents: []string{}}
		s.Groups[k] = g
		for i := range n {
			name := fmt.Sprintf("%s-%d", k, i+1)
			g.Agents = append(g.Agents, name)
			if _, ok := s.Agents[name]; !ok {
				s.Agents[name] = s.Member(k, name, "")
			}
		}
		for _, name := range own {
			if !slices.Contains(g.Agents, name) {
				g.Agents = append(g.Agents, name)
			}
		}
		s.Groups[k] = g
	}
	return nil
}

// Fold returns the system as people write it: one entry with a count for the
// agents drone-1, drone-2 and so on. An agent that somebody changed stays an
// entry of its own, and so does one with a name of its own.
func (s System) Fold() System {
	s.Agents, s.Groups = maps.Clone(s.Agents), maps.Clone(s.Groups)
	for k, g := range s.Groups {
		if g.Member == nil {
			continue
		}
		n := 0
		for slices.Contains(g.Agents, fmt.Sprintf("%s-%d", k, n+1)) {
			n++
		}
		rest := slices.Clone(g.Agents)
		for i := range n {
			name := fmt.Sprintf("%s-%d", k, i+1)
			rest = slices.DeleteFunc(rest, func(x string) bool { return x == name })
			if alike(s.Agents[name], s.Member(k, name, "")) {
				delete(s.Agents, name)
			}
		}
		entry := *g.Member
		entry.Count = &n
		s.Agents[k] = entry
		if len(rest) == 0 {
			delete(s.Groups, k)
		} else {
			s.Groups[k] = Group{Agents: rest}
		}
	}
	if len(s.Groups) == 0 {
		s.Groups = nil
	}
	return s
}

func alike(a, b Agent) bool {
	text := func(a Agent) string {
		a.Capabilities = slices.Sorted(slices.Values(a.Capabilities))
		if a.Communication != nil && len(a.Communication.Send)+len(a.Communication.Request)+len(a.Communication.Delegate) == 0 {
			a.Communication = nil
		}
		raw, _ := json.Marshal(a)
		return string(raw)
	}
	return text(a) == text(b)
}

// Settle notes the defaults that all agents of a group got, such as the model
// of the project, so that Fold still finds them alike.
func (s *System) Settle() {
	for k, g := range s.Groups {
		if g.Member == nil || len(g.Agents) == 0 {
			continue
		}
		m := *g.Member
		var all []Agent
		for _, name := range g.Agents {
			if a, ok := s.Agents[name]; ok {
				all = append(all, a)
			}
		}
		if len(all) == 0 {
			continue
		}
		first := all[0]
		agree := func(same func(Agent) bool) bool {
			return !slices.ContainsFunc(all, func(a Agent) bool { return !same(a) })
		}
		if m.Model == "" && agree(func(a Agent) bool { return a.Model == first.Model }) {
			m.Model = first.Model
		}
		if m.Mode == "" && agree(func(a Agent) bool { return a.Mode == first.Mode }) {
			m.Mode = first.Mode
		}
		if m.Memory == "" && agree(func(a Agent) bool { return a.Memory == first.Memory }) {
			m.Memory = first.Memory
		}
		if m.Proactivity == nil && first.Proactivity != nil && agree(func(a Agent) bool { return a.Proactivity != nil && *a.Proactivity == *first.Proactivity }) {
			level := *first.Proactivity
			m.Proactivity = &level
		}
		if m.Reasoning != nil && m.Reasoning.Effort == "auto" {
			m.Reasoning = nil
		}
		g.Member = &m
		s.Groups[k] = g
	}
}

// Binding is the app or connection behind a capability of one agent. A name
// with {{member}} stands for a connection of its own for each agent of a group.
func (s System) Binding(agent, capability string) (Binding, bool) {
	if s.Bindings == nil {
		return Binding{}, false
	}
	b, ok := s.Bindings.Capabilities[capability]
	if strings.Contains(b.Name, eachMember) {
		b.Name = strings.ReplaceAll(b.Name, eachMember, MemberName(s.GroupOf(agent), agent))
	}
	return b, ok
}

// EachMember reports whether the agents of a group have connections of their own.
func (b Binding) EachMember() bool { return strings.Contains(b.Name, eachMember) }

// members checks what the document says about groups with a count.
func (s System) members() error {
	for k, g := range s.Groups {
		if g.Member == nil {
			continue
		}
		if _, ok := s.Agents[k]; ok {
			return fmt.Errorf("groups.%s: an agent has the same name", k)
		}
		if g.Member.Count != nil {
			return fmt.Errorf("groups.%s: set the count of the entry under agents", k)
		}
	}
	for k := range s.Agents {
		m := numbered.FindStringSubmatch(k)
		if m != nil && s.Groups[m[1]].Member != nil && !slices.Contains(s.Groups[m[1]].Agents, k) {
			return fmt.Errorf("%s: only the agents of %s can have such a name", k, m[1])
		}
	}
	return nil
}

// Conversation names what a message belongs to, such as customer=42. The same
// field with the same value is the same conversation, wherever it comes from.
func Conversation(field string, payload map[string]any) (string, error) {
	if field == "" {
		return "", nil
	}
	value := ""
	switch x := payload[field].(type) {
	case string:
		value = strings.TrimSpace(x)
	case int:
		value = strconv.Itoa(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			value = strconv.FormatInt(int64(x), 10)
		}
	case json.Number:
		if _, err := x.Int64(); err == nil {
			value = x.String()
		}
	}
	name := field + "=" + value
	if !ValidConversation(name) {
		return "", fmt.Errorf("the event does not say which %s it belongs to", field)
	}
	return name, nil
}

var conversation = regexp.MustCompile("^[a-z][a-z0-9_-]{0,95}=\\S")

// ValidConversation reports whether a text can name a conversation.
func ValidConversation(name string) bool {
	return conversation.MatchString(name) && len(name) <= 300 && strings.TrimSpace(name) == name && !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' })
}

var duration = regexp.MustCompile("^[1-9][0-9]{0,5}[smhd]$")

// Duration reads a length of time, such as 90s, 2h or 3d.
func Duration(text string) (time.Duration, error) {
	if !duration.MatchString(text) {
		return 0, errors.New("use a length of time such as 90s, 30m, 2h or 3d")
	}
	if days, ok := strings.CutSuffix(text, "d"); ok {
		n, err := strconv.Atoi(days)
		return time.Duration(n) * 24 * time.Hour, err
	}
	return time.ParseDuration(text)
}
