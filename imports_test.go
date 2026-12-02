package sdk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A tiny app: contacts imported from a fake mailing-list service.
type importFixture struct {
	t       *testing.T
	db      *sql.DB
	ctx     *AppCtx
	imports *Imports
	// members is what the service holds: id -> email.
	members map[string]string
	order   []string
	calls   int
	// answer overrides the service's answer for a call number (1-based).
	answer map[int]*ExecuteResult
	slept  []time.Duration
}

func newImportFixture(t *testing.T) *importFixture {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "app.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE contacts (id INTEGER PRIMARY KEY AUTOINCREMENT, project_id TEXT NOT NULL, email TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	f := &importFixture{t: t, db: db, members: map[string]string{}, answer: map[int]*ExecuteResult{}}
	manifest := &Manifest{Name: "crm",
		Requires: Requires{Permissions: []Permission{PermConnectionsExecute}, Integrations: []IntegrationDep{{Role: "list_source", CompatibleSlugs: []string{"mailer"}}}},
		Provides: Provides{Imports: []ImportDecl{{Source: "mailer", Role: "list_source", Label: "Import contacts from Mailer"}}},
	}
	if err := validateImportDecls(manifest); err != nil {
		t.Fatal(err)
	}
	f.ctx = NewAppCtxForTest(manifest, db, nil, nil, nil).WithProject("p1")
	f.imports = NewImports(ImportSource{Source: "mailer", Role: "list_source", Run: f.run})
	f.imports.synchronous = true
	f.imports.sleep = func(_ context.Context, d time.Duration) error { f.slept = append(f.slept, d); return nil }
	f.imports.SetCaller(func(_ context.Context, _ *AppCtx, role, tool string, _ map[string]any) (*ExecuteResult, error) {
		f.calls++
		if role != "list_source" || tool != "list_members" {
			return nil, fmt.Errorf("unexpected call %s/%s", role, tool)
		}
		if forced := f.answer[f.calls]; forced != nil {
			return forced, nil
		}
		type member struct{ ID, Email string }
		var members []member
		for _, id := range f.order {
			members = append(members, member{id, f.members[id]})
		}
		data, _ := json.Marshal(map[string]any{"members": members})
		return &ExecuteResult{Success: true, Status: 200, Data: data}, nil
	})
	return f
}

func (f *importFixture) add(id, email string) {
	if _, ok := f.members[id]; !ok {
		f.order = append(f.order, id)
	}
	f.members[id] = email
}

// run is the app's importer: one contact per member.
func (f *importFixture) run(ctx context.Context, run *ImportRun) error {
	var page struct {
		Members []struct{ ID, Email string }
	}
	if err := run.Call(ctx, "list_members", nil, &page); err != nil {
		return err
	}
	run.SetTotal(len(page.Members))
	for _, m := range page.Members {
		if !strings.Contains(m.Email, "@") {
			run.Skipped(m.ID, m.Email, "not an email address")
			continue
		}
		hash := ImportHash(m.Email)
		item, err := run.Lookup(m.ID, hash)
		if err != nil {
			return err
		}
		if !item.Changed {
			run.Unchanged()
			continue
		}
		if run.Preview() {
			run.WouldWrite(item.LocalID != "")
			continue
		}
		local := item.LocalID
		if local == "" {
			res, err := f.db.Exec(`INSERT INTO contacts (project_id, email) VALUES (?, ?)`, run.ProjectID(), m.Email)
			if err != nil {
				run.Failed(m.ID, m.Email, err)
				continue
			}
			id, _ := res.LastInsertId()
			local = fmt.Sprint(id)
		} else if _, err := f.db.Exec(`UPDATE contacts SET email=? WHERE id=?`, m.Email, local); err != nil {
			run.Failed(m.ID, m.Email, err)
			continue
		}
		if err := run.Record(nil, m.ID, local, hash); err != nil {
			return err
		}
	}
	run.SetCursor(fmt.Sprintf("seen-%d", len(page.Members)))
	return nil
}

func (f *importFixture) contacts() []string {
	f.t.Helper()
	rows, err := f.db.Query(`SELECT email FROM contacts ORDER BY id`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var email string
		_ = rows.Scan(&email)
		out = append(out, email)
	}
	return out
}

func (f *importFixture) start(preview bool) ImportStatus {
	f.t.Helper()
	status, err := f.imports.Start(f.ctx, "mailer", preview)
	if err != nil {
		f.t.Fatalf("start: %v", err)
	}
	return status
}

