package agentsystem

import (
	"maps"
	"slices"
	"strings"
)

// Owner is the project owner as a recipient. An agent tells the owner something
// or asks a question, or the Server asks to approve a tool call. Owner is never a sender
// that an agent or app can claim.
const Owner = "@owner"

// Input that no agent sent comes from one of these. People cannot be called so.
const (
	User = "@user"
	App  = "@app"
	// Events is the sender of the message of an event trigger.
	Events = "@event"
	// formerUser is how older scenarios call User.
	formerUser = "@operator"
)

// Addressee is the address in a scenario under its present name.
func (s System) Addressee(address string) string {
	if address == formerUser && !s.knowsPerson(address) {
		return User
	}
	return address
}

// knowsPerson reports whether an address is the owner or one of the people.
func (s System) knowsPerson(address string) bool {
	name, ok := strings.CutPrefix(address, "@")
	if _, known := s.People[name]; !ok || !known {
		return address == Owner
	}
	return true
}

// IsPerson reports whether an address stands for a person and not for an agent.
func (s System) IsPerson(address string) bool { return s.knowsPerson(address) }

// CommunicationEnabled reports whether the system has addressable agents.
// Permissions to initiate work remain independent and deny by default.
func (s System) CommunicationEnabled() bool { return len(s.Agents) > 0 }

// Destination resolves exactly one explicit address in the selected revision.
func (s System) Destination(agent, iface string) (string, bool) {
	if (agent == "") == (iface == "") {
		return "", false
	}
	if iface != "" {
		agent = s.Interfaces[iface].Agent
	}
	_, ok := s.Agents[agent]
	return agent, ok && agent != ""
}

// CanInitiate is shared by live delivery, relationship inspection and simulated
// participants. Replies require a specific open interaction, never a peer grant.
func (s System) CanInitiate(from, action, to string) bool {
	a, ok := s.Agents[from]
	if !ok || from == to {
		return false
	}
	// Every agent may tell or ask the owner. It grants no authority over anyone.
	if to == Owner {
		return action == "request" || action == "send"
	}
	person := s.knowsPerson(to)
	if _, ok := s.Agents[to]; !ok && s.Groups[to].Agents == nil && !person {
		return false
	}
	if person && action != "request" && action != "send" {
		return false
	}
	var peers []string
	c := a.Communication
	if c == nil {
		c = &Communication{}
	}
	switch action {
	case "send", "publish":
		peers = c.Send
	case "request":
		peers = c.Request
	case "delegate":
		peers = c.Delegate
	default:
		return false
	}
	// Whoever may contact a group may contact each of its agents.
	return slices.Contains(peers, to) || slices.ContainsFunc(peers, func(k string) bool { return slices.Contains(s.Groups[k].Agents, to) }) ||
		(s.Policies != nil && s.Policies.Communication == "allow")
}

type Relationship struct {
	From    string   `json:"from"`
	To      string   `json:"to"`
	Actions []string `json:"actions"`
}

func (s System) Relationships() []Relationship {
	var out []Relationship
	keys := slices.Sorted(maps.Keys(s.Agents))
	for _, from := range keys {
		for _, to := range keys {
			r := Relationship{From: from, To: to}
			for _, action := range []string{"send", "request", "delegate"} {
				if s.CanInitiate(from, action, to) {
					r.Actions = append(r.Actions, action)
				}
			}
			if len(r.Actions) > 0 {
				out = append(out, r)
			}
		}
	}
	return out
}
