package agentsystem

import (
	"maps"
	"slices"
)

// Owner is the project owner as a recipient. An agent tells the owner something
// or asks a question, or the Server asks to approve a tool call. Owner is never a sender
// that an agent or app can claim.
const Owner = "@owner"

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
	if _, ok := s.Agents[to]; !ok {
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
	return slices.Contains(peers, to) || (s.Policies != nil && s.Policies.Communication == "allow")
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
