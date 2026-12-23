package agentsystem

import (
	"context"
	"net/url"
)

// A work item is a delegation, or an input with a title. It exists because
// someone counts on a result. Its ID is the interaction ID, and a reply to
// that interaction completes it. There is no second record to keep in step.
const (
	WorkOpen      = "open"
	WorkWorking   = "working"
	WorkWaiting   = "waiting"
	WorkDone      = "done"
	WorkFailed    = "failed"
	WorkCancelled = "cancelled"
)

// WorkFinal reports whether a status can no longer change.
func WorkFinal(status string) bool {
	return status == WorkDone || status == WorkFailed || status == WorkCancelled
}

type WorkItem struct {
	ID           string `json:"id"`
	TraceID      string `json:"trace_id"`
	Parent       string `json:"parent_id,omitempty"`
	Title        string `json:"title"`
	Instructions string `json:"instructions,omitempty"`
	Owner        string `json:"owner"`
	OwnerID      int64  `json:"owner_id,omitempty"`
	Requester    string `json:"requester"`
	RequesterID  int64  `json:"requester_id,omitempty"`
	InstallID    int64  `json:"install_id,omitempty"`
	Status       string `json:"status"`
	// Waiting says what the work waits for: a reason the owner gave, or a
	// teammate or person who has not answered yet.
	Waiting string `json:"waiting,omitempty"`
	Until   string `json:"until,omitempty"`
	Due     string `json:"due,omitempty"`
	Overdue bool   `json:"overdue,omitempty"`
	// Problem is a warning, such as a missing answer. It is not a status.
	Problem string `json:"problem,omitempty"`
	Result  string `json:"result,omitempty"`
	// Data is the structured part of the result.
	Data map[string]any `json:"data,omitempty"`
	// Files came with the work, ResultFiles with its result.
	Files       []File `json:"files,omitempty"`
	ResultFiles []File `json:"result_files,omitempty"`
	// Progress holds the latest updates, oldest first.
	Progress  []Progress `json:"progress,omitempty"`
	CreatedAt string     `json:"created_at"`
	UpdatedAt string     `json:"updated_at"`
}

// MaxProgress is the number of updates that a work item keeps.
const MaxProgress = 20

// Progress is one short update on open work. Total is zero when the work has
// no countable steps.
type Progress struct {
	Message   string `json:"message,omitempty"`
	Done      int    `json:"done,omitempty"`
	Total     int    `json:"total,omitempty"`
	CreatedAt string `json:"created_at"`
}

type WorkList struct {
	Items []WorkItem `json:"items"`
	Next  string     `json:"next,omitempty"`
}

// WorkUpdate changes one open work item. The owner may wait or resume. The
// requester may cancel or move the deadline. The owner, and an app for the work
// that it created, may report progress. Reason is required to wait or cancel,
// and is the text of a progress update. Done and Total count its steps. An agent accepts work that it agreed to in a conversation. That
// needs a title and no ID.
type WorkUpdate struct {
	ID     string `json:"id,omitempty"`
	Action string `json:"action" enum:"accept,wait,resume,cancel,due,progress"`
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason,omitempty"`
	Until  string `json:"until,omitempty"`
	Due    string `json:"due,omitempty"`
	Done   int    `json:"done,omitempty"`
	Total  int    `json:"total,omitempty"`
}

// Answer is what the owner says to one request.
type Answer struct {
	ID       string `json:"id"`
	Decision string `json:"decision,omitempty" enum:"approve,reject"`
	Message  string `json:"message,omitempty"`
}

// Requests lists what waits for the owner.
type Requests struct {
	Requests []Interaction `json:"requests"`
}

// OwnerInbox is what an inbox shows to the owner: open questions, oldest first,
// and the latest messages that need no answer, newest first.
type OwnerInbox struct {
	Requests []Interaction `json:"requests"`
	Messages []Interaction `json:"messages"`
}

// BudgetStatus is the live use of one budget. Agent is empty for the project.
type BudgetStatus struct {
	Agent   string `json:"agent,omitempty"`
	Budget  Budget `json:"budget"`
	Used    Usage  `json:"used"`
	Percent int    `json:"percent"`
	Extra   int    `json:"extra,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
	Resets  string `json:"resets"`
}

// Budgets lists the live use of every budget of a project.
type Budgets struct {
	Budgets []BudgetStatus `json:"budgets"`
}

func (c Client) Work(ctx context.Context, p, agent string, open bool) (v WorkList, e error) {
	q := url.Values{}
	if agent != "" {
		q.Set("agent", agent)
	}
	if open {
		q.Set("open", "1")
	}
	e = c.call(ctx, p, "/work?"+q.Encode(), nil, &v)
	return
}
func (c Client) UpdateWork(ctx context.Context, p string, in WorkUpdate) (v WorkItem, e error) {
	e = c.call(ctx, p, "/work", in, &v)
	return
}
func (c Client) Requests(ctx context.Context, p string) (v Requests, e error) {
	e = c.call(ctx, p, "/requests", nil, &v)
	return
}
func (c Client) Budgets(ctx context.Context, p string) (v Budgets, e error) {
	e = c.call(ctx, p, "/budgets", nil, &v)
	return
}
func (c Client) Schedules(ctx context.Context, p string) (v Schedules, e error) {
	e = c.call(ctx, p, "/schedules", nil, &v)
	return
}
func (c Client) RunTrigger(ctx context.Context, p string, in RunTrigger) (v Interaction, e error) {
	e = c.call(ctx, p, "/schedules", in, &v)
	return
}
func (c Client) Answer(ctx context.Context, p string, in Answer) (v Interaction, e error) {
	e = c.call(ctx, p, "/requests", in, &v)
	return
}
