package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Event history.
//
// A subscription delivers events from the moment it exists; the platform keeps
// no log of earlier ones. An app whose own tables can rebuild past events for
// a topic may offer them as history. A subscriber then pages through that
// history once, to fill in what happened before it subscribed.
//
// The producing app:
//   - marks the topic `history: true` in provides.publishes;
//   - implements EventHistory;
//   - publishes that topic with a stable event id (PublishAppEvent), and
//     returns the same id for the same event from history.
//
// The consuming app holds PermEventsHistory and calls EventHistoryAPI().
// The platform checks access exactly as for a subscription, stores nothing,
// and asks the producer.

// InternalEventHistoryPath is the SDK-owned route the platform calls on a
// producing app. It is mounted only when the app implements EventHistory and
// is behind the installation token like every other route.
const InternalEventHistoryPath = "/_apteva/internal/event-history"

// EventHistoryMaxLimit bounds one page. A history read scans the producer's
// own tables, so pages stay small and the reader keeps asking.
const EventHistoryMaxLimit = 500

// HeaderErrorCode carries a stable code on a platform refusal.
const HeaderErrorCode = "X-Apteva-Error-Code"

// ErrorCodeEventHistoryUnsupported is the HeaderErrorCode value when the
// producer does not offer history for the topic.
const ErrorCodeEventHistoryUnsupported = "event_history_unsupported"

// ErrEventHistoryUnsupported means the producing app does not offer history
// for the topic: it is not marked `history: true`, or the app was built with
// an SDK that predates event history. Carry on with live events only.
var ErrEventHistoryUnsupported = errors.New("event history is not available for this topic")

// EventHistoryRequest asks a producer for one page of past events of one
// topic in one project, oldest first.
type EventHistoryRequest struct {
	Topic     string `json:"topic"`
	ProjectID string `json:"project_id"`
	// Since and Until bound the events by RecordedAt: Since inclusive, Until
	// exclusive. A zero value leaves that side open. Pass the time the live
	// subscription began as Until so history stops where live delivery starts.
	Since time.Time `json:"since,omitempty"`
	Until time.Time `json:"until,omitempty"`
	// Cursor is the NextCursor of the previous page, empty for the first.
	Cursor string `json:"cursor,omitempty"`
	// Limit is the most events wanted, at most EventHistoryMaxLimit.
	Limit int `json:"limit,omitempty"`
}

// HistoricalEvent is one rebuilt event.
type HistoricalEvent struct {
	// EventID is the id the event was, or would be, published with. A
	// consumer that has already processed this id from live delivery must
	// treat the historical copy as a duplicate. Match on this, never on time.
	EventID string `json:"event_id"`
	Topic   string `json:"topic"`
	// RecordedAt is when the producer's own record says the event happened.
	// A live delivery's occurred_at is when the platform received it, so the
	// two can differ for the same event.
	RecordedAt time.Time       `json:"recorded_at"`
	Data       json.RawMessage `json:"data"`
}

// EventHistoryPage is one page of history. An empty NextCursor means there is
// nothing more.
type EventHistoryPage struct {
	Events     []HistoricalEvent `json:"events"`
	NextCursor string            `json:"next_cursor,omitempty"`
}

// EventHistory is an optional App interface. Implement it to rebuild past
// events from the app's own tables for the topics it marks `history: true`.
//
// The request's ProjectID is set by the platform after it has authorized the
// reader; return only that project's events. Return ErrEventHistoryUnsupported
// for a topic the app cannot rebuild.
type EventHistory interface {
	EventHistory(ctx *AppCtx, req EventHistoryRequest) (EventHistoryPage, error)
}

// SupportsHistory reports whether the manifest offers history for a topic.
// Only exact topic names qualify; a dynamic topic pattern never does.
func (m *Manifest) SupportsHistory(topic string) bool {
	if m == nil {
		return false
	}
	for _, event := range m.Provides.Publishes {
		if event.History && !event.Dynamic && event.Name == topic {
			return true
		}
	}
	return false
}

