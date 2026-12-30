package sdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apteva/app-sdk/agentsystem"
)

func TestSystemExchangeUpgrade(t *testing.T) {
	ready := &PlatformInfo{System: &SystemCapabilities{Version: 1, Threads: true, Delegation: true, ReplyEvents: true, ExchangeOwnership: true}}
	for _, tc := range []struct {
		p       *PlatformInfo
		saved   ExchangeOwner
		pending bool
		want    ExchangeOwner
		blocked bool
	}{
		{nil, "", false, LegacyExchange, false}, {&PlatformInfo{}, "", false, LegacyExchange, false},
		{ready, "", false, SystemExchange, false}, {ready, "", true, LegacyExchange, false},
		{ready, LegacyExchange, true, LegacyExchange, false}, {ready, SystemExchange, true, SystemExchange, false},
		{nil, SystemExchange, true, SystemExchange, true}, {ready, "invalid", true, "", true},
	} {
		if got, err := tc.p.SelectExchangeOwner(tc.saved, tc.pending); got != tc.want || (err != nil) != tc.blocked {
			t.Errorf("%+v => %v %v", tc, got, err)
		}
	}
}

type delegationTool struct{ eventDeliveryTestApp }

func (delegationTool) MCPTools() []Tool {
	return []Tool{{Name: "handoff", HandlerCtx: func(ctx context.Context, a *AppCtx, args map[string]any) (any, error) {
		if args["caller"] != nil {
			return nil, context.Canceled
		}
		return a.SystemAPI().WithDelivery(SystemDelivery{Notify: true}).Delegate(ctx, "files", "task:42", "work")
	}}}
}
func TestSystemSDKToolAndThread(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/apps/callback/system" {
			t.Error(r.URL)
		}
		var b map[string]any
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b["project_id"] != "p" {
			t.Error(b, err)
		}
		switch {
		case b["delegate"] == "files":
			if b["caller"] != "proof" || b["notify"] != true || len(b) != 6 {
				t.Error(b)
			}
		case b["agent"] == "manager":
			if b["thread_id"] != "conversation" || b["notify"] != true || len(b) != 6 {
				t.Error(b)
			}
		case b["interface"] == "inbox":
			if b["thread_id"] != "conversation" || b["notify"] != true || len(b) != 6 {
				t.Error(b)
			}
		case b["lookup"] == "task:42":
			w.Write([]byte(`{"owner":"system","id":"exchange"}`))
			return
		default:
			t.Error(b)
		}
		w.Write([]byte(`{"id":"exchange"}`))
	}))
	defer server.Close()
	app := &AppCtx{manifest: &Manifest{}, platform: newHTTPPlatformClient(server.URL, "secret"), logger: silentLogger{}}
	api := app.WithProject("p").SystemAPI()
	if _, err := api.Delegate(WithCaller(t.Context(), &Caller{AgentID: 1}), "files", "x", "work"); err == nil {
		t.Fatal("forged identity")
	}
	if x, err := api.WithDelivery(SystemDelivery{ThreadID: "conversation", Notify: true}).Receive(t.Context(), "inbox", "chat:1", "hello"); err != nil || x.ID != "exchange" || api.delivery.Notify {
		t.Fatal(x, err)
	}
	for _, target := range []SystemTarget{{}, {Agent: "manager", Interface: "inbox"}} {
		if _, err := api.ReceiveTarget(t.Context(), target, "bad", "hello"); err == nil {
			t.Fatal("invalid destination accepted")
		}
	}
	if x, err := api.WithDelivery(SystemDelivery{ThreadID: "conversation", Notify: true}).ReceiveTarget(t.Context(), SystemTarget{Agent: "manager"}, "chat:2", "hello"); err != nil || x.ID != "exchange" {
		t.Fatal(x, err)
	}
	if v, err := api.ResolveExchange(t.Context(), "task:42"); err != nil || v.Owner != SystemExchange || v.ID != "exchange" {
		t.Fatal(v, err)
	}
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"handoff","arguments":{"_project_id":"p"}}}`))
	r.Header.Set(HeaderSystemCaller, "proof")
	w := httptest.NewRecorder()
	newMCPHandler(delegationTool{}, app).ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "exchange") || strings.Contains(w.Body.String(), "proof") {
		t.Fatal(w.Body.String())
	}
}

func TestSystemReplyNeedsHandlerAndTrustedSource(t *testing.T) {
	ev := Event{Event: AppBusDeliveryEvent, SourceApp: "apteva-server", DeliveryID: "one", ProjectID: "p", Data: map[string]any{"subscription_key": SystemReplySubscription, "event_id": "r", "topic": agentsystem.InteractionTopic, "data": agentsystem.Interaction{ID: "r", Action: "reply", Parent: "p1", TraceID: "t", InstallID: 1, Status: "delivered", Outcome: "failed"}}}
	if x, ok := DecodeSystemReply(ev); !ok || x.Parent != "p1" {
		t.Fatal(x)
	}
	mux := http.NewServeMux()
	mountFrameworkRoutes(mux, eventDeliveryTestApp{}, &AppCtx{logger: silentLogger{}})
	raw, _ := json.Marshal(ev)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/events", strings.NewReader(string(raw))))
	if w.Code != 422 {
		t.Fatal(w.Code)
	}
	ev.Data["data"] = agentsystem.Interaction{ID: "r", Action: agentsystem.ActionNotice, Parent: "p1", TraceID: "t", InstallID: 1, Status: "delivered"}
	if x, ok := DecodeSystemReply(ev); !ok || x.Action != agentsystem.ActionNotice {
		t.Fatal("missed review notification")
	}
	ev.SourceInstallID = 3
	if _, ok := DecodeSystemReply(ev); ok {
		t.Fatal("app spoof accepted")
	}
	ev.SourceInstallID = 0
	ev.Data["event_id"] = "wrong"
	if _, ok := DecodeSystemReply(ev); ok {
		t.Fatal("mismatched correlation")
	}
}
