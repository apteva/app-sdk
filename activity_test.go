package sdk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const mappingManifest = `schema: apteva-app/v1
name: sample
version: 1.0.0
provides:
  activity_view: pipeline
  publishes:
    - name: step.changed
      activity:
        contract: workflow
        version: 1
        when: {visibility: project}
        action_field: to_state
        actions: {running: step_started, completed: step_completed}
        fields: {workflow_id: process_id, run_id: run_id, step_id: step_id, agent_id: executor.agent_id}
        snapshot: {revision: revision, title: public_title, completed: percent, total: 100}
`

func TestActivityMapping(t *testing.T) {
	m, err := ParseManifest([]byte(mappingManifest))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var stored Manifest
	if err = json.Unmarshal(b, &stored); err != nil {
		t.Fatal(err)
	}
	raw := `{"visibility":"project","process_id":9007199254740993,"run_id":"r","step_id":"s","executor":{"agent_id":4},"revision":5,"public_title":"Review","percent":75,"to_state":"completed","message":"secret","source":"server","install_id":22}`
	for _, p := range []Provides{m.Provides, stored.Provides} {
		project := func(data string) (*ProjectedActivity, error) {
			return p.ProjectActivity("sample", "step.changed", json.RawMessage(data))
		}
		ev, err := project(raw)
		if err != nil || ev == nil || ev.Type != "workflow.step_completed" || ev.AgentID != 4 || ev.Metadata.Workflow.WorkflowID != "9007199254740993" || ev.Metadata.Snapshot.Total != 100 || ev.Metadata.Snapshot.Completed != 75 {
			t.Fatal(ev, err)
		}
		b, _ := json.Marshal(ev.Metadata)
		if strings.Contains(string(b), "secret") || ev.Metadata.Source != "" || ev.Metadata.InstallID != 0 {
			t.Fatal(string(b))
		}
		for _, other := range []string{strings.Replace(raw, "project", "private", 1), strings.Replace(raw, "completed", "waiting", 1)} {
			if got, err := project(other); got != nil || err != nil {
				t.Fatal(got, err)
			}
		}
		for _, bad := range []string{strings.Replace(raw, "75", "101", 1), strings.Replace(raw, "Review", "", 1), strings.Replace(raw, "9007199254740993", "false", 1), strings.Replace(raw, "agent_id\":4", "agent_id\":3.5", 1), strings.Replace(raw, "step_id", "other", 1)} {
			if got, err := project(bad); got != nil || err == nil {
				t.Fatalf("invalid projection %v %v", got, err)
			}
		}
	}
}
func TestActivityMappingValidation(t *testing.T) {
	for _, pair := range [][2]string{{"version: 1\n", "version: 2\n"}, {"workflow\n", "agent\n"}, {"step_completed", "step_cancelled"}, {"step_id: step_id", "unknown: step_id"}, {"executor.agent_id", "executor[*]"}, {"action_field: to_state", "action: started"}, {"name: step.changed", "name: step.*"}, {"total: 100", "total: -1"}, {"title: public_title", "title: payload[0]"}, {"activity_view: pipeline", "activity_view: invalid"}, {"activity_view: pipeline", "activity: []"}, {"activity_view: pipeline", ""}} {
		src := strings.Replace(mappingManifest, pair[0], pair[1], 1)
		if _, err := ParseManifest([]byte(src)); err == nil {
			t.Fatalf("accepted %v", pair)
		}
	}
}

func TestActivityFamilies(t *testing.T) {
	for _, tc := range []struct {
		contract, action string
		fields           map[string]string
		agent, peer      int64
	}{
		{"collaboration", "replied", map[string]string{"sender_agent_id": "a", "recipient_agent_id": "b", "correlation_id": "id"}, 9, 4},
		{"conversation", "escalated", map[string]string{"agent_id": "b", "previous_agent_id": "a", "conversation_id": "id"}, 4, 9},
		{"mission", "progress", map[string]string{"mission_id": "id"}, 0, 0},
		{"task", "assigned", map[string]string{"agent_id": "a", "task_id": "id"}, 9, 0},
		{"external", "completed", map[string]string{"service": "service", "request_id": "id", "status_code": "status"}, 0, 0},
		{"custom.sample.issue", "closed", map[string]string{"object_id": "id"}, 0, 0},
	} {
		m := &ActivityMapping{Contract: tc.contract, Version: 1, Action: tc.action, Fields: tc.fields}
		p := Provides{Publishes: []EventDecl{{Name: "one", Activity: m}, {Name: "two", Activity: m}}}
		if len(p.ActivityContracts()) != 1 {
			t.Fatal("discovery duplicates")
		}
		ev, err := p.ProjectActivity("sample", "one", json.RawMessage(`{"a":9,"b":4,"id":42,"status":201,"service":"mail"}`))
		if err != nil || ev == nil || ev.Type != tc.contract+"."+tc.action || ev.AgentID != tc.agent || ev.PeerID != tc.peer {
			t.Fatal(ev, err)
		}
		if got, err := p.ProjectActivity("sample", "one", json.RawMessage(`{}`)); err == nil || got != nil {
			t.Fatal("missing identifiers")
		}
	}
}
func TestActivitySnapshotMapping(t *testing.T) {
	spec := &ActivitySnapshotMapping{Revision: "revision", Title: "title", Items: "labels", Clear: "clear"}
	p := Provides{ActivityView: "tasks", Publishes: []EventDecl{{Name: "changed", Activity: &ActivityMapping{Contract: "snapshot", Version: 1, Snapshot: spec}}}}
	for _, raw := range []string{`{"revision":7,"clear":true}`, `{"revision":8,"title":"Projects","labels":["Review"]}`} {
		ev, err := p.ProjectActivity("sample", "changed", json.RawMessage(raw))
		if err != nil || ev == nil || ev.Type != "snapshot.updated" || ev.Metadata.Snapshot.Clear != (ev.Metadata.Snapshot.Revision == 7) {
			t.Fatal(ev, err)
		}
	}
	for _, raw := range []string{`{"revision":0,"clear":true}`, `{"revision":9007199254740992,"clear":true}`, `{"revision":1,"title":"Private\nlabel"}`, `{"revision":2,"title":"Review","labels":[{"secret":1}]}`, `{"revision":3,"title":"Review","labels":["1","2","3","4","5","6","7"]}`} {
		if ev, err := p.ProjectActivity("sample", "changed", json.RawMessage(raw)); err == nil || ev != nil {
			t.Fatal(raw)
		}
	}
}

func TestActivityReaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-token" || q.Get("project_id") != "p" {
			t.Error("expected an authenticated project read")
		}
		switch r.URL.Path {
		case "/api/apps/callback/telemetry/activity", "/api/telemetry/activity":
			_, _ = w.Write([]byte(`[{"install_id":7,"activity_view":"tasks","contract":"task","version":1}]`))
		case "/api/apps/callback/telemetry/activity/snapshots", "/api/telemetry/activity/snapshots":
			_, _ = w.Write([]byte(`[{"project_id":"p","install_id":7,"snapshot":{"revision":3,"title":"Review"}}]`))
		case "/api/apps/callback/telemetry/history":
			if q.Get("activity") != "true" || q.Get("events") != "task.started" {
				t.Error("missing activity filter")
			}
			_, _ = w.Write([]byte(`{"events":[{"data":{"source":"app","install_id":7,"contract":"task","version":1,"task":{"action":"started","task_id":"t"}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx := t.Context()
	app := NewAppCtxForTest(nil, nil, nil, newHTTPPlatformClient(server.URL, "test-token"), nil).WithProject("p")
	remote, err := NewActivityReader(server.URL, "test-token", "p")
	if err != nil {
		t.Fatal(err)
	}
	for _, reader := range []*ActivityClient{app.ActivityAPI(), remote} {
		providers, err := reader.Providers(ctx)
		if err != nil || len(providers) != 1 || providers[0].Contract != "task" || providers[0].InstallID != 7 {
			t.Fatal(providers, err)
		}
		state, err := reader.Snapshots(ctx)
		if err != nil || len(state) != 1 || state[0].Snapshot.Revision != 3 {
			t.Fatal(state, err)
		}
	}
	if app.WithProject("other").ActivityAPI() != nil {
		t.Fatal("conflicting project scopes")
	}
	page, err := app.TelemetryAPI().QueryTelemetry(ctx, TelemetryQuery{Activity: true, Events: []string{"task.started"}})
	if err != nil || len(page.Events) != 1 {
		t.Fatal(page, err)
	}
	meta, err := page.Events[0].ActivityMetadata()
	if err != nil || meta.Task == nil || meta.Task.TaskID != "t" || meta.InstallID != 7 {
		t.Fatal(meta, err)
	}
	if telemetryQueryValues(TelemetryQuery{}).Has("activity") {
		t.Fatal("changed default query")
	}
}

func TestActivityWithEventHistory(t *testing.T) {
	s := strings.Replace(mappingManifest, "name: step.changed", "name: step.changed\n      history: true", 1)
	m, err := ParseManifest([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Provides.Publishes[0].History || len(m.Provides.ActivityContracts()) != 1 {
		t.Fatal("missing history or activity declaration")
	}
}

func TestActivityTracePropagation(t *testing.T) {
	ctx := WithCaller(t.Context(), &Caller{ToolCallID: "call-1"})
	if ActivityTrace(ctx) != "call-1" {
		t.Fatal("missing tool call fallback")
	}
	ctx = WithCaller(ctx, &Caller{ActivityTraceID: "parent-2", ToolCallID: "call-1"})
	for _, tc := range []struct{ explicit, want string }{{"", "parent-2"}, {"job-3", "job-3"}, {"bad\ntrace", ""}} {
		r := httptest.NewRequest("GET", "/", nil).WithContext(WithActivityTrace(ctx, tc.explicit))
		setAppCallDeadline(r)
		if got := r.Header.Get(HeaderActivityTrace); got != tc.want {
			t.Errorf("trace %q, want %q", got, tc.want)
		}
	}
}
