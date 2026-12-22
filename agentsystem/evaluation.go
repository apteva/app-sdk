package agentsystem

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	MemoryNone = "none"
	MemoryCopy = "copy"
	// DefaultPassRate accepts 2 of 3 runs, and requires the only one of 1.
	DefaultPassRate = 66
	// DefaultModelRepetitions is how often a model run repeats before approval.
	DefaultModelRepetitions = 3
)

// RequiredPasses rounds up, so a single run must always pass.
func RequiredPasses(runs, rate int) int { return (runs*rate + 99) / 100 }

// Evaluation describes continuous checks against the deployed system.
// Permission to incur model charges is local and never travels in a definition.
type ScenarioSelector []string

// Scalar selectors are kept readable for older definitions and stored reports.
func (v *ScenarioSelector) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var k string
		if err := json.Unmarshal(b, &k); err != nil {
			return err
		}
		*v = ScenarioSelector{k}
		return nil
	}
	return json.Unmarshal(b, (*[]string)(v))
}
func (v ScenarioSelector) MarshalJSON() ([]byte, error) {
	if len(v) == 1 {
		return json.Marshal(v[0])
	}
	return json.Marshal([]string(v))
}
func (v ScenarioSelector) MarshalYAML() (any, error) {
	if len(v) == 1 {
		return v[0], nil
	}
	return []string(v), nil
}
func (v ScenarioSelector) Resolve(s System) []string {
	if len(v) == 0 || len(v) == 1 && v[0] == "all" {
		return slices.Sorted(maps.Keys(s.Scenarios))
	}
	return slices.Clone([]string(v))
}

type EvaluationAccess struct {
	AppTriggers []string `json:"app_triggers,omitempty" yaml:"app_triggers,omitempty"`
	Architects  []string `json:"architects,omitempty" yaml:"architects,omitempty"`
}

