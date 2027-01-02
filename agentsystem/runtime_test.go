package agentsystem

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAttachChecksRuntimeIdentityAndRevision(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" || r.URL.Path != "/api/projects/shop/system/runtime" {
			http.Error(w, "denied", 403)
			return
		}
		json.NewEncoder(w).Encode(Runtime{Protocol: RuntimeProtocol, ServerVersion: "dev", ProjectID: "shop", Revision: 9, Features: []string{"work"}})
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, Token: "test"}
	a := Attachment{ProjectID: "shop", Revision: 9, Required: []string{"work"}}
	if _, err := c.Attach(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	a.Revision++
	if _, err := c.Attach(t.Context(), a); err == nil {
		t.Error("attached to stale revision")
	}
	a.Revision = 9
	a.Required = []string{"unavailable"}
	if _, err := c.Attach(t.Context(), a); err == nil {
		t.Error("missing capability accepted")
	}
	c.BaseURL = "http://example.invalid"
	if _, err := c.Attach(t.Context(), a); err == nil {
		t.Error("accepted insecure transport")
	}
}

func TestEventNamespaceAndUnknownPricing(t *testing.T) {
	a := Trigger{Conversation: "customer", ConversationName: "shop-a"}
	b := a
	b.ConversationName = "shop-b"
	payload := map[string]any{"customer": 42}
	x, e := a.ConversationID(payload)
	y, f := b.ConversationID(payload)
	if x != "shop-a=42" || y != "shop-b=42" || e != nil || f != nil {
		t.Fatal(x, y, e, f)
	}
	if (&Budget{CostUSD: 1}).Percent(Usage{Unpriced: true}, 3) < 100 {
		t.Fatal("unpriced use treated as free")
	}
	if (&Budget{Tokens: 100}).Percent(Usage{Unpriced: true, Tokens: 20}, 0) != 20 {
		t.Fatal("token budget affected by missing price")
	}
}
