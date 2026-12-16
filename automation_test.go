package sdk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const automationTestRow = `{"id":"42","name":"Reminders","trigger":"event","steps":[{"id":"one","app":"calendar"},{"id":"two","connection_id":7},{"id":"three","kind":"branch"}],"running":true,"run_id":"187","current_step":"two"}`

func TestAutomationExamples(t *testing.T) {
	doc, err := os.ReadFile("docs/automation.md")
	if err != nil {
		t.Fatal(err)
	}
	example := func(language string) []byte {
		t.Helper()
		_, rest, found := strings.Cut(string(doc), "```"+language+"\n")
		block, _, end := strings.Cut(rest, "\n```")
		if !found || !end {
			t.Fatalf("missing %s example", language)
		}
		return []byte(block)
	}
	m, err := ParseManifest(example("yaml"))
	if err != nil {
		t.Fatal(err)
	}
	export := m.Provides.AutomationExport()
	if export == nil {
		t.Fatal("example must declare an automation summary")
	}
	if _, err := ParseAppExport(example("json"), export.Contract); err != nil {
		t.Fatal(err)
	}
}

func TestAutomationSummary(t *testing.T) {
	overview := `{"enabled":6,"rows":[` + automationTestRow + `]}`
	wrap := func(data string) []byte {
		return []byte(`{"contract":"apteva.summary/v1","sections":[],"automation":` + data + `}`)
	}
	v, err := ParseAppExport(wrap(overview), SummaryExportContract)
	if err != nil {
		t.Fatal(err)
	}
	summary := v.(*SummaryExport)
	a := summary.Automation
	if a == nil || a.Enabled != 6 || len(a.Rows) != 1 || a.Rows[0].CurrentStep != "two" || a.Rows[0].Steps[1].ConnectionID != 7 {
		t.Fatalf("lost automation details: %+v", a)
	}
	empty := `{"enabled":0,"rows":[]}`
	if _, err := ParseAppExport(wrap(empty), SummaryExportContract); err != nil {
		t.Fatal(err)
	}
	for name, invalid := range map[string]string{
		"missing count":     `{"rows":[]}`,
		"null count":        `{"enabled":null,"rows":[]}`,
		"empty target":      strings.Replace(overview, `"connection_id":7`, `"connection_id":0`, 1),
		"missing inventory": `{"enabled":2}`,
		"too many visible":  strings.Replace(overview, "6", "0", 1),
		"duplicate row":     strings.Replace(overview, automationTestRow, automationTestRow+","+automationTestRow, 1),
		"duplicate step":    strings.Replace(overview, "three", "one", 1),
		"unknown step":      strings.Replace(overview, `"current_step":"two"`, `"current_step":"x"`, 1),
		"idle with run":     strings.Replace(overview, "true", "false", 1),
		"missing run ID":    strings.Replace(overview, `"run_id":"187",`, "", 1),
		"bad app":           strings.Replace(overview, "calendar", "../private", 1),
		"ambiguous":         strings.Replace(overview, `"connection_id"`, `"app":"other","connection_id"`, 1),
		"unsafe connection": strings.Replace(overview, ":7", ":9007199254740992", 1),
		"no reference":      strings.Replace(overview, `,"kind":"branch"`, "", 1),
		"raw payload":       strings.Replace(overview, `"app":`, `"input":"secret","app":`, 1),
		"unsafe label":      strings.Replace(overview, "Reminders", `one\ntwo`, 1),
		"invalid trigger":   strings.Replace(overview, "event", "https://example.org", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseAppExport(wrap(invalid), SummaryExportContract); err == nil {
				t.Fatalf("invalid overview accepted: %s", invalid)
			}
		})
	}
	legacy := `{"contract":"apteva.summary/v1","sections":[]}`
	value, err := ParseAppExport([]byte(legacy), SummaryExportContract)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := json.Marshal(value); err != nil || string(out) != legacy {
		t.Fatalf("ordinary summary changed: %s %v", out, err)
	}
}

func TestAutomationManifestAndExport(t *testing.T) {
	m, err := ParseManifest([]byte(`
schema: apteva-app/v1
name: rules
version: 1.0.0
provides:
  activity_view: automation
  http_routes:
    - prefix: /exports/
  publishes:
    - name: rule.updated
  exports:
    - id: overview
      contract: apteva.summary/v1
      label: Rules
      endpoint: /exports/overview
      changes_on: [rule.updated]
`))
	if err != nil {
		t.Fatal(err)
	}
	p := m.Provides
	overview := p.AutomationExport()
	if overview == nil || overview.ChangesOn[0] != "rule.updated" {
		t.Fatal("missing automation declaration")
	}
	p.Exports = []AppExport{{ID: "a", Contract: SummaryExportContract}, {ID: "b", Contract: SummaryExportContract}}
	if p.AutomationExport() != nil {
		t.Fatal("ambiguous summary")
	}
	p.Exports = append(p.Exports, *overview)
	if e := p.AutomationExport(); e == nil || e.ID != "overview" {
		t.Fatal("explicit overview ignored")
	}
	p.Exports = p.Exports[:1]
	if p.AutomationExport() == nil {
		t.Fatal("sole summary ignored")
	}
	p.ActivityView = "tasks"
	if p.AutomationExport() != nil {
		t.Fatal("selected unrelated view")
	}

	t.Setenv("APTEVA_APP_TOKEN", "test-token")
	summary := SummaryExport{ExportMetadata: ExportMetadata{Contract: SummaryExportContract}, Sections: []ExportSection{},
		Automation: &AutomationOverview{Rows: []AutomationRow{}}}
	route, err := AppExportRoute(*overview, func(*http.Request) (any, error) { return summary, nil })
	if err != nil {
		t.Fatal(err)
	}
	read := func(token string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, overview.Endpoint, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		route.Handler(w, r)
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body.String())
		}
	}
	read("other", 401)
	read("test-token", 200)
	summary.Automation.Rows = nil
	read("test-token", 500)
}