// Running an import twice changes nothing; a changed item is updated in
// place; a new one is added.
func TestImportIsIdempotentAndUpdatesInPlace(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	f.add("m2", "grace@example.com")
	f.add("m3", "not-an-address")

	first := f.start(false)
	if first.Status != ImportSucceeded || first.Created != 2 || first.Skipped != 1 || first.Total != 3 {
		t.Fatalf("first run: %+v", first)
	}
	if len(first.SkippedItems) != 1 || first.SkippedItems[0].Reason != "not an email address" {
		t.Fatalf("the skipped item is not listed with its reason: %+v", first.SkippedItems)
	}

	second := f.start(false)
	if second.Created != 0 || second.Updated != 0 || second.Unchanged != 2 {
		t.Fatalf("second run should change nothing: %+v", second)
	}
	if got := f.contacts(); len(got) != 2 {
		t.Fatalf("contacts after two runs: %v", got)
	}

	f.add("m2", "grace.hopper@example.com")
	f.add("m4", "alan@example.com")
	third := f.start(false)
	if third.Created != 1 || third.Updated != 1 || third.Unchanged != 1 {
		t.Fatalf("third run: %+v", third)
	}
	got := f.contacts()
	if len(got) != 3 || got[1] != "grace.hopper@example.com" {
		t.Fatalf("the changed contact was not updated in place: %v", got)
	}
}

// A preview counts and writes nothing: no records, no id map, no cursor.
func TestImportPreviewWritesNothing(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	preview := f.start(true)
	if !preview.Preview || preview.Created != 1 || preview.Status != ImportSucceeded {
		t.Fatalf("preview: %+v", preview)
	}
	if got := f.contacts(); len(got) != 0 {
		t.Fatalf("a preview wrote contacts: %v", got)
	}
	var items, cursors int
	f.db.QueryRow(`SELECT COUNT(*) FROM ` + importItemsTable).Scan(&items)
	f.db.QueryRow(`SELECT COUNT(*) FROM ` + importCursorsTable).Scan(&cursors)
	if items != 0 || cursors != 0 {
		t.Fatalf("a preview recorded %d items and %d cursors", items, cursors)
	}
	// The real run after it still creates the contact.
	if real := f.start(false); real.Created != 1 {
		t.Fatalf("run after preview: %+v", real)
	}
}

// The cursor is saved when a run succeeds and handed to the next one; a
// failed run leaves it where it was.
func TestImportCursorIsSavedOnlyOnSuccess(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	var seen []string
	inner := f.imports.sources["mailer"]
	wrapped := inner
	wrapped.Run = func(ctx context.Context, run *ImportRun) error {
		seen = append(seen, run.Cursor())
		return inner.Run(ctx, run)
	}
	f.imports.sources["mailer"] = wrapped

	f.start(false)
	f.answer[f.calls+1] = &ExecuteResult{Success: false, Status: 403, Data: json.RawMessage(`{"message":"token revoked"}`)}
	failed := f.start(false)
	if failed.Status != ImportFailed || !strings.Contains(failed.Error, "HTTP 403") || !strings.Contains(failed.Error, "token revoked") {
		t.Fatalf("a refused call should fail the run with the service's answer: %+v", failed)
	}
	f.start(false)
	if len(seen) != 3 || seen[0] != "" || seen[1] != "seen-1" || seen[2] != "seen-1" {
		t.Fatalf("cursors handed to the runs: %q", seen)
	}
}

// A rate limit is waited out for as long as the service asks, then retried.
func TestImportCallWaitsOutARateLimit(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	f.answer[1] = &ExecuteResult{Success: false, Status: http.StatusTooManyRequests, Headers: map[string]string{"Retry-After": "7"}}
	f.answer[2] = &ExecuteResult{Success: false, Status: 503}
	status := f.start(false)
	if status.Status != ImportSucceeded || status.Created != 1 || f.calls != 3 {
		t.Fatalf("status=%+v calls=%d", status, f.calls)
	}
	if len(f.slept) != 2 || f.slept[0] != 7*time.Second {
		t.Fatalf("waits: %v, want the 7 s the service asked for first", f.slept)
	}
}

// Each project has its own id map: the same item imported into two projects
// is two records.
func TestImportsAreSeparatePerProject(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	f.start(false)
	other, err := f.imports.Start(f.ctx.WithProject("p2"), "mailer", false)
	if err != nil || other.Created != 1 {
		t.Fatalf("second project: %+v err=%v", other, err)
	}
	if _, err := f.imports.Status(f.ctx, other.ID); err == nil {
		t.Fatal("a project can read another project's run")
	}
	sources, err := f.imports.List(f.ctx)
	if err != nil || len(sources) != 1 || sources[0].Imported != 1 || sources[0].LastRun == nil || sources[0].Label != "Import contacts from Mailer" {
		t.Fatalf("list: %+v err=%v", sources, err)
	}
}

