package agentsystem

import (
	"context"
	"fmt"
	"strings"
)

const EvaluationTopic = "system.evaluation"

type CaptureRequest struct {
	Reply       string `json:"reply,omitempty"`
	TraceID     string `json:"trace_id,omitempty" yaml:"trace_id,omitempty"`
	ActivityID  string `json:"activity_id,omitempty" yaml:"activity_id,omitempty"`
	ExecutionID string `json:"execution_id,omitempty" yaml:"execution_id,omitempty"`
	AgentID     int64  `json:"agent_id,omitempty" yaml:"agent_id,omitempty"`
	Message     string `json:"message,omitempty" yaml:"message,omitempty"`
	Expected    string `json:"expected,omitempty" yaml:"expected,omitempty"`
	Snapshot    string `json:"snapshot,omitempty" yaml:"snapshot,omitempty"`
}
type CapturedScenario struct {
	Base           int      `json:"base" yaml:"base"`
	SourceRevision int      `json:"source_revision,omitempty" yaml:"source_revision,omitempty"`
	Scenario       Scenario `json:"scenario" yaml:"scenario"`
	Warnings       []string `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}
type EvaluationRequest struct {
	Key         string `json:"key,omitempty" yaml:"key,omitempty"`
	Base        int    `json:"base" yaml:"base"`
	AllowModels bool   `json:"allow_models,omitempty" yaml:"allow_models,omitempty"`
}
type EvaluationBaseline struct {
	ID             string  `json:"id"`
	Revision       int     `json:"revision"`
	Reliability    float64 `json:"reliability"`
	MeanCostUSD    float64 `json:"mean_cost_usd"`
	MeanDurationMS float64 `json:"mean_duration_ms"`
}
type EvaluationRun struct {
	// NotJudged runs count neither for nor against reliability.
	NotJudged      int                 `json:"not_judged,omitempty" yaml:"not_judged,omitempty"`
	TestsVersion   int                 `json:"tests_version,omitempty" yaml:"tests_version,omitempty"`
	CostUnknown    bool                `json:"cost_unknown,omitempty" yaml:"cost_unknown,omitempty"`
	MeanQuality    *float64            `json:"mean_quality,omitempty" yaml:"mean_quality,omitempty"`
	Judged         int                 `json:"judged,omitempty" yaml:"judged,omitempty"`
	MeanScore      *float64            `json:"mean_score,omitempty" yaml:"mean_score,omitempty"`
	SuiteDigest    string              `json:"suite_digest,omitempty"`
	Baseline       *EvaluationBaseline `json:"baseline,omitempty"`
	Key            string              `json:"key,omitempty" yaml:"key,omitempty"`
	ID             string              `json:"id" yaml:"id"`
	ProjectID      string              `json:"project_id" yaml:"project_id"`
	Revision       int                 `json:"revision" yaml:"revision"`
	Author         int64               `json:"author" yaml:"author"`
	Origin         string              `json:"origin" yaml:"origin"`
	InstallID      int64               `json:"install_id,omitempty" yaml:"install_id,omitempty"`
	Status         string              `json:"status" yaml:"status"`
	Policy         Evaluation          `json:"policy" yaml:"policy"`
	StartedAt      string              `json:"started_at" yaml:"started_at"`
	UpdatedAt      string              `json:"updated_at" yaml:"updated_at"`
	Total          int                 `json:"total" yaml:"total"`
	Completed      int                 `json:"completed" yaml:"completed"`
	Passed         int                 `json:"passed" yaml:"passed"`
	Regressions    int                 `json:"regressions" yaml:"regressions"`
	Reliability    float64             `json:"reliability" yaml:"reliability"`
	MeanDurationMS float64             `json:"mean_duration_ms" yaml:"mean_duration_ms"`
	MeanCostUSD    float64             `json:"mean_cost_usd" yaml:"mean_cost_usd"`
	Tokens         int                 `json:"tokens" yaml:"tokens"`
	ActiveRun      string              `json:"active_run,omitempty" yaml:"active_run,omitempty"`
	Error          string              `json:"error,omitempty" yaml:"error,omitempty"`
	Results        []EvaluationResult  `json:"results,omitempty" yaml:"results,omitempty"`
}
type EvaluationResult struct {
	NotJudged        bool         `json:"not_judged,omitempty" yaml:"not_judged,omitempty"`
	Scenario         string       `json:"scenario" yaml:"scenario"`
	Repetition       int          `json:"repetition" yaml:"repetition"`
	Fingerprint      string       `json:"fingerprint" yaml:"fingerprint"`
	Run              TrialResult  `json:"run" yaml:"run"`
	Passed           bool         `json:"passed" yaml:"passed"`
	Problems         []string     `json:"problems,omitempty" yaml:"problems,omitempty"`
	Previous         *TrialResult `json:"previous,omitempty" yaml:"previous,omitempty"`
	PreviousRevision int          `json:"previous_revision,omitempty" yaml:"previous_revision,omitempty"`
	Comparison       *Comparison  `json:"comparison,omitempty" yaml:"comparison,omitempty"`
}
type EvaluationSchedule struct {
	NextRun          string `json:"next_run"`
	ApprovalRequired bool   `json:"approval_required,omitempty"`
}
type SystemHealth struct {
	TestsVersion     int                           `json:"tests_version"`
	Schedules        map[string]EvaluationSchedule `json:"schedules,omitempty"`
	Evaluations      map[string]Evaluation         `json:"evaluations,omitempty"`
	Revision         int                           `json:"revision" yaml:"revision"`
	Policy           Evaluation                    `json:"policy" yaml:"policy"`
	CanDecide        bool                          `json:"can_decide,omitempty" yaml:"can_decide,omitempty"`
	NextRun          string                        `json:"next_run,omitempty" yaml:"next_run,omitempty"`
	ApprovalRequired bool                          `json:"approval_required,omitempty" yaml:"approval_required,omitempty"`
	PendingProposals int                           `json:"pending_proposals" yaml:"pending_proposals"`
	Latest           *EvaluationRun                `json:"latest,omitempty" yaml:"latest,omitempty"`
	History          []EvaluationRun               `json:"history" yaml:"history"`
}
type EvaluationReceipt struct {
	Key         string `json:"key,omitempty" yaml:"key,omitempty"`
	ID          string `json:"id" yaml:"id"`
	Revision    int    `json:"revision" yaml:"revision"`
	Status      string `json:"status" yaml:"status"`
	Total       int    `json:"total" yaml:"total"`
	Completed   int    `json:"completed" yaml:"completed"`
	Passed      int    `json:"passed" yaml:"passed"`
	Regressions int    `json:"regressions" yaml:"regressions"`
}

func (c Client) CaptureScenario(ctx context.Context, p string, in CaptureRequest) (out CapturedScenario, err error) {
	err = c.call(ctx, p, "/capture", in, &out)
	return
}
func (c Client) Health(ctx context.Context, p string) (out SystemHealth, err error) {
	err = c.call(ctx, p, "/health", nil, &out)
	return
}
func (c Client) Evaluate(ctx context.Context, p string, in EvaluationRequest) (out EvaluationRun, err error) {
	err = c.call(ctx, p, "/evaluations", in, &out)
	return
}
func (c Client) Evaluation(ctx context.Context, p, id string) (EvaluationRun, error) {
	return c.evaluation(ctx, p, id, "", nil)
}
func (c Client) CancelEvaluation(ctx context.Context, p, id string) (EvaluationRun, error) {
	return c.evaluation(ctx, p, id, "/cancel", struct{}{})
}
func (c Client) evaluation(ctx context.Context, p, id, op string, in any) (out EvaluationRun, err error) {
	if id == "" || strings.ContainsAny(id, "./\\?#%") {
		return out, fmt.Errorf("invalid evaluation id")
	}
	err = c.call(ctx, p, "/evaluations/"+id+op, in, &out)
	return
}
func (c Client) SetEvaluationConsent(ctx context.Context, p string, in EvaluationRequest) (out SystemHealth, err error) {
	err = c.call(ctx, p, "/evaluation-consent", in, &out)
	return
}