// QualityPolicy uses an existing model binding. A present evaluation policy
// inherits project defaults.
type QualityPolicy struct {
	Enabled      *bool    `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Model        string   `json:"model,omitempty" yaml:"model,omitempty"`
	Criteria     []string `json:"criteria,omitempty" yaml:"criteria,omitempty" enum:"correctness,instruction_adherence,relevance,completeness,communication"`
	MinimumScore *int     `json:"minimum_score,omitempty" yaml:"minimum_score,omitempty" max:"100"`
	Rubric       string   `json:"rubric,omitempty" yaml:"rubric,omitempty"`
}

type Evaluation struct {
	Quality     *QualityPolicy   `json:"quality,omitempty" yaml:"quality,omitempty"`
	Name        string           `json:"name,omitempty" yaml:"name,omitempty"`
	Archived    bool             `json:"archived,omitempty" yaml:"archived,omitempty"`
	Schedule    string           `json:"schedule,omitempty" yaml:"schedule,omitempty" enum:"manual,hourly,daily,weekly"`
	Scenarios   ScenarioSelector `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`
	Repetitions int              `json:"repetitions,omitempty" yaml:"repetitions,omitempty"`
	Mode        string           `json:"mode,omitempty" yaml:"mode,omitempty" enum:"scripted,simulated,sandbox"`
	Thresholds  *Thresholds      `json:"thresholds,omitempty" yaml:"thresholds,omitempty"`
	// Memory selects what model runs remember: nothing, or a frozen copy of the
	// live agents' memory. Skills are always loaded.
	Memory string `json:"memory,omitempty" yaml:"memory,omitempty" enum:"none,copy"`
	// PassRate is the share of runs per scenario that must pass. Critical
	// checks must pass in every run regardless.
	PassRate *int `json:"pass_rate,omitempty" yaml:"pass_rate,omitempty" max:"100"`
}
type Thresholds struct {
	MinimumScore    *int     `json:"minimum_score,omitempty" yaml:"minimum_score,omitempty" max:"100"`
	MaximumCostUSD  *float64 `json:"maximum_cost_usd,omitempty" yaml:"maximum_cost_usd,omitempty"`
	MaximumDuration string   `json:"maximum_duration,omitempty" yaml:"maximum_duration,omitempty"`
}

// EvaluationDefinitions returns the named evaluations of the project.
func (s System) EvaluationDefinitions() map[string]Evaluation { return s.Evaluations }
func (s System) AccessForEvaluations() EvaluationAccess {
	if s.EvaluationAccess != nil {
		return *s.EvaluationAccess
	}
	return EvaluationAccess{}
}
func (s System) EvaluationPolicy() Evaluation {
	return s.EvaluationDefinitions()["default"].WithDefaults()
}
func (p Evaluation) WithDefaults() Evaluation {
	if p.Schedule == "" {
		p.Schedule = "manual"
	}
	if len(p.Scenarios) == 0 {
		p.Scenarios = ScenarioSelector{"all"}
	}
	if p.Mode == "" {
		p.Mode = "scripted"
	}
	if p.Repetitions == 0 {
		p.Repetitions = 1
	}
	var limits Thresholds
	if p.Thresholds != nil {
		limits = *p.Thresholds
	}
	if limits.MinimumScore == nil {
		score := 100
		limits.MinimumScore = &score
	}
	p.Thresholds = &limits
	if p.Memory == "" {
		p.Memory = MemoryNone
	}
	if p.PassRate == nil {
		rate := DefaultPassRate
		p.PassRate = &rate
	}
	return p
}

func (s System) validateQuality(p *QualityPolicy) error {
	if p == nil {
		return nil
	}
	if p.Model != "" {
		if s.Bindings == nil || s.Bindings.Models[p.Model].Provider == "" {
			return fmt.Errorf("unknown judge model binding %q", p.Model)
		}
	}
	if len(p.Rubric) > 4096 {
		return fmt.Errorf("judge rubric exceeds 4096 bytes")
	}
	return nil
}

// ReviewPolicy resolves settings without changing the saved definition. The
// judge runs when the evaluation asks for it or the scenario has judge notes.
func (s System) ReviewPolicy(p Evaluation, c Scenario) *QualityPolicy {
	if p.Quality == nil && c.Judge == "" || p.Mode == "scripted" || p.Mode == "" {
		return nil
	}
	minimum := 80
	q := QualityPolicy{MinimumScore: &minimum, Criteria: []string{"correctness", "instruction_adherence", "relevance", "completeness", "communication"}}
	for _, v := range []*QualityPolicy{s.Quality, p.Quality} {
		if v == nil {
			continue
		}
		if v.Enabled != nil {
			q.Enabled = v.Enabled
		}
		if v.Model != "" {
			q.Model = v.Model
		}
		if v.MinimumScore != nil {
			q.MinimumScore = v.MinimumScore
		}
		if len(v.Criteria) > 0 {
			q.Criteria = slices.Clone(v.Criteria)
		}
		if v.Rubric != "" {
			q.Rubric = strings.TrimSpace(q.Rubric + "\n" + v.Rubric)
		}
	}
	if q.Enabled != nil && !*q.Enabled {
		return nil
	}
	return &q
}

func (s System) validateEvaluation() error {
	if err := s.validateQuality(s.Quality); err != nil {
		return err
	}
	for id, item := range s.EvaluationDefinitions() {
		if strings.TrimSpace(item.Name) == "" || len(item.Name) > 160 {
			return fmt.Errorf("evaluation %s needs a name up to 160 bytes", id)
		}
		p := item.WithDefaults()
		if err := s.validateQuality(p.Quality); err != nil {
			return err
		}
		if p.Mode == "scripted" && p.Quality != nil {
			return fmt.Errorf("scripted evaluations cannot use a quality judge")
		}
		if p.Repetitions < 1 || p.Repetitions > 20 {
			return fmt.Errorf("at most 20 evaluation repetitions")
		}
		if len(p.Scenarios) > 1 && slices.Contains(p.Scenarios, "all") {
			return fmt.Errorf("select all or specific scenarios")
		}
		if !p.Archived {
			keys := p.Scenarios.Resolve(s)
			if len(keys)*p.Repetitions > 200 {
				return fmt.Errorf("at most 200 runs per evaluation")
			}
			for _, k := range keys {
				if _, ok := s.Scenarios[k]; !ok {
					return fmt.Errorf("unknown evaluation scenario %q", k)
				}
			}
			if p.Schedule != "manual" && len(keys) == 0 {
				return fmt.Errorf("scheduled evaluation requires scenarios")
			}
		}
		if v := p.Thresholds.MaximumDuration; v != "" {
			if d, e := time.ParseDuration(v); e != nil || d <= 0 || d > time.Hour {
				return fmt.Errorf("evaluation maximum_duration must be positive and at most one hour")
			}
		}
	}
	p := s.AccessForEvaluations()
	for _, k := range p.AppTriggers {
		if _, ok := s.Capabilities[k]; !ok {
			return fmt.Errorf("unknown trigger capability %s", k)
		}
	}
	for _, k := range p.Architects {
		if _, ok := s.Agents[k]; !ok {
			return fmt.Errorf("unknown architect %s", k)
		}
	}
	return nil
}
