package sdk

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Import tool and route names. They are the same in every app that offers
// imports, so an agent or a dashboard that learned them once knows them all.
const (
	ImportsListTool  = "imports_list"
	ImportStartTool  = "import_start"
	ImportStatusTool = "import_status"

	ImportsListPath  = "/imports"
	ImportStartPath  = "/imports/start"
	ImportStatusPath = "/imports/runs"
)

// Tools returns the import tools. Add them to the app's MCPTools and declare
// them in the manifest's provides.mcp_tools.
func (i *Imports) Tools() []Tool {
	return []Tool{
		{
			Name:        ImportsListTool,
			Description: "List the services this app can import existing data from. For each: whether it is connected, how many of its items are already imported, and the last import run.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			Annotations: map[string]any{"readOnlyHint": true},
			Handler: func(ctx *AppCtx, _ map[string]any) (any, error) {
				sources, err := i.List(ctx)
				if err != nil {
					return nil, err
				}
				return map[string]any{"sources": sources}, nil
			},
		},
		{
			Name:        ImportStartTool,
			Description: "Start importing existing data from a connected service into this app. It runs in the background: the answer is the run's id and state; follow it with import_status. Running it again imports only what is new or changed and never duplicates. With preview=true it counts what would be imported and writes nothing. It never changes anything in the service.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":  map[string]any{"type": "string", "description": "The service to import from, as imports_list names it."},
					"preview": map[string]any{"type": "boolean", "description": "Count what would be imported without writing anything."},
				},
				"required": []string{"source"},
			},
			Handler: func(ctx *AppCtx, args map[string]any) (any, error) {
				source, _ := args["source"].(string)
				preview, _ := args["preview"].(bool)
				return i.Start(ctx, source, preview)
			},
		},
		{
			Name:        ImportStatusTool,
			Description: "Progress and result of an import run: how many items were created, updated, unchanged, skipped and failed, with the reason for each skipped or failed item.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"run_id": map[string]any{"type": "string", "description": "The id import_start returned."}},
				"required":   []string{"run_id"},
			},
			Annotations: map[string]any{"readOnlyHint": true},
			Handler: func(ctx *AppCtx, args map[string]any) (any, error) {
				id, _ := args["run_id"].(string)
				return i.Status(ctx, id)
			},
		},
	}
}

// Routes returns the import routes for the app's own panel. Add them to the
// app's HTTPRoutes and declare them in the manifest's provides.http_routes.
// The project comes from the request the platform forwards, as for the app's
// other routes; scope gives the app context for a request.
//
//	GET  /imports            the sources and their state
//	POST /imports/start      {"source": "...", "preview": false}
//	GET  /imports/runs?id=   one run
func (i *Imports) Routes(scope func(*http.Request) *AppCtx) []Route {
	respond := func(w http.ResponseWriter, status int, value any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	fail := func(w http.ResponseWriter, err error) {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, ErrImportRunning):
			status = http.StatusConflict
		case errors.Is(err, ErrImportNotConnected):
			status = http.StatusPreconditionFailed
		}
		respond(w, status, map[string]string{"error": err.Error()})
	}
	return []Route{
		{Method: http.MethodGet, Pattern: ImportsListPath, Handler: func(w http.ResponseWriter, r *http.Request) {
			sources, err := i.List(scope(r))
			if err != nil {
				fail(w, err)
				return
			}
			respond(w, http.StatusOK, map[string]any{"sources": sources})
		}},
		{Method: http.MethodPost, Pattern: ImportStartPath, Handler: func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Source  string `json:"source"`
				Preview bool   `json:"preview"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
				fail(w, errors.New("invalid JSON body"))
				return
			}
			status, err := i.Start(scope(r), body.Source, body.Preview)
			if err != nil {
				fail(w, err)
				return
			}
			respond(w, http.StatusAccepted, status)
		}},
		{Method: http.MethodGet, Pattern: ImportStatusPath, Handler: func(w http.ResponseWriter, r *http.Request) {
			status, err := i.Status(scope(r), r.URL.Query().Get("id"))
			if err != nil {
				respond(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
			respond(w, http.StatusOK, status)
		}},
	}
}
