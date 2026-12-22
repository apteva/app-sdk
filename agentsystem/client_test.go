package agentsystem

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientPreviewRestore(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var q Request
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&q) != nil || q.Restore != 2 || q.Document != "" {
			t.Error(r.Method, q)
		}
		switch r.URL.Path {
		case "/api/projects/p/system/diff":
			if q.Base != 0 || q.Plan != "" {
				t.Error(q)
			}
			json.NewEncoder(w).Encode(Plan{Base: 4, Plan: "reviewed"})
		case "/api/projects/p/system/apply":
			if q.Base != 4 || q.Plan != "reviewed" {
				t.Error(q)
			}
			json.NewEncoder(w).Encode(Snapshot{Revision: 5})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL + "/", HTTP: srv.Client()}
	p, e := c.Diff(t.Context(), "p", Request{Restore: 2})
	if e != nil {
		t.Fatal(e)
	}
	v, e := c.Restore(t.Context(), "p", 2, p)
	if e != nil || v.Revision != 5 || calls != 2 {
		t.Fatal(v, e, calls)
	}
}
func TestClientRejectsBadPathsRedirectsAndCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/projects/demo/system" {
			t.Errorf("unintended request %s", r.URL.Path)
		}
		http.Redirect(w, r, "/other-project", 307)
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	for _, id := range []string{"", ".", "..", "a/b", "a\\b"} {
		if _, e := c.Export(t.Context(), id); e == nil {
			t.Error(id)
		}
	}
	if _, e := c.Export(t.Context(), "demo"); e == nil || !strings.Contains(e.Error(), "307") {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := c.Export(ctx, "demo"); e == nil {
		t.Fatal("cancelled request succeeded")
	}
}

func TestAgentTemplatesNeverImplicitlyGrantCapabilities(t *testing.T) {
	d, e := Parse([]byte(`apiVersion: agentsystem/v1alpha1
kind: System
name: Files
templates:
  staff:
    instructions: Report your findings.
    capabilities: [files]
    permissions:
      files: {default: allow}
agents:
  reader: {template: staff}
capabilities: {files: {}}
`))
	if e != nil {
		t.Fatal(e)
	}
	a := d.Resolve("reader")
	if a.Instructions == "" || len(a.Capabilities) != 0 || len(a.Permissions) != 0 {
		t.Fatal(a)
	}
}
