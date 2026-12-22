package sdk

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

// A project package carries a complete project to another project or server.
// The platform packs agents, tests, apps and layout. An app that owns project
// setup, such as procedures and schedules, adds its own part by implementing
// ProjectDataApp.

// ProjectDataPath is an SDK-owned route. Platform gateways never forward it
// from outside, and it only accepts the app's own token.
const ProjectDataPath = "/_apteva/runtime/project-data"

// HeaderProjectData marks an answer from an app that implements the contract.
// Apps on an older SDK may answer unknown routes with a page of their own.
const HeaderProjectData = "X-Apteva-Project-Data"

const projectDataVersion = "1"

// ProjectDataMaxBytes bounds one app's part of a package.
const ProjectDataMaxBytes = 1 << 20

// ProjectDataExport asks an app for its setup in one project.
type ProjectDataExport struct {
	ProjectID string `json:"project_id"`
	// Agents maps live agent IDs to their portable keys.
	Agents map[int64]string `json:"agents,omitempty"`
	// Samples also asks for a small amount of example content. Without it,
	// export setup only.
	Samples bool `json:"samples,omitempty"`
}

// ProjectDataImport adds a previously exported part to a project.
type ProjectDataImport struct {
	ProjectID string `json:"project_id"`
	// Agents maps portable keys to live agent IDs. In a preview, an agent that
	// does not exist yet has the ID 0.
	Agents map[string]int64 `json:"agents,omitempty"`
	// Preview reports the changes without making them.
	Preview bool            `json:"preview,omitempty"`
	Data    json.RawMessage `json:"data"`
}

// ProjectDataChange is one line an operator reviews before importing.
type ProjectDataChange struct {
	Action string `json:"action"` // create, update or unchanged
	Kind   string `json:"kind"`   // the app's word for it, such as "procedure"
	Name   string `json:"name"`
}

type ProjectDataResult struct {
	Changes  []ProjectDataChange `json:"changes"`
	Warnings []string            `json:"warnings,omitempty"`
}

// ProjectDataApp is optional. ExportProjectData returns JSON-encodable setup,
// or nil when the project has none. Name agents by key, other apps by name and
// everything else by a name people chose. Never include credentials, database
// IDs, run history or customer data.
//
// ImportProjectData must be safe to repeat, and must not start work by itself:
// leave imported schedules and triggers paused until a person turns them on.
type ProjectDataApp interface {
	ExportProjectData(ctx *AppCtx, in ProjectDataExport) (any, error)
	ImportProjectData(ctx *AppCtx, in ProjectDataImport) (ProjectDataResult, error)
}

type projectDataRequest struct {
	Export *ProjectDataExport `json:"export,omitempty"`
	Import *ProjectDataImport `json:"import,omitempty"`
}

func mountProjectDataRoute(mux *http.ServeMux, app App, ctx *AppCtx) {
	source, ok := app.(ProjectDataApp)
	if !ok {
		return
	}
	mux.HandleFunc(ProjectDataPath, func(w http.ResponseWriter, r *http.Request) {
		// Never inherit a public-route exception or development no-auth mode.
		if token := os.Getenv("APTEVA_APP_TOKEN"); token == "" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set(HeaderProjectData, projectDataVersion)
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var in projectDataRequest
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, ProjectDataMaxBytes+64<<10)).Decode(&in)
		if err != nil || (in.Export == nil) == (in.Import == nil) {
			http.Error(w, "expected one export or import", http.StatusBadRequest)
			return
		}
		var project string
		if in.Export != nil {
			project = in.Export.ProjectID
		} else {
			project = in.Import.ProjectID
		}
		if strings.TrimSpace(project) == "" {
			http.Error(w, "project_id is required", http.StatusBadRequest)
			return
		}
		scoped := ctx
		if ctx != nil {
			scoped = ctx.WithProject(project)
		}
		var out any
		if in.Export != nil {
			out, err = source.ExportProjectData(scoped, *in.Export)
		} else {
			out, err = source.ImportProjectData(scoped, *in.Import)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		raw, err := json.Marshal(out)
		if err != nil || len(raw) > ProjectDataMaxBytes {
			http.Error(w, "project data is invalid or larger than 1 MiB", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
}
