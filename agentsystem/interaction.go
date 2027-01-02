package agentsystem

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
)

// InteractionTopic is published on the existing apteva-server AppBus lane.
// Decode the event data into Interaction. Messages and steps are private.
const InteractionTopic = "system.interaction"

// WorkTopic announces changes of work items on the same lane. Decode the event
// data into WorkItem. Titles, instructions and results are private.
const WorkTopic = "system.work"

// Server adds these to a trace when an agent goes quiet with a question or work
// open: a reminder to the agent, then one notice to whoever asked. Participants
// cannot send them. A question stays StatusUnanswered until a late reply.
const (
	ActionRemind     = "remind"
	ActionNotice     = "notice"
	StatusUnanswered = "unanswered"
	StatusCancelled  = "cancelled"
)

// Input never carries a sender, project, thread, execution or trace identity.
// Those are derived from the authenticated caller and the parent interaction.
type Input struct {
	Agent     string `json:"agent,omitempty"`
	Action    string `json:"action"`
	Key       string `json:"key"`
	Message   string `json:"message"`
	To        string `json:"to,omitempty"`
	Interface string `json:"interface,omitempty"`
	Group     string `json:"group,omitempty"`
	Parent    string `json:"parent_id,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	// A delegation creates a work item, and so does an external input with a
	// title. Due is its deadline.
	Title string `json:"title,omitempty"`
	Due   string `json:"due,omitempty"`
	// Conversation is what an external input belongs to, such as customer=42.
	// What agents send stays in the conversation that they work in.
	Conversation string `json:"conversation,omitempty"`
	// Urgent goes ahead of all that wait. What an agent sends because of an
	// urgent message is urgent too.
	Urgent bool `json:"urgent,omitempty"`
	// Expires is how long the message is of use, such as 2h. It is dropped if
	// it did not arrive by then.
	Expires string `json:"expires,omitempty"`
	// Choices are the suggested answers of a request to a person.
	Choices []string `json:"choices,omitempty"`
	// Files are references of files that the sending agent can read. The
	// recipient gets access to exactly these files.
	Files []string `json:"files,omitempty"`
	// Data goes with a reply. It has to fit the result schema of the agent.
	Data map[string]any `json:"data,omitempty"`
}

// File describes a file that goes with a message. Ref is an identifier, not an
// access grant. The Server keeps the file for as long as the message.
type File struct {
	File     bool   `json:"_file"`
	Ref      string `json:"ref"`
	Filename string `json:"filename,omitempty"`
	MIMEType string `json:"mimeType"`
	Size     int64  `json:"size"`
}

// HasFile reports whether the name of one file contains the text.
func HasFile(files []File, text string) bool {
	return text == "" || slices.ContainsFunc(files, func(f File) bool {
		return strings.Contains(strings.ToLower(f.Filename), strings.ToLower(text))
	})
}

// SavedPermission describes a current permission for display, never authorization.
type SavedPermission struct {
	Scope        string `json:"scope"`
	AnyArguments bool   `json:"any_arguments"`
	Expires      string `json:"expires,omitempty"`
}

// Approval is one exact tool call that waits for the owner. The approval is
// valid once and only for the same arguments.
type Approval struct {
	Recommendation string `json:"recommendation,omitempty"`
	// Policy context is stamped by the gateway, never supplied by a tool.
	Rememberable      bool             `json:"rememberable,omitempty"`
	AllowAnyArguments bool             `json:"allow_any_arguments,omitempty"`
	SavedPermission   *SavedPermission `json:"saved_permission,omitempty"`
	ReviewAgent       string           `json:"review_agent,omitempty"`
	ReviewID          int64            `json:"review_id,omitempty"`
	Advisory          bool             `json:"advisory,omitempty"`
	TargetKind        string           `json:"target_kind,omitempty"`
	TargetID          int64            `json:"target_id,omitempty"`
	Generation        int64            `json:"generation,omitempty"`
	Binding           string           `json:"binding,omitempty"`
	ThreadScope       string           `json:"thread_scope,omitempty"`

	// Display metadata only. Reason is agent supplied. Span IDs correlate
	// attempts with telemetry and never grant or imply successful execution.
	Reason      string         `json:"reason,omitempty"`
	ReadOnly    bool           `json:"read_only,omitempty"`
	SpanID      string         `json:"span_id,omitempty"`
	UsedSpanID  string         `json:"used_span_id,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
	Fingerprint string         `json:"fingerprint,omitempty"`
	Capability  string         `json:"capability"`
	Tool        string         `json:"tool"`
	Arguments   map[string]any `json:"arguments,omitempty"`
	// Status is one of the Approval constants, such as ApprovalWaiting.
	Status string `json:"status,omitempty"`
}

// Upload carries an operator file in the same authenticated request as its
// message or work item. The server assigns the durable reference.
type Upload struct {
	Filename string `json:"filename"`
	MIMEType string `json:"mimeType"`
	Data     []byte `json:"data"`
}

