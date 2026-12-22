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
	PassRate         *int     `json:"pass_rate,omitempty" yaml:"pass_rate,omitempty" max:"100"`
	Memory           string   `json:"memory,omitempty" yaml:"memory,omitempty" enum:"none,copy"`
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
	if v.PassRate == nil {
		rate := DefaultPassRate
		v.PassRate = &rate
	}
	if v.Memory == "" {
		v.Memory = MemoryNone
	}
	if v.Mode == "" {
		v.Mode = "scripted"
	}
	p.Verification = &v
	return p
}

// RunsPerScenario repeats model runs, whose answers vary. A scripted replay
// always gives the same result.
func (v Verification) RunsPerScenario(mode string) int {
	if v.Repetitions > 0 {
		return v.Repetitions
	}
	if mode == "scripted" {
		return 1
	}
	return DefaultModelRepetitions
}

// Behavioral reports whether a change can alter what an agent decides. A
// scripted routing check never runs the model, so it cannot cover these.
func Behavioral(category string) bool {
	return slices.Contains([]string{"instructions", "model", "reasoning", "mode", "create_agent", "templates", "memory", "proactivity", "capabilities"}, category)
}
func (s System) validateEvolution() error {
	if s.Policies != nil && s.Policies.MaxAgents != nil && len(s.Agents) > *s.Policies.MaxAgents {
		return fmt.Errorf("agent count exceeds max_agents")
	}
	if s.Evolution == nil {
		return nil
	}
	e := s.Evolution
	known := []string{"instructions", "model", "reasoning", "communication", "create_agent", "capabilities", "permissions", "groups", "metadata", "mode", "proactivity", "memory", "templates", "bindings", "interfaces", "triggers"}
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
