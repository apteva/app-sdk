package agentsystem

import (
	"fmt"
	"slices"
)

// Evolution controls changes to an existing system. The deployed revision
// supplies the verification suite and the policy for its successor.
type Evolution struct {
	Mode           string        `json:"mode" yaml:"mode" enum:"manual,approval,automatic"`
	AllowedChanges []string      `json:"allowed_changes,omitempty" yaml:"allowed_changes,omitempty"`
	Protected      []string      `json:"protected,omitempty" yaml:"protected,omitempty"`
	Verification   *Verification `json:"verification,omitempty" yaml:"verification,omitempty"`
}
type Verification struct {
	Evaluations      []string `json:"evaluations,omitempty" yaml:"evaluations,omitempty"`
	Scenarios        string   `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`
	Repetitions      int      `json:"repetitions,omitempty" yaml:"repetitions,omitempty"`
	MinimumScore     *int     `json:"minimum_score,omitempty" yaml:"minimum_score,omitempty" max:"100"`
	AllowRegressions bool     `json:"allow_regressions,omitempty" yaml:"allow_regressions,omitempty"`
	Mode             string   `json:"mode,omitempty" yaml:"mode,omitempty" enum:"scripted,simulated,sandbox"`
}

func (s System) EvolutionPolicy() Evolution {
	p := Evolution{Mode: "approval"}
	if s.Evolution != nil {
		p = *s.Evolution
	}
	v := Verification{}
	if p.Verification != nil {
		v = *p.Verification
	}
	if v.Scenarios == "" {
		v.Scenarios = "all"
	}
	if v.Repetitions == 0 {
		v.Repetitions = 1
	}
	if v.MinimumScore == nil {
		score := 100
		v.MinimumScore = &score
	}
	if v.Mode == "" {
		v.Mode = "scripted"
	}
	p.Verification = &v
	return p
}
func (s System) validateEvolution() error {
	if s.Policies != nil && s.Policies.MaxAgents != nil && len(s.Agents) > *s.Policies.MaxAgents {
		return fmt.Errorf("agent count exceeds max_agents")
	}
	if s.Evolution == nil {
		return nil
	}
	e := s.Evolution
	known := []string{"instructions", "model", "reasoning", "communication", "create_agent", "capabilities", "permissions", "groups", "metadata", "mode", "proactivity", "templates", "bindings", "interfaces"}
	for _, k := range e.AllowedChanges {
		if !slices.Contains(known, k) || slices.Contains(e.Protected, k) {
			return fmt.Errorf("unknown or protected change %q", k)
		}
	}
	for _, k := range e.Protected {
		if !slices.Contains(known, k) && !slices.Contains([]string{"credentials", "evolution_policy", "policies", "scenarios", "creation"}, k) {
			return fmt.Errorf("unknown protected field %q", k)
		}
	}
	if v := e.Verification; v != nil {
		for _, id := range v.Evaluations {
			if p, ok := s.EvaluationDefinitions()[id]; !ok || p.Archived {
				return fmt.Errorf("unknown or archived verification evaluation %s", id)
			}
		}
		if v.Repetitions > 20 {
			return fmt.Errorf("at most 20 repetitions")
		}
		if _, ok := s.Scenarios[v.Scenarios]; !ok && v.Scenarios != "" && v.Scenarios != "all" {
			return fmt.Errorf("unknown verification scenario %s", v.Scenarios)
		}
	}
	if e.Mode == "automatic" && (len(e.AllowedChanges) == 0 || len(s.Scenarios) == 0) {
		return fmt.Errorf("automatic evolution requires allowed_changes and scenarios")
	}
	return nil
}
