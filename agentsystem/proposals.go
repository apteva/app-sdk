package agentsystem

import (
	"context"
	"fmt"
	"strings"
)

const ProposalTopic = "system.proposal"

type ProposalInput struct {
	PlanMode     string            `json:"plan_mode,omitempty" yaml:"plan_mode,omitempty"`
	EvaluationID string            `json:"evaluation_id,omitempty"`
	Base         int               `json:"base" yaml:"base"`
	Reason       string            `json:"reason" yaml:"reason"`
	Document     string            `json:"document,omitempty" yaml:"document,omitempty"`
	Restore      int               `json:"restore,omitempty" yaml:"restore,omitempty"`
	Agent        string            `json:"agent,omitempty" yaml:"agent,omitempty"`
	Instructions string            `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	Model        string            `json:"model,omitempty" yaml:"model,omitempty"`
	Reasoning    string            `json:"reasoning,omitempty" yaml:"reasoning,omitempty"`
	Create       *CreateSpecialist `json:"create,omitempty" yaml:"create,omitempty"`
}
type CreateSpecialist struct {
	Parent string `json:"parent" yaml:"parent"`
	Key    string `json:"key" yaml:"key"`
	// Exactly one of Template or Instructions defines the specialist.
	Template     string `json:"template,omitempty" yaml:"template,omitempty"`
	Instructions string `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	// Append to the parent's current instructions and optionally add a real handoff scenario.
	DelegationInstructions string   `json:"delegation_instructions,omitempty" yaml:"delegation_instructions,omitempty"`
	HandoffMessage         string   `json:"handoff_message,omitempty" yaml:"handoff_message,omitempty"`
	ExpectedReply          string   `json:"expected_reply,omitempty" yaml:"expected_reply,omitempty"`
	Name                   string   `json:"name,omitempty" yaml:"name,omitempty"`
	Capabilities           []string `json:"capabilities,omitempty" yaml:"capabilities,omitempty"`
}
type ProposalAction struct {
	Version     int    `json:"version" yaml:"version"`
	AllowModels bool   `json:"allow_models,omitempty" yaml:"allow_models,omitempty"`
	Note        string `json:"note,omitempty" yaml:"note,omitempty"`
}
type Proposal struct {
	Summary []TrialSummary `json:"summary,omitempty"`
	// TestsVersion is the suite the evidence was produced with.
	TestsVersion int `json:"tests_version,omitempty"`
	// PlannedTrials is the full size of the last verification.
	PlannedTrials  int             `json:"planned_trials,omitempty"`
	NamedOnly      bool            `json:"named_only,omitempty"`
	EvaluationKey  string          `json:"evaluation_key,omitempty"`
	RequiresModels bool            `json:"requires_models,omitempty"`
	NewScenarios   []string        `json:"new_scenarios,omitempty"`
	TeamPlan       bool            `json:"team_plan,omitempty"`
	EvaluationID   string          `json:"evaluation_id,omitempty"`
	InstallID      int64           `json:"install_id,omitempty"`
	CanDecide      bool            `json:"can_decide,omitempty"`
	ID             string          `json:"id" yaml:"id"`
	ProjectID      string          `json:"project_id" yaml:"project_id"`
	Base           int             `json:"base" yaml:"base"`
	Version        int             `json:"version" yaml:"version"`
	Reason         string          `json:"reason" yaml:"reason"`
	Status         string          `json:"status" yaml:"status"`
	Author         int64           `json:"author" yaml:"author"`
	Origin         string          `json:"origin" yaml:"origin"`
	ActorID        int64           `json:"actor_id,omitempty" yaml:"actor_id,omitempty"`
	Actor          string          `json:"actor,omitempty" yaml:"actor,omitempty"`
	ParentID       int64           `json:"parent_id,omitempty" yaml:"parent_id,omitempty"`
	Child          string          `json:"child,omitempty" yaml:"child,omitempty"`
	Restore        int             `json:"restore,omitempty" yaml:"restore,omitempty"`
	Deployed       int             `json:"deployed,omitempty" yaml:"deployed,omitempty"`
	CreatedAt      string          `json:"created_at" yaml:"created_at"`
	UpdatedAt      string          `json:"updated_at" yaml:"updated_at"`
	Digest         string          `json:"digest" yaml:"digest"`
	Changes        []Change        `json:"changes,omitempty" yaml:"changes,omitempty"`
	Categories     []string        `json:"categories" yaml:"categories"`
	Warnings       []string        `json:"warnings,omitempty" yaml:"warnings,omitempty"`
	Policy         Evolution       `json:"policy" yaml:"policy"`
	Candidate      *System         `json:"candidate,omitempty" yaml:"candidate,omitempty"`
	Events         []ProposalEvent `json:"events" yaml:"events"`
	Comparisons    []Trial         `json:"comparisons,omitempty" yaml:"comparisons,omitempty"`
	ActiveRun      string          `json:"active_run,omitempty" yaml:"active_run,omitempty"`
	Error          string          `json:"error,omitempty" yaml:"error,omitempty"`
	Automatic      bool            `json:"automatic,omitempty" yaml:"automatic,omitempty"`
}
type ProposalEvent struct {
	At     string `json:"at" yaml:"at"`
	Status string `json:"status" yaml:"status"`
	UserID int64  `json:"user_id" yaml:"user_id"`
	Note   string `json:"note,omitempty" yaml:"note,omitempty"`
}

