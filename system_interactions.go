package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/apteva/app-sdk/agentsystem"
)

// SystemClient is scoped to an app installation, not an operator credential.
type SystemClient struct {
	client   *httpPlatformClient
	project  string
	delivery SystemDelivery
}

func (c *AppCtx) SystemAPI() *SystemClient {
	if c == nil {
		return nil
	}
	project, inner := c.CurrentProject(), c.platform
	for {
		scoped, ok := inner.(*projectScopedClient)
		if !ok {
			break
		}
		if project != "" && scoped.projectID != "" && scoped.projectID != project {
			return nil
		}
		if scoped.projectID != "" {
			project = scoped.projectID
		}
		inner = scoped.inner
	}
	h, ok := inner.(*httpPlatformClient)
	if !ok || h == nil || project == "" {
		return nil
	}
	return &SystemClient{client: h, project: project}
}

// SystemDelivery applies only to new exchanges. ThreadID must already belong
// to this installation in the current project. Empty selects the main thread.
type SystemDelivery struct {
	ThreadID string `json:"thread_id,omitempty"`
	Notify   bool   `json:"notify,omitempty"`
	// Parent links a delegation to a message received by this caller thread.
	Parent string `json:"parent_id,omitempty"`
	// Title makes a received input a work item. A delegation always is one.
	Title string `json:"title,omitempty"`
	// Due is an optional RFC 3339 deadline of the work item.
	Due string `json:"due,omitempty"`
}

// WithDelivery returns a scoped copy. It never mutates shared clients.
func (c SystemClient) WithDelivery(options SystemDelivery) *SystemClient {
	c.delivery = options
	return &c
}

type SystemTarget = agentsystem.SystemTarget

func (c *SystemClient) Receive(ctx context.Context, iface, key, message string) (agentsystem.Interaction, error) {
	return c.ReceiveTarget(ctx, SystemTarget{Interface: iface}, key, message)
}
func (c *SystemClient) ReceiveTarget(ctx context.Context, target SystemTarget, key, message string) (agentsystem.Interaction, error) {
	return c.dispatch(ctx, target, key, message, false)
}

// Delegate acts only for the authenticated agent during its current MCP call.
// The Server resolves the sender and return thread. No caller-supplied ID
// or saved Caller can authorize delegation.
func (c *SystemClient) Delegate(ctx context.Context, to, key, message string) (agentsystem.Interaction, error) {
	return c.dispatch(ctx, SystemTarget{Agent: to}, key, message, true)
}

func (c *SystemClient) dispatch(ctx context.Context, target SystemTarget, key, message string, delegate bool) (v agentsystem.Interaction, err error) {
	if err := target.Validate(); err != nil {
		return v, err
	}
	if strings.TrimSpace(key) == "" || strings.TrimSpace(message) == "" {
		return v, errors.New("target, key and message required")
	}
	body := struct {
		SystemDelivery
		Project string `json:"project_id"`
		Key     string `json:"key"`
		Message string `json:"message"`
		SystemTarget
		Delegate string `json:"delegate,omitempty"`
		Caller   string `json:"caller,omitempty"`
	}{SystemDelivery: c.delivery, Project: c.project, Key: key, Message: message}
	if delegate {
		body.Caller, _ = ctx.Value(systemCallerKey{}).(string)
		if body.Caller == "" {
			return v, errors.New("delegation requires an active agent tool call")
		}
		body.Delegate = target.Agent
	} else {
		if c.delivery.Parent != "" {
			return v, errors.New("only delegation accepts a parent interaction")
		}
		body.SystemTarget = target
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", body, &v)
	return
}

func (c *SystemClient) Result(ctx context.Context, id string) (v agentsystem.History, err error) {
	if id == "" {
		return v, errors.New("interaction ID required")
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]string{"project_id": c.project, "id": id}, &v)
	return
}

// Work lists the work items that this installation created, newest first.
func (c *SystemClient) Work(ctx context.Context, open bool) (v agentsystem.WorkList, err error) {
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]any{"project_id": c.project, "work": map[string]bool{"open": open}}, &v)
	return
}

// UpdateWork changes a work item of this installation: cancel, due, progress or
// finish. ReceiveTarget with a title creates one.
func (c *SystemClient) UpdateWork(ctx context.Context, in agentsystem.WorkUpdate) (v agentsystem.WorkItem, err error) {
	if in.ID == "" || !slices.Contains([]string{"cancel", "due", "progress", "finish"}, in.Action) {
		return v, errors.New("cancel, due, progress or finish requires a work item ID")
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]any{"project_id": c.project, "work_update": in}, &v)
	return
}

// Ask puts a question to the project owner. It needs platform.owner.ask and no
// attached agent. The owner can pick one of up to 8 choices or write an answer.
// Read the answer with Result, or set Notify to get an event. Compare the Choice
// of the reply, not its text. The same key returns the first question.
func (c *SystemClient) Ask(ctx context.Context, key, message string, choices ...string) (v agentsystem.Interaction, err error) {
	return c.ask(ctx, key, message, choices, nil)
}

