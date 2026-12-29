package agentsystem

import (
	"context"
	"github.com/apteva/app-sdk/agentsystem/transport"
	"net/url"
	"strconv"
)

const SimulationTopic = "system.simulation"

type SimulationRequest struct {
	Scenario    string `json:"scenario" yaml:"scenario"`
	Revision    int    `json:"revision,omitempty" yaml:"revision,omitempty"`
	Mode        string `json:"mode,omitempty" yaml:"mode,omitempty"`
	AllowModels bool   `json:"allow_models,omitempty" yaml:"allow_models,omitempty"`
	Agent       string `json:"agent,omitempty" yaml:"agent,omitempty"`
	Document    string `json:"document,omitempty" yaml:"document,omitempty"`
	// Memory is none (default) or copy, a throwaway copy of live memory.
	Memory string `json:"memory,omitempty" yaml:"memory,omitempty"`
}

// FixtureEvidence contains only outcomes for the declared local probes and
// aggregate usage across the fixture. The server computes the verdict.
type FixtureEvidence = transport.FixtureEvidence

// ScenarioChange saves one test. Base is the tests version it was edited from.
type ScenarioChange struct {
	CreateOnly bool   `json:"create_only,omitempty"`
	Name       string `json:"name" yaml:"name"`
	Document   string `json:"document" yaml:"document"`
	Base       int    `json:"base" yaml:"base"`
}
type ScenarioList struct {
	Revision     int                 `json:"revision" yaml:"revision"`
	TestsVersion int                 `json:"tests_version" yaml:"tests_version"`
	Scenarios    map[string]Scenario `json:"scenarios" yaml:"scenarios"`
}
type InputReceipt struct {
	Number      int    `json:"number"`
	Kind        string `json:"kind"`
	Agent       string `json:"agent"`
	Topic       string `json:"topic,omitempty"`
	Source      string `json:"source,omitempty"`
	Time        string `json:"time"`
	Interaction string `json:"interaction"`
	// Skipped says why a time trigger sent no message.
	Skipped string `json:"skipped,omitempty"`
}

// RunMemory states what the simulated agents could remember. Contents are
// private and never part of a report.
type RunMemory struct {
	Mode    string `json:"mode" yaml:"mode"`
	Records int    `json:"records" yaml:"records"`
	Skills  int    `json:"skills" yaml:"skills"`
	Digest  string `json:"digest,omitempty" yaml:"digest,omitempty"`
}

const StatusNotJudged = "not_judged"

