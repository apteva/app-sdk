package agentsystem

import (
	"context"
	"errors"
	"net/url"
)

// A work item is something that has to be done. It is a record of its own, apart
// from messages: it can exist without one, change hands, open again and have
// parts. A message can be about work (Interaction.WorkID), but neither changes
// the other. The message that hands over new work has the ID of the work. Whoever
// does the work ends it by handing in a result.
const (
	WorkScheduled = "scheduled"
	WorkOpen      = "open"
	WorkWorking   = "working"
	WorkWaiting   = "waiting"
	WorkDone      = "done"
	WorkFailed    = "failed"
	WorkCancelled = "cancelled"
)

// WorkFinal reports whether work has ended. Only reopening can change it.
func WorkFinal(status string) bool {
	return status == WorkDone || status == WorkFailed || status == WorkCancelled
}

type WorkItem struct {
	ID      string `json:"id"`
	TraceID string `json:"trace_id"`
	// SourceID identifies an existing chat message tracked without redelivery.
	SourceID string `json:"source_id,omitempty"`
	// Parent is the work that this is a part of.
	Parent       string `json:"parent_id,omitempty"`
	Title        string `json:"title"`
	Instructions string `json:"instructions,omitempty"`
	// Owner does the work. It is empty while nobody was chosen.
	Owner        string `json:"owner"`
	OwnerID      int64  `json:"owner_id,omitempty"`
	Requester    string `json:"requester"`
	RequesterID  int64  `json:"requester_id,omitempty"`
	InstallID    int64  `json:"install_id,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	// Trigger is the trigger that created the work.
	Trigger string `json:"trigger,omitempty"`
	Status  string `json:"status"`
	// Waiting says what the work waits for: a reason the owner gave, or a
	// teammate or person who has not answered yet.
	// BlockedBy distinguishes pending approvals and questions from a timed wait.
	BlockedBy string `json:"blocked_by,omitempty"`
	Waiting   string `json:"waiting,omitempty"`
	Until     string `json:"until,omitempty"`
	Due       string `json:"due,omitempty"`
	Overdue   bool   `json:"overdue,omitempty"`
	// Problem is a warning, such as a missing answer. It is not a status.
	Problem string `json:"problem,omitempty"`
	Result  string `json:"result,omitempty"`
	// Data is the structured part of the result.
	Data map[string]any `json:"data,omitempty"`
	// Files came with the work, ResultFiles with its result.
	Files       []File `json:"files,omitempty"`
	ResultFiles []File `json:"result_files,omitempty"`
	// Progress holds the latest updates, oldest first.
	Progress []Progress `json:"progress,omitempty"`
	// Events contains up to 200 recent changes, oldest first. Only a request
	// for one item has it.
	Events    []WorkEvent `json:"events,omitempty"`
	CreatedAt string      `json:"created_at"`
	UpdatedAt string      `json:"updated_at"`
}

// WorkEvent is one change of a work item: who did what, when and why. By is an
// agent, a person, an app or the system.
type WorkEvent struct {
	UserID int64  `json:"user_id,omitempty"`
	Action string `json:"action"`
	By     string `json:"by"`
	Note   string `json:"note,omitempty"`
	At     string `json:"at"`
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

// WorkUpdate changes one work item, or creates one.
//
// Whoever does the work may wait, resume, report progress and finish. Whoever
// asked for it, and the project owner, may assign it to another agent, move the
// deadline, cancel, finish and reopen it. An app may move the deadline, report
// progress, cancel and finish work that it created. Nobody can assign or reopen
// that work, because the app waits for one answer. Create is for people. It needs
// a title and takes an agent, or none to choose one later. Accept records work
// that an agent agreed to in a conversation. It needs a title and no ID.
//
// Reason is required to wait, cancel and reopen. It is the text of a progress
// update and the result of finished work. Done and Total count the steps.
type WorkUpdate struct {
	// Key identifies one create or accept operation. Reuse it only for retries.
	Key string `json:"key,omitempty"`
	// SourceID links a commitment to an existing input without sending it again.
	SourceID string `json:"source_id,omitempty"`
	// Uploads are stored atomically with a new operator-created item.
	Uploads []Upload `json:"uploads,omitempty"`
	ID      string   `json:"id,omitempty"`
	Action  string   `json:"action" enum:"create,accept,assign,wait,resume,progress,finish,cancel,reopen,due"`
	Title   string   `json:"title,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Until   string   `json:"until,omitempty"`
	Due     string   `json:"due,omitempty"`
	Done    int      `json:"done,omitempty"`
	Total   int      `json:"total,omitempty"`
	// Agent does the work from now on. It can name a group.
	Agent string `json:"agent,omitempty"`
	// Message holds the instructions of created work.
	Message string `json:"message,omitempty"`
	// Parent makes created work a part of other work.
	Parent string `json:"parent_id,omitempty"`
}

