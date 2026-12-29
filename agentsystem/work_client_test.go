package agentsystem

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNativeWorkClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/projects/p/system/work":
			if r.Method == "POST" {
				var op WorkUpdate
				if json.NewDecoder(r.Body).Decode(&op) != nil || op.Key != "attempt" || op.SourceID != "input" {
					t.Error(op)
				}
			} else if r.URL.Query().Get("before") != "12" || r.URL.Query().Get("agent") != "desk" {
				t.Error(r.URL)
			}
		case "/api/projects/p/system/requests":
			if r.URL.Query().Get("after") != "45" {
				t.Error(r.URL)
			}
		case "/api/projects/p/system/interactions":
			var op struct {
				Input
				Uploads []Upload
			}
			if json.NewDecoder(r.Body).Decode(&op) != nil || len(op.Uploads) != 1 || string(op.Uploads[0].Data) != "brief" {
				t.Error(op)
			}
		default:
			t.Error(r.URL)
		}
		w.Write([]byte("{}"))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL}
	ctx := t.Context()
	if _, e := c.WorkPage(ctx, "p", "desk", true, "12"); e != nil {
		t.Fatal(e)
	}
	if _, e := c.RequestsPage(ctx, "p", "45"); e != nil {
		t.Fatal(e)
	}
	if _, e := c.UpdateWork(ctx, "p", WorkUpdate{Action: "create", SourceID: "input", Key: "attempt"}); e != nil {
		t.Fatal(e)
	}
	if _, e := c.ReceiveWithFiles(ctx, "p", Input{Action: "receive", Agent: "desk", Message: "Review"}, []Upload{{Filename: "brief.txt", Data: []byte("brief")}}); e != nil {
		t.Fatal(e)
	}
}