type SimulationRun struct {
	Memory *RunMemory `json:"memory,omitempty" yaml:"memory,omitempty"`
	// ToolVersions fingerprints the real tool definitions each capability had.
	ToolVersions map[string]string `json:"tool_versions,omitempty" yaml:"tool_versions,omitempty"`
	// Outdated lists capabilities whose tools changed after this run.
	Outdated     []string `json:"outdated,omitempty" yaml:"outdated,omitempty"`
	Warnings     []string `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	JudgeError   string   `json:"judge_error,omitempty" yaml:"judge_error,omitempty"`
	TestsVersion int      `json:"tests_version,omitempty" yaml:"tests_version,omitempty"`
	// CostUnknown means the provider reports no price, for example a subscription.
	CostUnknown  bool             `json:"cost_unknown,omitempty" yaml:"cost_unknown,omitempty"`
	Quality      *QualityResult   `json:"quality,omitempty" yaml:"quality,omitempty"`
	Inputs       []InputReceipt   `json:"inputs,omitempty"`
	EvaluationID string           `json:"evaluation_id,omitempty"`
	ProposalID   string           `json:"proposal_id,omitempty"`
	Side         string           `json:"side,omitempty"`
	Repetition   int              `json:"repetition,omitempty"`
	ID           string           `json:"id" yaml:"id"`
	ProjectID    string           `json:"project_id" yaml:"project_id"`
	Revision     int              `json:"revision" yaml:"revision"`
	Scenario     string           `json:"scenario" yaml:"scenario"`
	Mode         string           `json:"mode" yaml:"mode"`
	Agent        string           `json:"agent,omitempty" yaml:"agent,omitempty"`
	Status       string           `json:"status" yaml:"status"`
	Score        int              `json:"score" yaml:"score"`
	Passed       bool             `json:"passed" yaml:"passed"`
	StartedAt    string           `json:"started_at" yaml:"started_at"`
	UpdatedAt    string           `json:"updated_at" yaml:"updated_at"`
	Error        string           `json:"error,omitempty" yaml:"error,omitempty"`
	Checks       []Check          `json:"checks" yaml:"checks"`
	Turns        int              `json:"turns" yaml:"turns"`
	Tokens       int              `json:"tokens" yaml:"tokens"`
	CostUSD      float64          `json:"cost_usd" yaml:"cost_usd"`
	Participants map[string]int64 `json:"participants" yaml:"participants"`
	Trace        []Interaction    `json:"trace,omitempty" yaml:"trace,omitempty"`
	Work         []WorkItem       `json:"work,omitempty" yaml:"work,omitempty"`
	Tools        []SimulationTool `json:"tools,omitempty" yaml:"tools,omitempty"`
	Clock        string           `json:"clock,omitempty" yaml:"clock,omitempty"`
	Answer       string           `json:"answer,omitempty" yaml:"answer,omitempty"`
	Fingerprint  string           `json:"fingerprint,omitempty" yaml:"fingerprint,omitempty"`
}

// QualityResult is separate from the functional score. The runtime computes
// the mean and threshold verdict from the judge's individual marks.
type QualityResult struct {
	Score        float64        `json:"score" yaml:"score"`
	MinimumScore int            `json:"minimum_score" yaml:"minimum_score"`
	Passed       bool           `json:"passed" yaml:"passed"`
	Scores       map[string]int `json:"scores" yaml:"scores"`
	Explanation  string         `json:"explanation" yaml:"explanation"`
	Provider     string         `json:"provider,omitempty" yaml:"provider,omitempty"`
	Model        string         `json:"model,omitempty" yaml:"model,omitempty"`
	Tokens       int            `json:"tokens" yaml:"tokens"`
	CostUSD      float64        `json:"cost_usd" yaml:"cost_usd"`
}

type Check struct {
	Name     string `json:"name" yaml:"name"`
	Passed   bool   `json:"passed" yaml:"passed"`
	Critical bool   `json:"critical,omitempty" yaml:"critical,omitempty"`
	Detail   string `json:"detail,omitempty" yaml:"detail,omitempty"`
}
type SimulationTool struct {
	// Blocked is set when the call never ran: "denied" by a rule, or "approval"
	// when the owner has to decide first.
	Blocked string `json:"blocked,omitempty" yaml:"blocked,omitempty"`

	Agent       string `json:"agent" yaml:"agent"`
	Name        string `json:"name" yaml:"name"`
	Time        string `json:"time" yaml:"time"`
	ExecutionID string `json:"execution_id,omitempty" yaml:"execution_id,omitempty"`
	Failed      bool   `json:"failed,omitempty" yaml:"failed,omitempty"`
	// Isolated test data only. Both values are truncated.
	Arguments map[string]any `json:"arguments,omitempty" yaml:"arguments,omitempty"`
	Result    string         `json:"result,omitempty" yaml:"result,omitempty"`
}
type Comparison struct {
	QualityDelta *float64 `json:"quality_delta,omitempty" yaml:"quality_delta,omitempty"`
	Baseline     string   `json:"baseline" yaml:"baseline"`
	Candidate    string   `json:"candidate" yaml:"candidate"`
	ScoreDelta   int      `json:"score_delta" yaml:"score_delta"`
	TokensDelta  int      `json:"tokens_delta" yaml:"tokens_delta"`
	CostDelta    float64  `json:"cost_delta" yaml:"cost_delta"`
	Regressions  []string `json:"regressions" yaml:"regressions"`
	SameScenario bool     `json:"same_scenario" yaml:"same_scenario"`
}

func (c Client) Scenarios(ctx context.Context, p string, revision int) (r ScenarioList, e error) {
	e = c.call(ctx, p, "/scenarios?revision="+strconv.Itoa(revision), nil, &r)
	return
}
func (c Client) SaveScenario(ctx context.Context, p string, in ScenarioChange) (r ScenarioList, e error) {
	e = c.call(ctx, p, "/scenarios", in, &r)
	return
}
func (c Client) Simulate(ctx context.Context, p string, in SimulationRequest) (r SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations", in, &r)
	return
}
func (c Client) Simulations(ctx context.Context, p string) (r []SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations", nil, &r)
	return
}
func (c Client) Simulation(ctx context.Context, p, id string) (r SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations/"+url.PathEscape(id), nil, &r)
	return
}
func (c Client) SubmitFixtureEvidence(ctx context.Context, p, id string, in FixtureEvidence) (r SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations/"+url.PathEscape(id)+"/evidence", in, &r)
	return
}

// JudgeSimulation repeats only the quality review of a run that was not judged.
func (c Client) JudgeSimulation(ctx context.Context, p, id string) (r SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations/"+url.PathEscape(id)+"/judge", struct{}{}, &r)
	return
}
func (c Client) CancelSimulation(ctx context.Context, p, id string) (r SimulationRun, e error) {
	e = c.call(ctx, p, "/simulations/"+url.PathEscape(id)+"/cancel", struct{}{}, &r)
	return
}
func (c Client) CompareSimulations(ctx context.Context, p, id, base string) (r Comparison, e error) {
	e = c.call(ctx, p, "/simulations/"+url.PathEscape(id)+"/compare?with="+url.QueryEscape(base), nil, &r)
	return
}