// One import per source and project at a time.
func TestImportRefusesASecondRunWhileOneIsRunning(t *testing.T) {
	f := newImportFixture(t)
	f.imports.synchronous = false
	release := make(chan struct{})
	entered := make(chan struct{})
	f.imports.sources["mailer"] = ImportSource{Source: "mailer", Role: "list_source", Run: func(context.Context, *ImportRun) error {
		close(entered)
		<-release
		return nil
	}}
	first, err := f.imports.Start(f.ctx, "mailer", false)
	if err != nil || first.Status != ImportRunning {
		t.Fatalf("first: %+v err=%v", first, err)
	}
	<-entered
	if _, err := f.imports.Start(f.ctx, "mailer", false); !errors.Is(err, ErrImportRunning) {
		t.Fatalf("second start: %v, want ErrImportRunning", err)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if status, _ := f.imports.Status(f.ctx, first.ID); status.Status == ImportSucceeded {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the run did not finish")
}

// A run left "running" by a process that is gone is reported as failed.
func TestImportRunLeftRunningIsMarkedFailedAfterRestart(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	done := f.start(false)
	if _, err := f.db.Exec(`UPDATE `+importRunsTable+` SET status='running', record_json=json_set(record_json,'$.status','running') WHERE id=?`, done.ID); err != nil {
		t.Fatal(err)
	}
	restarted := NewImports(ImportSource{Source: "mailer", Role: "list_source", Run: f.run})
	status, err := restarted.Status(f.ctx, done.ID)
	if err != nil || status.Status != ImportFailed || !strings.Contains(status.Error, "restarted") {
		t.Fatalf("status=%+v err=%v", status, err)
	}
}

func TestImportToolsAndRoutes(t *testing.T) {
	f := newImportFixture(t)
	f.add("m1", "ada@example.com")
	tools := map[string]Tool{}
	for _, tool := range f.imports.Tools() {
		tools[tool.Name] = tool
	}
	started, err := tools[ImportStartTool].Handler(f.ctx, map[string]any{"source": "mailer"})
	if err != nil || started.(ImportStatus).Created != 1 {
		t.Fatalf("import_start: %+v err=%v", started, err)
	}
	if _, err := tools[ImportStartTool].Handler(f.ctx, map[string]any{"source": "nope"}); err == nil {
		t.Fatal("an unknown source was accepted")
	}
	status, err := tools[ImportStatusTool].Handler(f.ctx, map[string]any{"run_id": started.(ImportStatus).ID})
	if err != nil || status.(ImportStatus).Status != ImportSucceeded {
		t.Fatalf("import_status: %+v err=%v", status, err)
	}

	mux := http.NewServeMux()
	for _, route := range f.imports.Routes(func(*http.Request) *AppCtx { return f.ctx }) {
		mux.HandleFunc(route.Method+" "+route.Pattern, route.Handler)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ImportStartPath, strings.NewReader(`{"source":"mailer","preview":true}`)))
	var viaRoute ImportStatus
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &viaRoute) != nil || !viaRoute.Preview || viaRoute.Unchanged != 1 {
		t.Fatalf("POST start: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ImportsListPath, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"imported":1`) {
		t.Fatalf("GET list: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ImportStatusPath+"?id=missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing run: %d", rec.Code)
	}
}

func TestImportDeclarationsAreValidated(t *testing.T) {
	base := func() *Manifest {
		return &Manifest{Name: "notes",
			Requires: Requires{Permissions: []Permission{PermConnectionsExecute}, Integrations: []IntegrationDep{{Role: "notion_source", CompatibleSlugs: []string{"notion"}}}},
			Provides: Provides{Imports: []ImportDecl{{Source: "notion", Role: "notion_source", Label: "Import pages from Notion"}}},
		}
	}
	if err := validateImportDecls(base()); err != nil {
		t.Fatal(err)
	}
	for name, breakIt := range map[string]func(*Manifest){
		"role not declared":      func(m *Manifest) { m.Provides.Imports[0].Role = "other" },
		"slug not compatible":    func(m *Manifest) { m.Requires.Integrations[0].CompatibleSlugs = []string{"mailchimp"} },
		"no label":               func(m *Manifest) { m.Provides.Imports[0].Label = " " },
		"role is an app binding": func(m *Manifest) { m.Requires.Integrations[0].Kind = "app" },
		"declared twice":         func(m *Manifest) { m.Provides.Imports = append(m.Provides.Imports, m.Provides.Imports[0]) },
		"bad slug":               func(m *Manifest) { m.Provides.Imports[0].Source = "Notion!" },
		"no permission to call":  func(m *Manifest) { m.Requires.Permissions = nil },
	} {
		m := base()
		breakIt(m)
		if err := validateImportDecls(m); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}
