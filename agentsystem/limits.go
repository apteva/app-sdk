package agentsystem

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Budget limits what agents use in one period. Set cost_usd, tokens or both.
// Subscriptions report no cost, so limit their tokens.
type Budget struct {
	CostUSD float64 `json:"cost_usd,omitempty" yaml:"cost_usd,omitempty"`
	Tokens  int     `json:"tokens,omitempty" yaml:"tokens,omitempty"`
	Period  string  `json:"period" yaml:"period" enum:"day,month"`
}
type Usage struct {
	Unpriced bool    `json:"unpriced,omitempty" yaml:"unpriced,omitempty"`
	CostUSD  float64 `json:"cost_usd,omitempty" yaml:"cost_usd,omitempty"`
	Tokens   int     `json:"tokens,omitempty" yaml:"tokens,omitempty"`
}

func (b *Budget) validate() error {
	if b != nil && (b.CostUSD < 0 || b.Tokens < 0) {
		return errors.New("budget values cannot be negative")
	}
	if b != nil && b.CostUSD <= 0 && b.Tokens <= 0 {
		return errors.New("a budget needs cost_usd or tokens")
	}
	return nil
}

// Percent is the largest used share. Extra counts approved extensions, each as
// large as the budget itself.
func (b *Budget) Percent(u Usage, extra int) int {
	if b == nil {
		return 0
	}
	share := 0.0
	if b.CostUSD > 0 {
		if u.Unpriced {
			return 100
		}
		share = u.CostUSD / b.CostUSD
	}
	if b.Tokens > 0 {
		share = max(share, float64(u.Tokens)/float64(b.Tokens))
	}
	return int(100*share/float64(1+extra) + 1e-9)
}

// Start is when the current period began, in UTC.
func (b *Budget) Start(now time.Time) time.Time {
	now = now.UTC()
	day := now.Day()
	if b.Period == "month" {
		day = 1
	}
	return time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, time.UTC)
}

// End is when the current period ends, in UTC.
func (b *Budget) End(now time.Time) time.Time {
	if b.Period == "month" {
		return b.Start(now).AddDate(0, 1, 0)
	}
	return b.Start(now).AddDate(0, 0, 1)
}

// String is the limit as a person reads it.
func (b *Budget) String() string {
	var parts []string
	if b.CostUSD > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", b.CostUSD))
	}
	if b.Tokens > 0 {
		parts = append(parts, fmt.Sprintf("%d tokens", b.Tokens))
	}
	return strings.Join(parts, " or ") + " per " + b.Period
}

// Trigger only says when an agent, or a group, gets a message. It never changes
// how often the agent looks around by itself. An event trigger has a capability and
// events, a time trigger has a schedule and a message.
type Trigger struct {
	// Due is an optional completion deadline for a titled one-time trigger.
	Due   string `json:"due,omitempty" yaml:"due,omitempty"`
	Agent string `json:"agent" yaml:"agent"`
	// Schedule sends Message at fixed times. It needs no app.
	Schedule *Schedule `json:"schedule,omitempty" yaml:"schedule,omitempty"`
	// Message is what the agent gets. The content of an event follows it.
	Message string `json:"message,omitempty" yaml:"message,omitempty"`
	// Title makes each message a work item. A time of a schedule is skipped
	// while the work item of the time before is still open.
	Title string `json:"title,omitempty" yaml:"title,omitempty"`
	// Conversation names the field of the event that says what it belongs to,
	// such as customer. The agent keeps a history of its own for each value.
	Conversation     string `json:"conversation,omitempty" yaml:"conversation,omitempty"`
	ConversationName string `json:"conversation_name,omitempty" yaml:"conversation_name,omitempty"`
	// Urgent messages go ahead of all that wait.
	Urgent bool `json:"urgent,omitempty" yaml:"urgent,omitempty"`
	// Expires is how long the message is of use, such as 2h.
	Expires string `json:"expires,omitempty" yaml:"expires,omitempty"`
	// Capability is the app or connection that reports the event.
	Capability  string   `json:"capability,omitempty" yaml:"capability,omitempty"`
	Events      []string `json:"events,omitempty" yaml:"events,omitempty"`
	Description string   `json:"description,omitempty" yaml:"description,omitempty"`
	// Match limits the trigger to events with these values.
	Match  map[string]any `json:"match,omitempty" yaml:"match,omitempty"`
	Paused bool           `json:"paused,omitempty" yaml:"paused,omitempty"`
}

// ConversationID separates identically numbered customers in different namespaces.
func (t Trigger) ConversationID(payload map[string]any) (string, error) {
	id, err := Conversation(t.Conversation, payload)
	if err != nil || t.ConversationName == "" {
		return id, err
	}
	name := t.ConversationName + strings.TrimPrefix(id, t.Conversation)
	if !ValidConversation(name) {
		return "", errors.New("invalid conversation name")
	}
	return name, nil
}

func (s System) validateTrigger(t Trigger) error {
	if t.Due != "" {
		if t.Schedule == nil || t.Schedule.Once == "" || strings.TrimSpace(t.Title) == "" {
			return errors.New("a deadline requires a one-time task with a title")
		}
		due, err := Date(t.Due)
		if err != nil {
			return err
		}
		start, err := Date(t.Schedule.Once)
		if err != nil || due <= start {
			return errors.New("deadline must follow the scheduled start")
		}
	}
	if t.Schedule != nil && t.Schedule.Once != "" {
		if _, group := s.Groups[t.Agent]; group && strings.TrimSpace(t.Title) == "" {
			return errors.New("one-time work for a group needs a title")
		}
		if t.Title != "" && strings.TrimSpace(t.Title) == "" {
			return errors.New("provide a task title")
		}
	}
	if t.Expires != "" {
		if _, err := Duration(t.Expires); err != nil {
			return err
		}
	}
	if len(t.Message) > 8192 || len(t.Title) > 200 {
		return errors.New("a message can have up to 8192 characters and a title up to 200")
	}
	if t.ConversationName != "" && (t.Conversation == "" || !ValidConversation(t.ConversationName+"=x")) {
		return errors.New("conversation_name needs a conversation field and a valid namespace")
	}
	if t.Schedule != nil {
		if t.Capability != "" || len(t.Events)+len(t.Match) > 0 {
			return errors.New("use a schedule or events, not both")
		}
		if strings.TrimSpace(t.Message) == "" {
			return errors.New("a schedule needs a message")
		}
		if t.Conversation != "" {
			return errors.New("only an event says which conversation it belongs to")
		}
		return t.Schedule.Validate()
	}
	if t.Conversation != "" && !key.MatchString(t.Conversation) {
		return errors.New("conversation names one field of the event")
	}
	if len(t.Events) == 0 || len(t.Events) > 64 {
		return errors.New("list 1 to 64 events")
	}
	if _, ok := s.Capabilities[t.Capability]; !ok {
		return fmt.Errorf("unknown capability %q", t.Capability)
	}
	return nil
}

// Date normalizes an optional RFC 3339 time to UTC, so that dates compare as text.
func Date(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "", errors.New("use an RFC 3339 time with a zone, such as 2026-05-01T09:00:00Z")
	}
	return t.UTC().Format(time.RFC3339), nil
}
func validDate(value string) error { _, err := Date(value); return err }