// The states of an approval. It ends as approved, rejected or cancelled.
const (
	ApprovalWaiting   = "waiting"
	ApprovalApproved  = "approved"
	ApprovalRejected  = "rejected"
	ApprovalCancelled = "cancelled"
)

// ApprovalRecord is one exact tool call that needs a person, and what was
// decided. The message that asked for it has the same ID. Used is when the call
// went through: an approval counts once.
type ApprovalRecord struct {
	ID string `json:"id"`
	Approval
	Agent        string `json:"agent"`
	AgentID      int64  `json:"agent_id"`
	Approver     string `json:"approver"`
	Conversation string `json:"conversation,omitempty"`
	WorkID       string `json:"work_id,omitempty"`
	TraceID      string `json:"trace_id"`
	Note         string `json:"note,omitempty"`
	DecidedBy    int64  `json:"decided_by,omitempty"`
	CreatedAt    string `json:"created_at"`
	DecidedAt    string `json:"decided_at,omitempty"`
	UsedAt       string `json:"used_at,omitempty"`
	// Owner-only history of calls admitted under a remembered permission.
	// This is independent of one-time consumption and tool success.
	RememberedCalls  int64  `json:"remembered_calls,omitempty"`
	LastRememberedAt string `json:"last_remembered_at,omitempty"`
}

type Approvals struct {
	Approvals []ApprovalRecord `json:"approvals"`
	Next      string           `json:"next,omitempty"`
}

// Answer is what the owner says to one request.
type Answer struct {
	ID       string `json:"id"`
	Decision string `json:"decision,omitempty" enum:"approve,reject"`
	Message  string `json:"message,omitempty"`
}

// Requests lists what waits for the owner.
type Requests struct {
	Next     string        `json:"next,omitempty"`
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
	return c.WorkPage(ctx, p, agent, open, "")
}

func (c Client) WorkPage(ctx context.Context, p, agent string, open bool, before string) (v WorkList, e error) {
	q := url.Values{}
	if before != "" {
		q.Set("before", before)
	}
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
func (c Client) WorkItem(ctx context.Context, p, id string) (v WorkItem, e error) {
	var list WorkList
	if e = c.call(ctx, p, "/work?"+url.Values{"id": {id}}.Encode(), nil, &list); e == nil && len(list.Items) == 0 {
		e = errors.New("unknown work item")
	} else if e == nil {
		v = list.Items[0]
	}
	return
}

// Approvals lists tool calls that needed a person, newest first.
func (c Client) Approvals(ctx context.Context, p, before string) (v Approvals, e error) {
	q := url.Values{}
	if before != "" {
		q.Set("before", before)
	}
	e = c.call(ctx, p, "/approvals?"+q.Encode(), nil, &v)
	return
}
func (c Client) Requests(ctx context.Context, p string) (v Requests, e error) {
	return c.RequestsPage(ctx, p, "")
}

func (c Client) RequestsPage(ctx context.Context, p, after string) (v Requests, e error) {
	path := "/requests"
	if after != "" {
		path += "?after=" + url.QueryEscape(after)
	}
	e = c.call(ctx, p, path, nil, &v)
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
