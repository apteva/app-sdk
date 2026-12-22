package sdk

import (
	"encoding/json"
	"github.com/apteva/app-sdk/agentsystem"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppSystemAPI(t *testing.T) {
	t.Setenv("APTEVA_INSTALL_ID", "42")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/apps/callback/system" || r.Header.Get("Authorization") != "Bearer app-token" || r.Header.Get("X-Apteva-App-Install-ID") != "42" {
			t.Errorf("invalid request %s", r.URL)
		}
		var b map[string]any
		if e := json.NewDecoder(r.Body).Decode(&b); e != nil || b["project_id"] != "project-a" {
			t.Error(e, b)
		}
		if req, ok := b["evaluation"].(map[string]any); ok {
			if req["base"] != float64(0) || (len(req) != 1 && req["key"] != "quality") {
				t.Error(req)
			}
			w.Write([]byte(`{"id":"job","status":"running"}`))
			return
		}
		if req, ok := b["capture"].(map[string]any); ok {
			if req["execution_id"] != "run" || req["agent_id"] != float64(2) {
				t.Error(req)
			}
			w.Write([]byte(`{"base":3,"scenario":{"input":{"message":"list"}}}`))
			return
		}
		if b["revision_for"] == "manager" {
			w.Write([]byte(`{"revision":1}`))
			return
		}
		if proposal, ok := b["proposal"].(map[string]any); ok {
			if proposal["agent"] != "manager" || len(b) != 2 {
				t.Error(b)
			}
			w.Write([]byte(`{"id":"draft","base":1,"version":1,"status":"draft"}`))
			return
		}
		if b["id"] == "one" && len(b) == 2 {
			w.Write([]byte(`{"interactions":[{"id":"one","status":"completed"},{"action":"reply","message":"done"}]}`))
			return
		}
		if b["key"] != "test" || b["interface"] != "inbox" || b["message"] != "list" || len(b) != 4 {
			t.Error(b)
		}
		w.Write([]byte(`{"id":"one","status":"pending"}`))
	}))
	defer server.Close()
	ctx := &AppCtx{platform: newHTTPPlatformClient(server.URL, "app-token")}
	if ctx.SystemAPI() != nil {
		t.Fatal("unscoped client")
	}
	api := ctx.WithProject("project-a").SystemAPI()
	if _, e := api.Evaluate(t.Context(), 0, "quality"); e != nil {
		t.Fatal(e)
	}
	if _, e := api.Evaluate(t.Context(), 0, "quality", "other"); e == nil {
		t.Fatal("multiple keys accepted")
	}
	if _, e := api.Evaluate(t.Context(), -1); e == nil {
		t.Fatal("negative revision")
	}
	if job, e := api.Evaluate(t.Context(), 0); e != nil || job.ID != "job" {
		t.Fatal(e, job)
	}
	if _, e := api.CaptureScenario(t.Context(), agentsystem.CaptureRequest{TraceID: "other"}); e == nil {
		t.Fatal("trace accepted")
	}
	if v, e := api.CaptureScenario(t.Context(), agentsystem.CaptureRequest{AgentID: 2, ExecutionID: "run", Message: "list"}); e != nil || v.Base != 3 {
		t.Fatal(v, e)
	}
	if _, e := api.Receive(t.Context(), "", "k", "list"); e == nil {
		t.Fatal("missing interface")
	}
	if _, e := api.Propose(t.Context(), agentsystem.ProposalInput{Base: 1, Document: "doc", Reason: "try"}); e == nil {
		t.Fatal("full document")
	}
	if base, e := api.ProposalBase(t.Context(), "manager"); e != nil || base != 1 {
		t.Fatal(e, base)
	}
	q, e := api.Propose(t.Context(), agentsystem.ProposalInput{Base: 1, Agent: "manager", Reason: "reason", Instructions: "Change"})
	if e != nil || q.Status != "draft" || q.ID != "draft" {
		t.Fatal(e, q)
	}
	in, e := api.Receive(t.Context(), "inbox", "test", "list")
	if e != nil || in.ID != "one" {
		t.Fatal(e, in)
	}
	h, e := api.Result(t.Context(), in.ID)
	if e != nil || len(h.Interactions) != 2 || h.Interactions[1].Message != "done" {
		t.Fatal(e, h)
	}
}