func manifestOffersHistory(m *Manifest) bool {
	if m == nil {
		return false
	}
	for _, event := range m.Provides.Publishes {
		if event.History && !event.Dynamic {
			return true
		}
	}
	return false
}

func validateEventHistoryDecls(events []EventDecl) error {
	for _, event := range events {
		if event.History && (event.Dynamic || strings.HasSuffix(event.Name, "*")) {
			return fmt.Errorf("publishes %q: history is only available for an exact topic name", event.Name)
		}
	}
	return nil
}

func eventHistoryHandler(app EventHistory, ctx *AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req EventHistoryRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if req.Topic == "" || req.ProjectID == "" {
			http.Error(w, "topic and project_id required", http.StatusBadRequest)
			return
		}
		if req.Limit <= 0 || req.Limit > EventHistoryMaxLimit {
			req.Limit = EventHistoryMaxLimit
		}
		page, err := app.EventHistory(ctx, req)
		if errors.Is(err, ErrEventHistoryUnsupported) {
			w.Header().Set(HeaderErrorCode, ErrorCodeEventHistoryUnsupported)
			http.Error(w, err.Error(), http.StatusNotImplemented)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if page.Events == nil {
			page.Events = []HistoricalEvent{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(page)
	})
}

// EventHistoryQuery is a consumer's request for a producer's past events.
type EventHistoryQuery struct {
	// SourceInstallID is the producing installation, as for a subscription.
	SourceInstallID int64
	EventHistoryRequest
}

// EventHistoryClient is optional so existing PlatformClient implementations
// remain source compatible.
type EventHistoryClient interface {
	AppEventHistory(ctx context.Context, query EventHistoryQuery) (EventHistoryPage, error)
}

// EventHistoryAPI returns the client for reading other apps' event history,
// or nil when the platform client does not provide it.
func (c *AppCtx) EventHistoryAPI() EventHistoryClient {
	if c == nil || c.platform == nil {
		return nil
	}
	if scoped, ok := c.platform.(*projectScopedClient); ok {
		api, _ := scoped.inner.(EventHistoryClient)
		return api
	}
	api, _ := c.platform.(EventHistoryClient)
	return api
}

// AppEventHistory reads one page. It needs PermEventsHistory, and the source
// must be one this installation could subscribe to.
func (c *httpPlatformClient) AppEventHistory(ctx context.Context, query EventHistoryQuery) (EventHistoryPage, error) {
	var page EventHistoryPage
	if query.SourceInstallID <= 0 || query.Topic == "" || query.ProjectID == "" {
		return page, errors.New("event history requires source install, topic and project")
	}
	values := url.Values{
		"project_id":        {query.ProjectID},
		"source_install_id": {strconv.FormatInt(query.SourceInstallID, 10)},
		"topic":             {query.Topic},
	}
	if !query.Since.IsZero() {
		values.Set("since", query.Since.UTC().Format(time.RFC3339Nano))
	}
	if !query.Until.IsZero() {
		values.Set("until", query.Until.UTC().Format(time.RFC3339Nano))
	}
	if query.Cursor != "" {
		values.Set("cursor", query.Cursor)
	}
	if query.Limit > 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/apps/callback/event-subscriptions/history?"+values.Encode(), nil)
	if err != nil {
		return page, err
	}
	c.addAuth(req)
	resp, err := c.slowClient.Do(req)
	if err != nil {
		return page, err
	}
	defer resp.Body.Close()
	if resp.Header.Get(HeaderErrorCode) == ErrorCodeEventHistoryUnsupported {
		return page, ErrEventHistoryUnsupported
	}
	if resp.StatusCode/100 != 2 {
		return page, c.platformErr(resp)
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return page, fmt.Errorf("decode event history: %w", err)
	}
	return page, nil
}