// MessageCard is a declarative question rendered by Apteva. Actions send
// answers back to the installation. They never authorize a tool call.
type MessageCard struct {
	Replaces string `json:"replaces,omitempty"`
	// Component optionally previews this installation's record using a
	// declared chat.message_attachment. The host still renders all actions.
	Component string       `json:"component,omitempty"`
	Type      string       `json:"type"` // proposal, confirmation or form
	Title     string       `json:"title"`
	Fields    []CardField  `json:"fields,omitempty"`
	Actions   []CardAction `json:"actions"`
}
type CardField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"` // text, textarea or email
	Value    string `json:"value,omitempty"`
	Required bool   `json:"required,omitempty"`
}
type CardAction struct {
	ID    string `json:"id"` // decline skips required fields
	Label string `json:"label"`
}

// AskCard uses the same permissions, stable key, Result and Notify as Ask.
// Read the reply's Choice (action ID) and Data["values"] for the submitted fields.
func (c *SystemClient) AskCard(ctx context.Context, key, message string, card MessageCard) (agentsystem.Interaction, error) {
	return c.ask(ctx, key, message, nil, &card)
}
func (c *SystemClient) ask(ctx context.Context, key, message string, choices []string, card *MessageCard) (v agentsystem.Interaction, err error) {
	if strings.TrimSpace(key) == "" || strings.TrimSpace(message) == "" {
		return v, errors.New("key and message required")
	}
	if c.delivery != (SystemDelivery{Notify: c.delivery.Notify}) {
		return v, errors.New("a question to the owner only accepts Notify")
	}
	q := map[string]any{"key": key, "message": message, "choices": choices, "notify": c.delivery.Notify}
	if card != nil {
		q["card"] = card
	}
	err = c.owner(ctx, map[string]any{"ask": q}, &v)
	return
}

// Withdraw closes a question of this installation that needs no answer any
// more, for example because the owner decided on the app's own page.
func (c *SystemClient) Withdraw(ctx context.Context, id, reason string) error {
	if id == "" || strings.TrimSpace(reason) == "" {
		return errors.New("question ID and reason required")
	}
	return c.owner(ctx, map[string]any{"withdraw": map[string]string{"id": id, "reason": reason}}, nil)
}

// OwnerInbox lists what waits for the project owner, from agents and apps. It
// needs platform.owner.inbox. Subscribe to agentsystem.InteractionTopic of
// apteva-server to learn about changes.
func (c *SystemClient) OwnerInbox(ctx context.Context) (v agentsystem.OwnerInbox, err error) {
	err = c.owner(ctx, map[string]any{"inbox": true}, &v)
	return
}

// AnswerOwnerRequest passes on what the owner decided in an inbox app. It needs
// platform.owner.inbox and a client from ctx.WithUserSession(request): only a
// signed-in project owner can answer, never the app itself or an agent.
func (c *SystemClient) AnswerOwnerRequest(ctx context.Context, in agentsystem.Answer) (v agentsystem.Interaction, err error) {
	if in.ID == "" {
		return v, errors.New("request ID required")
	}
	if c.client.userSession == "" {
		return v, errors.New("an answer requires the session of a signed-in owner")
	}
	err = c.owner(ctx, map[string]any{"answer": in}, &v)
	return
}

func (c *SystemClient) owner(ctx context.Context, body map[string]any, out any) error {
	body["project_id"] = c.project
	return c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system/owner", body, out)
}

// Propose submits a draft for an attached agent. App credentials never
// confer permission to run verifications, approve or deploy a proposal.
func (c *SystemClient) Propose(ctx context.Context, in agentsystem.ProposalInput) (v agentsystem.ProposalReceipt, err error) {
	if in.Base <= 0 || strings.TrimSpace(in.Reason) == "" || in.Document != "" || in.Restore != 0 || (in.Create != nil) == (in.Agent != "") {
		return v, errors.New("provide a base revision, reason and either an attached agent or a specialist")
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]any{"project_id": c.project, "proposal": in}, &v)
	return
}

// ProposalBase returns only the active revision for a bound agent. This
// does not grant the caller access to the project definition or its history.
func (c *SystemClient) ProposalBase(ctx context.Context, agent string) (int, error) {
	if strings.TrimSpace(agent) == "" {
		return 0, errors.New("agent key required")
	}
	var result struct {
		Revision int `json:"revision"`
	}
	err := c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]string{"project_id": c.project, "revision_for": agent}, &result)
	return result.Revision, err
}

// Evaluate triggers only the project's configured scripted checks for an
// explicitly allowlisted installation. Pass zero for the current revision and optionally select one evaluation key.
func (c *SystemClient) Evaluate(ctx context.Context, base int, keys ...string) (v agentsystem.EvaluationReceipt, err error) {
	if base < 0 {
		return v, errors.New("invalid base revision")
	}
	in := agentsystem.EvaluationRequest{Base: base}
	if len(keys) > 1 || len(keys) == 1 && strings.TrimSpace(keys[0]) == "" {
		return v, errors.New("choose one named evaluation")
	}
	if len(keys) == 1 {
		in.Key = keys[0]
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]any{"project_id": c.project, "evaluation": in}, &v)
	return
}

