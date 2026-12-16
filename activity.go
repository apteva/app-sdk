package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ActivityContract describes one version of a readable projection.
type ActivityContract struct {
	Contract string `yaml:"contract" json:"contract"`
	Version  int    `yaml:"version" json:"version"`
}
type ActivityProvider struct {
	ActivityView string `json:"activity_view,omitempty"`
	ActivityContract
	InstallID int64  `json:"install_id,omitempty"`
	App       string `json:"app,omitempty"`
}

var activityName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
var activityID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,127}$`)

// ActivityMetadata is the safe projection returned by activity reads.
type ActivityMetadata struct {
	Source    string          `json:"source"`
	InstallID int64           `json:"install_id,omitempty"`
	Native    *NativeActivity `json:"native,omitempty"`
	ActivityContract
	Workflow      *WorkflowActivity      `json:"workflow,omitempty"`
	Task          *TaskActivity          `json:"task,omitempty"`
	Snapshot      *ActivitySnapshot      `json:"snapshot,omitempty"`
	EventID       string                 `json:"event_id,omitempty"`
	TraceID       string                 `json:"trace_id,omitempty"`
	Collaboration *CollaborationActivity `json:"collaboration,omitempty"`
	Conversation  *ConversationActivity  `json:"conversation,omitempty"`
	Mission       *MissionActivity       `json:"mission,omitempty"`
	External      *ExternalActivity      `json:"external,omitempty"`
	Custom        *CustomActivity        `json:"custom,omitempty"`
}
type WorkflowActivity struct {
	Action     string `json:"action"`
	WorkflowID string `json:"workflow_id"`
	RunID      string `json:"run_id"`
	StepID     string `json:"step_id,omitempty"`
	AgentID    int64  `json:"agent_id,omitempty"`
}
type TaskActivity struct {
	Action  string `json:"action"`
	TaskID  string `json:"task_id"`
	AgentID int64  `json:"agent_id,omitempty"`
}
type CollaborationActivity struct {
	Action           string `json:"action"`
	SenderAgentID    int64  `json:"sender_agent_id"`
	RecipientAgentID int64  `json:"recipient_agent_id"`
	CorrelationID    string `json:"correlation_id"`
}
type ConversationActivity struct {
	Action          string `json:"action"`
	ConversationID  string `json:"conversation_id"`
	AgentID         int64  `json:"agent_id"`
	PreviousAgentID int64  `json:"previous_agent_id,omitempty"`
}
type MissionActivity struct {
	Action    string `json:"action"`
	MissionID string `json:"mission_id"`
	TaskID    string `json:"task_id,omitempty"`
	AgentID   int64  `json:"agent_id,omitempty"`
}
type ExternalActivity struct {
	Action     string `json:"action"`
	Service    string `json:"service"`
	RequestID  string `json:"request_id"`
	StatusCode int    `json:"status_code,omitempty"`
}
type CustomActivity struct {
	Action   string `json:"action"`
	ObjectID string `json:"object_id"`
	AgentID  int64  `json:"agent_id,omitempty"`
}

type NativeActivity struct {
	CallID          string `json:"call_id,omitempty"`
	ActorAgentID    int64  `json:"actor_agent_id,omitempty"`
	ActorUserID     int64  `json:"actor_user_id,omitempty"`
	TargetInstallID int64  `json:"target_install_id,omitempty"`
	Operation       string `json:"operation,omitempty"`
	Service         string `json:"service,omitempty"`
	ConnectionID    int64  `json:"connection_id,omitempty"`
	DurationMS      int64  `json:"duration_ms,omitempty"`
}

func (ev TelemetryStreamEvent) ActivityMetadata() (ActivityMetadata, error) {
	var m ActivityMetadata
	err := json.Unmarshal(ev.Data, &m)
	if err == nil && m.Source != "server" && m.Source != "app" {
		err = errors.New("missing activity source")
	}
	return m, err
}

// ActivityClient reads declared providers and current project snapshots.
type ActivityClient struct {
	client  *telemetryClient
	project string
}

// ActivityAPI returns a reader for the current project, or nil without an HTTP client.
func (c *AppCtx) ActivityAPI() *ActivityClient {
	if c == nil {
		return nil
	}
	inner, project := c.platform, c.CurrentProject()
	for {
		p, ok := inner.(*projectScopedClient)
		if !ok {
			break
		}
		if project != "" && p.projectID != "" && project != p.projectID {
			return nil
		}
		if p.projectID != "" {
			project = p.projectID
		}
		inner = p.inner
	}
	h, ok := inner.(*httpPlatformClient)
	if !ok {
		return nil
	}
	return &ActivityClient{h.telemetry(), project}
}

// NewActivityReader uses the same credentials and origin restrictions as NewTelemetryClient.
func NewActivityReader(serverURL, token, project string) (*ActivityClient, error) {
	t, err := NewTelemetryClient(serverURL, token)
	if err != nil {
		return nil, err
	}
	return &ActivityClient{t.(*telemetryClient), project}, nil
}
func (c *ActivityClient) Providers(ctx context.Context) ([]ActivityProvider, error) {
	if c == nil {
		return nil, errors.New("activity unavailable")
	}
	var out []ActivityProvider
	err := c.client.get(ctx, "/activity", telemetryQueryValues(TelemetryQuery{ProjectID: c.project}), &out)
	return out, err
}

const HeaderActivityTrace = "X-Apteva-Activity-Trace"

type activityTraceKey struct{}

func WithActivityTrace(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, activityTraceKey{}, id)
}
func ActivityTrace(ctx context.Context) string {
	id, _ := ctx.Value(activityTraceKey{}).(string)
	if id == "" {
		if caller := CallerFrom(ctx); caller != nil {
			id = caller.ActivityTraceID
			if id == "" {
				id = caller.ToolCallID
			}
		}
	}
	if activityID.MatchString(id) {
		return id
	}
	return ""
}

func ValidActivityView(view string) bool {
	switch view {
	case "", "activity", "pipeline", "conversation", "progress", "files", "tasks", "publication", ActivityViewAutomation:
		return true
	}
	return false
}

// Only public display labels belong here. All project observers can see them.
type ActivitySnapshot struct {
	// Monotonically increasing within one project and installation, including after restarts.
	Revision  int64    `json:"revision"`
	Clear     bool     `json:"clear,omitempty"`
	Title     string   `json:"title,omitempty"`
	Items     []string `json:"items,omitempty"`
	Completed int      `json:"completed,omitempty"`
	Total     int      `json:"total,omitempty"`
}

type InstalledActivitySnapshot struct {
	ProjectID string           `json:"project_id"`
	InstallID int64            `json:"install_id"`
	UpdatedAt time.Time        `json:"updated_at"`
	Snapshot  ActivitySnapshot `json:"snapshot"`
}

func (a ActivitySnapshot) valid() bool {
	if a.Revision < 1 || a.Revision > 9007199254740991 || len(a.Items) > 6 || a.Completed < 0 || a.Completed > a.Total || a.Total > 1000000000 {
		return false
	}
	if a.Clear {
		return a.Title == "" && len(a.Items) == 0 && a.Total == 0
	}
	for _, label := range append([]string{a.Title}, a.Items...) {
		if len(label) > 100 || strings.TrimSpace(label) == "" || strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}
func (c *ActivityClient) Snapshots(ctx context.Context) ([]InstalledActivitySnapshot, error) {
	if c == nil {
		return nil, errors.New("activity unavailable")
	}
	var out []InstalledActivitySnapshot
	err := c.client.get(ctx, "/activity/snapshots", telemetryQueryValues(TelemetryQuery{ProjectID: c.project}), &out)
	return out, err
}
