package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type historyApp struct {
	got  EventHistoryRequest
	page EventHistoryPage
	err  error
}

func (a *historyApp) EventHistory(_ *AppCtx, req EventHistoryRequest) (EventHistoryPage, error) {
	a.got = req
	return a.page, a.err
}

func postHistory(t *testing.T, app EventHistory, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	eventHistoryHandler(app, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, InternalEventHistoryPath, strings.NewReader(body)))
	return rec
}

func TestEventHistoryHandlerServesOnePage(t *testing.T) {
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	app := &historyApp{page: EventHistoryPage{
		Events:     []HistoricalEvent{{EventID: "invoice-41-paid", Topic: "invoice.paid", RecordedAt: at, Data: json.RawMessage(`{"id":41}`)}},
		NextCursor: "after-41",
	}}
	rec := postHistory(t, app, `{"topic":"invoice.paid","project_id":"p1","cursor":"c0","limit":50,"since":"2026-10-01T00:00:00Z"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if app.got.Topic != "invoice.paid" || app.got.ProjectID != "p1" || app.got.Cursor != "c0" || app.got.Limit != 50 || app.got.Since.IsZero() {
		t.Fatalf("request passed to the app = %+v", app.got)
	}
	var page EventHistoryPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 || page.Events[0].EventID != "invoice-41-paid" || !page.Events[0].RecordedAt.Equal(at) || page.NextCursor != "after-41" {
		t.Fatalf("page = %+v", page)
	}
}

func TestEventHistoryHandlerBoundsAndRefusals(t *testing.T) {
	app := &historyApp{}
	// No limit, or one above the cap, becomes the cap.
	for _, body := range []string{`{"topic":"a.b","project_id":"p1"}`, `{"topic":"a.b","project_id":"p1","limit":100000}`} {
		if rec := postHistory(t, app, body); rec.Code != http.StatusOK || app.got.Limit != EventHistoryMaxLimit {
			t.Fatalf("body %s: status=%d limit=%d", body, rec.Code, app.got.Limit)
		}
	}
	// An empty page is an empty list, never null.
	if rec := postHistory(t, app, `{"topic":"a.b","project_id":"p1"}`); !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Fatalf("empty page body = %s", rec.Body.String())
	}
	for _, body := range []string{`{"project_id":"p1"}`, `{"topic":"a.b"}`, `not json`} {
		if rec := postHistory(t, app, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status=%d, want 400", body, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	eventHistoryHandler(app, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, InternalEventHistoryPath, nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status=%d", rec.Code)
	}
	// A topic the app cannot rebuild answers with the stable code.
	app.err = ErrEventHistoryUnsupported
	rec = postHistory(t, app, `{"topic":"a.b","project_id":"p1"}`)
	if rec.Code != http.StatusNotImplemented || rec.Header().Get(HeaderErrorCode) != ErrorCodeEventHistoryUnsupported {
		t.Fatalf("unsupported: status=%d code=%q", rec.Code, rec.Header().Get(HeaderErrorCode))
	}
}

func TestAppEventHistoryClient(t *testing.T) {
	var gotQuery, gotAuth string
	unsupported := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/apps/callback/event-subscriptions/history" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotQuery, gotAuth = r.URL.RawQuery, r.Header.Get("Authorization")
		if unsupported {
			w.Header().Set(HeaderErrorCode, ErrorCodeEventHistoryUnsupported)
			http.Error(w, "no history", http.StatusNotImplemented)
			return
		}
		_, _ = w.Write([]byte(`{"events":[{"event_id":"e1","topic":"invoice.paid","recorded_at":"2026-11-01T09:00:00Z","data":{"id":1}}],"next_cursor":"n1"}`))
	}))
	defer server.Close()
	client := &httpPlatformClient{baseURL: server.URL, token: "app-token", client: server.Client(), slowClient: server.Client()}
	until := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	query := EventHistoryQuery{SourceInstallID: 41, EventHistoryRequest: EventHistoryRequest{Topic: "invoice.paid", ProjectID: "p1", Until: until, Cursor: "c0", Limit: 100}}

	page, err := client.AppEventHistory(context.Background(), query)
	if err != nil || len(page.Events) != 1 || page.Events[0].EventID != "e1" || page.NextCursor != "n1" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	for _, want := range []string{"project_id=p1", "source_install_id=41", "topic=invoice.paid", "cursor=c0", "limit=100", "until=2026-11-30T00%3A00%3A00Z"} {
		if !strings.Contains(gotQuery, want) {
			t.Fatalf("query %q lacks %s", gotQuery, want)
		}
	}
	if strings.Contains(gotQuery, "since=") || gotAuth != "Bearer app-token" {
		t.Fatalf("query=%q auth=%q", gotQuery, gotAuth)
	}

	unsupported = true
	if _, err := client.AppEventHistory(context.Background(), query); !errors.Is(err, ErrEventHistoryUnsupported) {
		t.Fatalf("unsupported err = %v", err)
	}
	if _, err := client.AppEventHistory(context.Background(), EventHistoryQuery{}); err == nil {
		t.Fatal("empty query accepted")
	}
}

func TestManifestEventHistoryDeclarations(t *testing.T) {
	manifest := func(events string) []byte {
		return []byte("schema: apteva-app/v1\nname: billing\ndisplay_name: Billing\nversion: 1.0.0\nprovides:\n  publishes:\n" + events + "\nruntime:\n  kind: source\n  source:\n    repo: github.com/apteva/apps\n  port: 8080\n")
	}
	m, err := ParseManifest(manifest("    - { name: invoice.paid, history: true }\n    - { name: invoice.updated }"))
	if err != nil {
		t.Fatal(err)
	}
	if !m.SupportsHistory("invoice.paid") || m.SupportsHistory("invoice.updated") || m.SupportsHistory("invoice.*") || (*Manifest)(nil).SupportsHistory("invoice.paid") {
		t.Fatal("SupportsHistory does not follow the declarations")
	}
	if _, err := ParseManifest(manifest("    - { name: \"stream.*\", dynamic: true, history: true }")); err == nil || !strings.Contains(err.Error(), "exact topic name") {
		t.Fatalf("history on a dynamic topic: err = %v", err)
	}
	found := false
	for _, permission := range AllPermissions() {
		found = found || permission == PermEventsHistory
	}
	if !found || PermissionDescription(PermEventsHistory) == "" {
		t.Fatal("PermEventsHistory is not listed or described")
	}
}