// CaptureScenario prepares an unsaved draft for an execution initiated by this
// installation. Supply the original message and optional recorded reply.
// The server never returns another participant's private message.
func (c *SystemClient) CaptureScenario(ctx context.Context, in agentsystem.CaptureRequest) (v agentsystem.CapturedScenario, err error) {
	if in.AgentID <= 0 || in.ExecutionID == "" || strings.TrimSpace(in.Message) == "" || in.TraceID != "" || in.ActivityID != "" || in.Snapshot != "" {
		return v, errors.New("provide an agent, an owned execution and a message")
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]any{"project_id": c.project, "capture": in}, &v)
	return
}

// HeaderSystemCaller is set exclusively by the Server's signed MCP proxy.
const HeaderSystemCaller = "X-Apteva-System-Caller"

type systemCallerKey struct{}

// SystemCapabilities describes protocol support, never a permission grant.
type SystemCapabilities struct {
	Version           int  `json:"version"`
	Threads           bool `json:"threads"`
	Delegation        bool `json:"delegation"`
	ReplyEvents       bool `json:"reply_events"`
	DirectAgents      bool `json:"direct_agents,omitempty"`
	ExchangeOwnership bool `json:"exchange_ownership"`
	// OwnerRequests covers questions to the owner, inbox apps and work progress.
	OwnerRequests bool `json:"owner_requests,omitempty"`
}

type ExchangeOwner string

const (
	LegacyExchange ExchangeOwner = "legacy"
	SystemExchange ExchangeOwner = "system"
)

// SelectExchangeOwner is a migration decision, never a retry fallback. Persist
// the returned owner with the app's message/task before sending. An unmarked
// in-flight exchange predates adoption. Never re-send it via a new transport.
func (p *PlatformInfo) SelectExchangeOwner(saved ExchangeOwner, inFlight bool) (ExchangeOwner, error) {
	if saved == LegacyExchange || saved == "" && inFlight {
		return LegacyExchange, nil
	}
	if saved != "" && saved != SystemExchange {
		return "", errors.New("unknown exchange owner")
	}
	if p != nil && p.System != nil && p.System.Version >= 1 && p.System.Threads && p.System.Delegation && p.System.ReplyEvents && p.System.ExchangeOwnership {
		return SystemExchange, nil
	}
	if saved == SystemExchange {
		return saved, errors.New("pinned system exchange requires a compatible Server")
	}
	return LegacyExchange, nil
}

// Exchange describes an existing delivery in either ledger.
type Exchange struct {
	Owner ExchangeOwner `json:"owner"`
	ID    string        `json:"id,omitempty"`
}

// ResolveExchange recovers ownership and the interaction ID after an ambiguous
// receipt. An empty owner means no tracked record. Keep the saved owner.
func (c *SystemClient) ResolveExchange(ctx context.Context, key string) (v Exchange, err error) {
	if strings.TrimSpace(key) == "" {
		return v, errors.New("exchange key required")
	}
	err = c.client.postWithContext(ctx, c.client.client, "/api/apps/callback/system", map[string]string{"project_id": c.project, "lookup": key}, &v)
	return
}

// DecodeSystemReply recognizes a targeted reply or review notice. Check
// Action before processing it. Use Parent with Result in event.ProjectID for
// the private message. Deduplicate by event.DeliveryID or interaction ID.
func DecodeSystemReply(event Event) (agentsystem.Interaction, bool) {
	var x agentsystem.Interaction
	if event.Event != AppBusDeliveryEvent || event.SourceApp != "apteva-server" || event.SourceInstallID != 0 || event.ProjectID == "" || event.DeliveryID == "" || event.Data["topic"] != agentsystem.InteractionTopic || event.Data["subscription_key"] != SystemReplySubscription {
		return x, false
	}
	raw, err := json.Marshal(event.Data["data"])
	if err != nil || json.Unmarshal(raw, &x) != nil || x.Parent == "" || x.ID == "" || x.ID != event.Data["event_id"] || x.InstallID <= 0 || x.TraceID == "" || x.SimulationID != "" || x.Message != "" || len(x.Steps) > 0 || (x.Status != "delivered" && x.Status != "settled") {
		return agentsystem.Interaction{}, false
	}
	if x.Action == agentsystem.ActionNotice && x.Outcome == "" && x.Status == "delivered" {
		return x, true
	}
	if x.Action != "reply" || (x.Outcome != "completed" && x.Outcome != "failed") {
		return agentsystem.Interaction{}, false
	}
	return x, true
}

// The slash keeps this key outside the app-defined subscription namespace.
const SystemReplySubscription = "/system.interaction"
