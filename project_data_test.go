package sdk

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type portableApp struct{ App }

func (portableApp) ExportProjectData(_ *AppCtx, in ProjectDataExport) (any, error) {
	return map[string]any{"owner": in.Agents[7], "samples": in.Samples}, nil
}
func (portableApp) ImportProjectData(_ *AppCtx, in ProjectDataImport) (ProjectDataResult, error) {
	if string(in.Data) == `"bad"` {
		return ProjectDataResult{}, errors.New("unknown format")
	}
	return ProjectDataResult{Changes: []ProjectDataChange{{Action: "create", Kind: "procedure", Name: in.ProjectID}}}, nil
}

func TestProjectDataRoute(t *testing.T) {
	t.Setenv("APTEVA_APP_TOKEN", "secret")
	call := func(app App, token, body string) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		mountProjectDataRoute(mux, app, nil)
		r := httptest.NewRequest("POST", ProjectDataPath, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	export := `{"export":{"project_id":"p","agents":{"7":"manager"},"samples":true}}`
	for _, c := range []struct {
		name, token, body string
		app               App
		code              int
		want              string
	}{
		{"export", "secret", export, portableApp{}, 200, `{"owner":"manager","samples":true}`},
		{"import", "secret", `{"import":{"project_id":"p","data":{}}}`, portableApp{}, 200, `"action":"create"`},
		{"app refuses", "secret", `{"import":{"project_id":"p","data":"bad"}}`, portableApp{}, 422, "unknown format"},
		{"wrong token", "other", export, portableApp{}, 401, ""},
		{"no project", "secret", `{"export":{}}`, portableApp{}, 400, ""},
		{"both", "secret", `{"export":{"project_id":"p"},"import":{"project_id":"p"}}`, portableApp{}, 400, ""},
		{"not portable", "secret", export, struct{ App }{}, 404, ""},
	} {
		w := call(c.app, c.token, c.body)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
		if marked := w.Header().Get(HeaderProjectData) != ""; marked != (c.code != 401 && c.code != 404) {
			t.Errorf("%s: wrong contract marker", c.name)
		}
	}
}
