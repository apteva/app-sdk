package agentsystem

import (
	"fmt"
	"time"
)

// ToolReview adds checks to the grant policy. None of these options bypasses
// a denial or a mandatory approval. An absent review preserves legacy grants.
type ToolReview struct {
	Mode       string           `json:"mode,omitempty" yaml:"mode,omitempty" enum:"learn,cautious,autonomous"`
	Reviewer   string           `json:"reviewer,omitempty" yaml:"reviewer,omitempty"`
	ReviewTool string           `json:"review_tool,omitempty" yaml:"review_tool,omitempty"`
	Advisory   bool             `json:"advisory,omitempty" yaml:"advisory,omitempty"`
	Conditions []ArgumentCheck  `json:"conditions,omitempty" yaml:"conditions,omitempty"`
	Remembered []RememberedCall `json:"remembered,omitempty" yaml:"remembered,omitempty"`
}

// ArgumentCheck compares a named top-level JSON argument, including its type.
// Only restrictive conditions are supported.
type ArgumentCheck struct {
	Tool     string `json:"tool" yaml:"tool"`
	Argument string `json:"argument" yaml:"argument"`
	Value    string `json:"value" yaml:"value"`
	Effect   string `json:"effect" yaml:"effect" enum:"ask,deny"`
}

// RememberedCall is bound to the local principal, tool and installation.
// Digests avoid copying private call arguments into shared system definitions.
type RememberedCall struct {
	Tool      string `json:"tool" yaml:"tool"`
	Binding   string `json:"binding" yaml:"binding"`
	Arguments string `json:"arguments,omitempty" yaml:"arguments,omitempty"`
	Thread    string `json:"thread,omitempty" yaml:"thread,omitempty"`
	Expires   string `json:"expires,omitempty" yaml:"expires,omitempty"`
	Approval  string `json:"approval" yaml:"approval"`
	Created   string `json:"created" yaml:"created"`
}

func (s System) validateReviewers() error {
	// A reviewer may review many agents, but cannot form a cycle, even
	// across different capabilities.
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(k string) error {
		if done[k] {
			return nil
		}
		if visiting[k] {
			return fmt.Errorf("circular approval route through %s", k)
		}
		visiting[k] = true
		for _, p := range s.Resolve(k).Permissions {
			r := p.Review
			if r == nil {
				continue
			}
			for _, g := range r.Remembered {
				if g.Expires != "" {
					if _, err := time.Parse(time.RFC3339, g.Expires); err != nil {
						return fmt.Errorf("invalid permission expiry for %s", k)
					}
				}
				if r.Mode != "learn" || len(g.Binding) != 64 || g.Tool == "" || g.Approval == "" {
					return fmt.Errorf("invalid remembered permission for %s", k)
				}
			}
			if r.Reviewer == "" && r.ReviewTool == "" {
				continue
			}
			a, ok := s.Agents[r.Reviewer]
			if !ok || a.Count != nil || r.ReviewTool == "" || !r.Advisory && r.Mode != "learn" {
				return fmt.Errorf("%s: choose one reviewer and one tool. Binding review requires Learn", k)
			}
			if err := visit(r.Reviewer); err != nil {
				return err
			}
		}
		visiting[k] = false
		done[k] = true
		return nil
	}
	for k := range s.Agents {
		if err := visit(k); err != nil {
			return err
		}
	}
	return nil
}