type Interaction struct {
	// These fields are populated on operator reads only.
	CanAnswer     *bool     `json:"can_answer,omitempty"`
	TrackedWorkID string    `json:"tracked_work_id,omitempty"`
	WorkStatus    string    `json:"work_status,omitempty"`
	Title         string    `json:"title,omitempty"`
	Due           string    `json:"due,omitempty"`
	Choices       []string  `json:"choices,omitempty"`
	Approval      *Approval `json:"approval,omitempty"`
	Files         []File    `json:"files,omitempty"`
	// Data is the structured part of a reply.
	Data map[string]any `json:"data,omitempty"`
	// Decision is approve or reject, on the reply to an approval.
	Decision string `json:"decision,omitempty"`
	// Choice is the suggested answer that the owner chose, on the reply to a
	// request with choices. It is empty when the owner wrote something else.
	Choice string `json:"choice,omitempty"`
	// App names the app that asked the owner.
	App string `json:"app,omitempty"`

	// Trigger is the trigger that sent this message.
	Trigger string `json:"trigger,omitempty"`

	Conversation string `json:"conversation,omitempty"`
	Urgent       bool   `json:"urgent,omitempty"`
	// ExpiresAt is when the message is dropped if it did not arrive.
	ExpiresAt string `json:"expires_at,omitempty"`
	// Group is the group that the sender named, if one of it was chosen.
	Group string `json:"group,omitempty"`

	// WorkID is the work that the message is about. The status of the message
	// says nothing about the work.
	WorkID string `json:"work_id,omitempty"`
	// WorkOnly marks an internal work thread, separate from the operator's chats.
	WorkOnly bool `json:"work_only,omitempty"`

	SimulationID string `json:"simulation_id,omitempty"`
	ID           string `json:"id"`
	TraceID      string `json:"trace_id"`
	Parent       string `json:"parent_id,omitempty"`
	Revision     int    `json:"revision"`
	Action       string `json:"action"`
	From         string `json:"from"`
	To           string `json:"to"`
	SenderID     int64  `json:"sender_id,omitempty"`
	RecipientID  int64  `json:"recipient_id,omitempty"`
	InstallID    int64  `json:"install_id,omitempty"`
	UserID       int64  `json:"user_id,omitempty"`
	Message      string `json:"message,omitempty"`
	Status       string `json:"status"`
	Outcome      string `json:"outcome,omitempty"`
	Problem      string `json:"problem,omitempty"`
	ExecutionID  string `json:"execution_id,omitempty"`
	Lifecycle    string `json:"lifecycle,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	Duplicate    bool   `json:"duplicate,omitempty"`
	Steps        []Step `json:"steps,omitempty"`
}
type Step struct {
	SpanID       string `json:"span_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
	ReasonSource string `json:"reason_source,omitempty"`
	Time         string `json:"time"`
	Type         string `json:"type"`
	Name         string `json:"name,omitempty"`
	Success      *bool  `json:"success,omitempty"`
}

const RuntimeProtocol = "agentsystem/v1"

type Runtime struct {
	Protocol      string               `json:"protocol,omitempty"`
	ServerVersion string               `json:"server_version,omitempty"`
	CoreVersion   string               `json:"core_version,omitempty"`
	Features      []string             `json:"features,omitempty"`
	ProjectID     string               `json:"project_id,omitempty"`
	AgentIDs      map[string]int64     `json:"agent_ids,omitempty"`
	Parallel      int                  `json:"parallel,omitempty"`
	Enabled       bool                 `json:"enabled"`
	Revision      int                  `json:"revision"`
	Relationships []Relationship       `json:"relationships"`
	Interfaces    map[string]Interface `json:"interfaces,omitempty"`
	Agents        map[string]string    `json:"agents"`
	Groups        map[string]Group     `json:"groups,omitempty"`
}
type History struct {
	Interactions []Interaction `json:"interactions"`
	Next         string        `json:"next,omitempty"`
}

func (c Client) Runtime(ctx context.Context, p string) (v Runtime, e error) {
	e = c.call(ctx, p, "/runtime", nil, &v)
	return
}

// SystemTarget selects one explicit external destination. The receiving
// thread is delivery context, never a routing selector.
type SystemTarget struct {
	Agent     string `json:"agent,omitempty"`
	Interface string `json:"interface,omitempty"`
}

func (t SystemTarget) Validate() error {
	if (t.Agent == "") == (t.Interface == "") || strings.TrimSpace(t.Agent) != t.Agent || strings.TrimSpace(t.Interface) != t.Interface {
		return errors.New("select exactly one agent or named interface")
	}
	return nil
}
func (c Client) Receive(ctx context.Context, p, key, iface, message string) (Interaction, error) {
	return c.ReceiveTarget(ctx, p, key, SystemTarget{Interface: iface}, message)
}
func (c Client) ReceiveTarget(ctx context.Context, p, key string, target SystemTarget, message string) (v Interaction, e error) {
	if e = target.Validate(); e != nil {
		return
	}
	e = c.call(ctx, p, "/interactions", Input{Action: "receive", Key: key, Agent: target.Agent, Interface: target.Interface, Message: message}, &v)
	return
}

// ReceiveWithFiles sends a message and its attachments in one operation.
func (c Client) ReceiveWithFiles(ctx context.Context, p string, in Input, uploads []Upload) (v Interaction, e error) {
	e = c.call(ctx, p, "/interactions", struct {
		Input
		Uploads []Upload `json:"uploads,omitempty"`
	}{in, uploads}, &v)
	return
}

func (c Client) Interactions(ctx context.Context, p, trace, cursor string) (v History, e error) {
	q := url.Values{"trace_id": {trace}, "before": {cursor}}
	e = c.call(ctx, p, "/interactions?"+q.Encode(), nil, &v)
	return
}