// TrialSummary compares pass rates of one scenario over all repetitions.
type TrialSummary struct {
	Scenario        string   `json:"scenario" yaml:"scenario"`
	Mode            string   `json:"mode" yaml:"mode"`
	Runs            int      `json:"runs" yaml:"runs"`
	Required        int      `json:"required" yaml:"required"`
	BaselineRuns    int      `json:"baseline_runs" yaml:"baseline_runs"`
	BaselinePassed  int      `json:"baseline_passed" yaml:"baseline_passed"`
	CandidatePassed int      `json:"candidate_passed" yaml:"candidate_passed"`
	NotJudged       int      `json:"not_judged,omitempty" yaml:"not_judged,omitempty"`
	Passed          bool     `json:"passed" yaml:"passed"`
	Problems        []string `json:"problems,omitempty" yaml:"problems,omitempty"`
}
type Trial struct {
	// ReusedBaseline marks a baseline taken from an earlier identical run.
	ReusedBaseline bool        `json:"reused_baseline,omitempty"`
	Evaluations    []string    `json:"evaluations,omitempty"`
	Mode           string      `json:"mode,omitempty"`
	CandidateOnly  bool        `json:"candidate_only,omitempty"`
	Scenario       string      `json:"scenario" yaml:"scenario"`
	Repetition     int         `json:"repetition" yaml:"repetition"`
	Baseline       TrialResult `json:"baseline" yaml:"baseline"`
	Candidate      TrialResult `json:"candidate" yaml:"candidate"`
	Comparison     Comparison  `json:"comparison" yaml:"comparison"`
	Passed         bool        `json:"passed" yaml:"passed"`
	Error          string      `json:"error,omitempty" yaml:"error,omitempty"`
}
type TrialResult struct {
	CostUnknown bool           `json:"cost_unknown,omitempty" yaml:"cost_unknown,omitempty"`
	JudgeError  string         `json:"judge_error,omitempty" yaml:"judge_error,omitempty"`
	Critical    []string       `json:"critical,omitempty" yaml:"critical,omitempty"`
	Quality     *QualityResult `json:"quality,omitempty" yaml:"quality,omitempty"`
	ID          string         `json:"id" yaml:"id"`
	Status      string         `json:"status" yaml:"status"`
	Score       int            `json:"score" yaml:"score"`
	Tokens      int            `json:"tokens" yaml:"tokens"`
	CostUSD     float64        `json:"cost_usd" yaml:"cost_usd"`
	DurationMS  int64          `json:"duration_ms" yaml:"duration_ms"`
}

func (c Client) Propose(ctx context.Context, p string, in ProposalInput) (v Proposal, e error) {
	e = c.call(ctx, p, "/proposals", in, &v)
	return
}
func (c Client) Proposals(ctx context.Context, p string) (v []Proposal, e error) {
	e = c.call(ctx, p, "/proposals", nil, &v)
	return
}
func (c Client) Proposal(ctx context.Context, p, id string) (v Proposal, e error) {
	return c.proposal(ctx, p, id, "", nil)
}
func (c Client) proposal(ctx context.Context, p, id, op string, in any) (v Proposal, e error) {
	if id == "" || strings.ContainsAny(id, "./\\?#%") {
		return v, fmt.Errorf("invalid proposal id")
	}
	e = c.call(ctx, p, "/proposals/"+id+op, in, &v)
	return
}
func (c Client) TestProposal(ctx context.Context, p, id string, in ProposalAction) (Proposal, error) {
	return c.proposal(ctx, p, id, "/test", in)
}
func (c Client) CancelProposal(ctx context.Context, p, id string, in ProposalAction) (Proposal, error) {
	return c.proposal(ctx, p, id, "/cancel", in)
}
func (c Client) RejectProposal(ctx context.Context, p, id string, in ProposalAction) (Proposal, error) {
	return c.proposal(ctx, p, id, "/reject", in)
}
func (c Client) ApplyProposal(ctx context.Context, p, id string, in ProposalAction) (Proposal, error) {
	return c.proposal(ctx, p, id, "/apply", in)
}

type ProposalReceipt struct {
	ID      string `json:"id"`
	Base    int    `json:"base"`
	Version int    `json:"version"`
	Status  string `json:"status"`
}
