package sdk

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Imports lets an app pull existing data in from a connected service: a
// note-taking app from Notion, a CRM from a mailing-list provider. The app
// writes one function per source that reads the service and writes its own
// records; everything around it is the same in every app and lives here:
//
//   - calls to the connector, retried when the service asks to slow down
//   - a map from the service's ids to the app's records, so running an import
//     twice updates what is there instead of creating it again
//   - a cursor the source saves, so the next run reads only what changed
//   - progress and a result (created, updated, unchanged, skipped, failed)
//   - a preview that counts what would be imported and writes nothing
//   - one set of agent tools and HTTP routes, see Tools and Routes
//
// An import reads from the service and writes to the app. It never writes
// back to the service.
//
// An app wires it in three places:
//
//	// manifest: declare the connection and what can be imported from it
//	requires.permissions:  [platform.connections.execute]
//	requires.integrations: [{role: notion_source, compatible_slugs: [notion]}]
//	provides.imports:      [{source: notion, role: notion_source, label: ...}]
//
//	imports := sdk.NewImports(sdk.ImportSource{Source: "notion", Role: "notion_source", Run: importNotion})
//	func (a *App) MCPTools() []sdk.Tool    { return append(tools, a.imports.Tools()...) }
//	func (a *App) HTTPRoutes() []sdk.Route { return append(routes, a.imports.Routes()...) }
//
// The tools (imports_list, import_start, import_status) and routes
// (/imports, /imports/start, /imports/runs) are declared in the manifest
// like any other, so grants and route auth apply to them as usual.

// ImportDecl is one entry of provides.imports: a service this app can import
// from. It is what a dashboard or an agent reads to learn that connecting
// the service makes an import possible.
type ImportDecl struct {
	// Source is the connector's slug, as in the integrations catalog.
	Source string `yaml:"source" json:"source"`
	// Role is the requires.integrations role whose connection is read.
	Role string `yaml:"role" json:"role"`
	// Label is the action as a person reads it: "Import pages from Notion".
	Label string `yaml:"label" json:"label"`
	// Description says what is imported and what is left out.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

func validateImportDecls(m *Manifest) error {
	if len(m.Provides.Imports) > 0 {
		// An import reads its service through the bound connection, and the
		// platform refuses that call without this permission. Say so when
		// the manifest is read, not when the first import fails.
		allowed := false
		for _, permission := range m.Requires.Permissions {
			allowed = allowed || permission == PermConnectionsExecute
		}
		if !allowed {
			return fmt.Errorf("provides.imports: requires.permissions must include %s", PermConnectionsExecute)
		}
	}
	seen := map[string]bool{}
	for _, decl := range m.Provides.Imports {
		if !importIdentifier(decl.Source) {
			return fmt.Errorf("provides.imports: source %q must be a connector slug (lowercase letters, digits, hyphens)", decl.Source)
		}
		if seen[decl.Source] {
			return fmt.Errorf("provides.imports: source %q declared twice", decl.Source)
		}
		seen[decl.Source] = true
		if strings.TrimSpace(decl.Label) == "" {
			return fmt.Errorf("provides.imports[%q]: label required", decl.Source)
		}
		var dep *IntegrationDep
		for i := range m.Requires.Integrations {
			if m.Requires.Integrations[i].Role == decl.Role {
				dep = &m.Requires.Integrations[i]
			}
		}
		if decl.Role == "" || dep == nil {
			return fmt.Errorf("provides.imports[%q]: role %q is not declared in requires.integrations", decl.Source, decl.Role)
		}
		if dep.Kind != "" && dep.Kind != "integration" {
			return fmt.Errorf("provides.imports[%q]: role %q must be an integration, not %q", decl.Source, decl.Role, dep.Kind)
		}
		compatible := false
		for _, slug := range dep.CompatibleSlugs {
			compatible = compatible || slug == decl.Source
		}
		if !compatible {
			return fmt.Errorf("provides.imports[%q]: role %q does not list %q in compatible_slugs", decl.Source, decl.Role, decl.Source)
		}
	}
	return nil
}

func importIdentifier(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ImportSource is the app's importer for one service.
type ImportSource struct {
	Source string // connector slug; matches provides.imports[].source
	Role   string // requires.integrations role
	// Run reads the service through run.Call and writes the app's records.
	// It returns an error only when the import cannot go on; a single item
	// that cannot be imported is reported with run.Failed or run.Skipped.
	Run func(ctx context.Context, run *ImportRun) error
}

const (
	importItemsTable   = "_apteva_import_items"
	importRunsTable    = "_apteva_import_runs"
	importCursorsTable = "_apteva_import_cursors"

	// importRunsKept is how many finished runs per project and source stay
	// for import_status. Older ones are removed when a run starts.
	importRunsKept = 20
	// importDetailsKept bounds the skipped and failed items a run lists.
	importDetailsKept = 50

	importCallAttempts = 5
	importMaxRetryWait = 60 * time.Second
)

// Import run states.
const (
	ImportRunning   = "running"
	ImportSucceeded = "succeeded"
	ImportFailed    = "failed"
)

// ErrImportRunning is returned by Start while the same source is already
// being imported into the same project.
var ErrImportRunning = errors.New("an import from this source is already running")

// ErrImportNotConnected is returned by Start when no connection is bound to
// the source's role.
var ErrImportNotConnected = errors.New("no connection is bound for this import source")

// ImportItemNote is one item a run skipped or could not import.
type ImportItemNote struct {
	ExternalID string `json:"external_id,omitempty"`
	Title      string `json:"title,omitempty"`
	Reason     string `json:"reason"`
}

// ImportStatus is a run as tools and routes report it.
type ImportStatus struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	ProjectID  string `json:"project_id"`
	Status     string `json:"status"`
	Preview    bool   `json:"preview"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	// Total is the number of items the source expects, 0 while unknown.
	Total     int `json:"total"`
	Created   int `json:"created"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
	// Current names what is being imported right now.
	Current string `json:"current,omitempty"`
	Error   string `json:"error,omitempty"`
	// SkippedItems and FailedItems list at most 50 of each, with the reason.
	SkippedItems []ImportItemNote `json:"skipped_items,omitempty"`
	FailedItems  []ImportItemNote `json:"failed_items,omitempty"`
}

// ImportSourceInfo is a source as imports_list reports it.
type ImportSourceInfo struct {
	Source      string `json:"source"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	// Connected says whether a connection is bound to the source's role.
	Connected bool `json:"connected"`
	// Imported is how many of the service's items this project holds.
	Imported int           `json:"imported"`
	LastRun  *ImportStatus `json:"last_run,omitempty"`
}

// ImportCaller performs one connector call. Tests and apps with their own
// transport replace the default with Imports.SetCaller.
type ImportCaller func(ctx context.Context, app *AppCtx, role, tool string, input map[string]any) (*ExecuteResult, error)

// Imports runs an app's import sources.
type Imports struct {
	sources map[string]ImportSource
	order   []string

	mu          sync.Mutex
	caller      ImportCaller
	schemaFor   map[*sql.DB]uint64
	running     map[string]context.CancelFunc // project + "\x00" + source
	recovered   map[*sql.DB]bool
	now         func() time.Time
	sleep       func(context.Context, time.Duration) error
	synchronous bool // tests: Start returns when the run has finished
}

// NewImports returns the app's importer. A source with no Run, or declared
// twice, is a programming error and panics at start-up.
func NewImports(sources ...ImportSource) *Imports {
	i := &Imports{
		sources:   map[string]ImportSource{},
		schemaFor: map[*sql.DB]uint64{},
		running:   map[string]context.CancelFunc{},
		recovered: map[*sql.DB]bool{},
		now:       time.Now,
		sleep: func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		},
	}
	for _, s := range sources {
		if !importIdentifier(s.Source) || s.Role == "" || s.Run == nil {
			panic(fmt.Sprintf("sdk: import source %q needs a slug, a role and a Run function", s.Source))
		}
		if _, dup := i.sources[s.Source]; dup {
			panic(fmt.Sprintf("sdk: import source %q declared twice", s.Source))
		}
		i.sources[s.Source] = s
		i.order = append(i.order, s.Source)
	}
	return i
}

// SetCaller replaces how connector calls are made.
func (i *Imports) SetCaller(caller ImportCaller) {
	i.mu.Lock()
	i.caller = caller
	i.mu.Unlock()
}

func defaultImportCaller(ctx context.Context, app *AppCtx, role, tool string, input map[string]any) (*ExecuteResult, error) {
	bound := app.IntegrationFor(role)
	if bound == nil || bound.ConnectionID == 0 {
		return nil, ErrImportNotConnected
	}
	if api, ok := app.PlatformAPI().(IntegrationContextClient); ok {
		return api.ExecuteIntegrationToolContext(ctx, bound.ConnectionID, tool, input)
	}
	return app.PlatformAPI().ExecuteIntegrationTool(bound.ConnectionID, tool, input)
}

func importSchema() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ` + importItemsTable + ` (
			project_id  TEXT NOT NULL,
			source      TEXT NOT NULL,
			external_id TEXT NOT NULL,
			local_id    TEXT NOT NULL,
			hash        TEXT NOT NULL DEFAULT '',
			updated_at  TEXT NOT NULL,
			PRIMARY KEY (project_id, source, external_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ` + importRunsTable + ` (
			id          TEXT PRIMARY KEY,
			project_id  TEXT NOT NULL,
			source      TEXT NOT NULL,
			status      TEXT NOT NULL,
			preview     INTEGER NOT NULL DEFAULT 0,
			started_at  TEXT NOT NULL,
			finished_at TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE INDEX IF NOT EXISTS idx_apteva_import_runs ON ` + importRunsTable + ` (project_id, source, started_at)`,
		`CREATE TABLE IF NOT EXISTS ` + importCursorsTable + ` (
			project_id TEXT NOT NULL,
			source     TEXT NOT NULL,
			cursor     TEXT NOT NULL,
			PRIMARY KEY (project_id, source)
		)`,
	}
}

func (i *Imports) db(app *AppCtx) (*sql.DB, error) {
	db := app.AppDB()
	if db == nil {
		return nil, errors.New("imports need the app database")
	}
	generation := app.AppDBGeneration()
	i.mu.Lock()
	ready := i.schemaFor[db] == generation+1
	i.mu.Unlock()
	if ready {
		return db, nil
	}
	for _, statement := range importSchema() {
		if _, err := db.Exec(statement); err != nil {
			return nil, fmt.Errorf("imports: create table: %w", err)
		}
	}
	// A run still marked running belongs to a process that is gone.
	i.mu.Lock()
	first := !i.recovered[db]
	i.recovered[db] = true
	i.schemaFor[db] = generation + 1
	i.mu.Unlock()
	if first {
		_, _ = db.Exec(`UPDATE `+importRunsTable+` SET status=?, finished_at=?, record_json=json_set(record_json,'$.status',?,'$.error','the app restarted while this import was running; start it again to continue') WHERE status=?`,
			ImportFailed, i.now().UTC().Format(time.RFC3339), ImportFailed, ImportRunning)
	}
	return db, nil
}

// Start begins an import of source into the context's project and returns
// its status at once; the import goes on in the background. With preview
// the run counts what it would do and writes nothing.
func (i *Imports) Start(app *AppCtx, source string, preview bool) (ImportStatus, error) {
	src, ok := i.sources[source]
	if !ok {
		return ImportStatus{}, fmt.Errorf("unknown import source %q", source)
	}
	db, err := i.db(app)
	if err != nil {
		return ImportStatus{}, err
	}
	i.mu.Lock()
	caller := i.caller
	i.mu.Unlock()
	if caller == nil {
		caller = defaultImportCaller
		if bound := app.IntegrationFor(src.Role); bound == nil || bound.ConnectionID == 0 {
			return ImportStatus{}, ErrImportNotConnected
		}
	}
	project := app.CurrentProject()
	key := project + "\x00" + source
	ctx, cancel := context.WithCancel(context.Background())
	i.mu.Lock()
	if _, busy := i.running[key]; busy {
		i.mu.Unlock()
		cancel()
		return ImportStatus{}, ErrImportRunning
	}
	i.running[key] = cancel
	i.mu.Unlock()

	id := make([]byte, 12)
	_, _ = rand.Read(id)
	run := &ImportRun{
		imports: i, app: app, db: db, source: src, caller: caller,
		status: ImportStatus{
			ID: hex.EncodeToString(id), Source: source, ProjectID: project,
			Status: ImportRunning, Preview: preview, StartedAt: i.now().UTC().Format(time.RFC3339),
		},
	}
	_ = db.QueryRow(`SELECT cursor FROM `+importCursorsTable+` WHERE project_id=? AND source=?`, project, source).Scan(&run.cursor)
	run.nextCursor = run.cursor
	if _, err := db.Exec(`INSERT INTO `+importRunsTable+` (id, project_id, source, status, preview, started_at, record_json) VALUES (?,?,?,?,?,?,?)`,
		run.status.ID, project, source, ImportRunning, preview, run.status.StartedAt, run.recordJSON()); err != nil {
		i.finish(key)
		cancel()
		return ImportStatus{}, fmt.Errorf("imports: record run: %w", err)
	}
	_, _ = db.Exec(`DELETE FROM `+importRunsTable+` WHERE project_id=? AND source=? AND status<>? AND id NOT IN (SELECT id FROM `+importRunsTable+` WHERE project_id=? AND source=? ORDER BY started_at DESC, rowid DESC LIMIT ?)`,
		project, source, ImportRunning, project, source, importRunsKept)

	started := run.Status()
	work := func() {
		defer cancel()
		defer i.finish(key)
		stop := make(chan struct{})
		defer close(stop)
		go func() { // stop with the app
			select {
			case <-app.Done():
				cancel()
			case <-stop:
			}
		}()
		run.execute(ctx)
	}
	if i.synchronous {
		work()
		return run.Status(), nil
	}
	go work()
	return started, nil
}

func (i *Imports) finish(key string) {
	i.mu.Lock()
	delete(i.running, key)
	i.mu.Unlock()
}

// Status returns one run of the context's project.
func (i *Imports) Status(app *AppCtx, runID string) (ImportStatus, error) {
	db, err := i.db(app)
	if err != nil {
		return ImportStatus{}, err
	}
	var record string
	err = db.QueryRow(`SELECT record_json FROM `+importRunsTable+` WHERE id=? AND project_id=?`, runID, app.CurrentProject()).Scan(&record)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportStatus{}, fmt.Errorf("import run %q not found", runID)
	}
	if err != nil {
		return ImportStatus{}, err
	}
	var status ImportStatus
	if err := json.Unmarshal([]byte(record), &status); err != nil {
		return ImportStatus{}, err
	}
	return status, nil
}

// List returns the app's sources with their state in the context's project.
func (i *Imports) List(app *AppCtx) ([]ImportSourceInfo, error) {
	db, err := i.db(app)
	if err != nil {
		return nil, err
	}
	project := app.CurrentProject()
	i.mu.Lock()
	stubbed := i.caller != nil
	i.mu.Unlock()
	out := make([]ImportSourceInfo, 0, len(i.order))
	for _, name := range i.order {
		src := i.sources[name]
		info := ImportSourceInfo{Source: name, Connected: stubbed}
		if m := app.Manifest(); m != nil {
			for _, decl := range m.Provides.Imports {
				if decl.Source == name {
					info.Label, info.Description = decl.Label, decl.Description
				}
			}
		}
		if !stubbed {
			bound := app.IntegrationFor(src.Role)
			info.Connected = bound != nil && bound.ConnectionID != 0
		}
		_ = db.QueryRow(`SELECT COUNT(*) FROM `+importItemsTable+` WHERE project_id=? AND source=?`, project, name).Scan(&info.Imported)
		var record string
		if err := db.QueryRow(`SELECT record_json FROM `+importRunsTable+` WHERE project_id=? AND source=? ORDER BY started_at DESC, rowid DESC LIMIT 1`, project, name).Scan(&record); err == nil {
			var last ImportStatus
			if json.Unmarshal([]byte(record), &last) == nil {
				info.LastRun = &last
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// Forget removes the id map and cursor of a source in the context's project,
// so the next run treats every item as new. The app's own records stay.
func (i *Imports) Forget(app *AppCtx, source string) error {
	db, err := i.db(app)
	if err != nil {
		return err
	}
	project := app.CurrentProject()
	if _, err := db.Exec(`DELETE FROM `+importItemsTable+` WHERE project_id=? AND source=?`, project, source); err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM `+importCursorsTable+` WHERE project_id=? AND source=?`, project, source)
	return err
}

// ImportRun is what a source's Run function works with.
type ImportRun struct {
	imports *Imports
	app     *AppCtx
	db      *sql.DB
	source  ImportSource
	caller  ImportCaller

	mu         sync.Mutex
	status     ImportStatus
	cursor     string
	nextCursor string
	lastSaved  time.Time
}

// App is the app context, scoped to the project being imported into.
func (r *ImportRun) App() *AppCtx { return r.app }

// ProjectID is the project being imported into.
func (r *ImportRun) ProjectID() string { return r.status.ProjectID }

// Preview reports whether this run only counts. In a preview the source
// must not write its own records; Record and SetCursor write nothing.
func (r *ImportRun) Preview() bool { return r.status.Preview }

// Cursor is what the last successful run saved with SetCursor, or "".
func (r *ImportRun) Cursor() string { return r.cursor }

// SetCursor sets what the next run reads from. It is saved only when this
// run succeeds, so a run that fails half-way is repeated in full.
func (r *ImportRun) SetCursor(cursor string) {
	r.mu.Lock()
	r.nextCursor = cursor
	r.mu.Unlock()
}

// Call runs one of the connector's tools and decodes its answer into out
// (nil to ignore it). A rate limit or a server error is retried after the
// pause the service asks for.
func (r *ImportRun) Call(ctx context.Context, tool string, input map[string]any, out any) error {
	var last error
	for attempt := 1; attempt <= importCallAttempts; attempt++ {
		result, err := r.caller(ctx, r.app, r.source.Role, tool, input)
		if err != nil {
			return fmt.Errorf("%s %s: %w", r.source.Source, tool, err)
		}
		if result == nil {
			return fmt.Errorf("%s %s: empty answer", r.source.Source, tool)
		}
		if result.Success {
			if out == nil || len(result.Data) == 0 {
				return nil
			}
			if err := json.Unmarshal(result.Data, out); err != nil {
				return fmt.Errorf("%s %s: unexpected answer: %w", r.source.Source, tool, err)
			}
			return nil
		}
		body := strings.TrimSpace(string(result.Data))
		if len(body) > 300 {
			body = body[:300] + "…"
		}
		last = fmt.Errorf("%s %s: HTTP %d: %s", r.source.Source, tool, result.Status, body)
		if result.Status != http.StatusTooManyRequests && result.Status < 500 {
			return last
		}
		if attempt == importCallAttempts {
			break
		}
		wait := time.Duration(attempt*attempt) * time.Second
		for name, value := range result.Headers {
			if strings.EqualFold(name, "Retry-After") {
				if seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && seconds >= 0 {
					wait = time.Duration(seconds * float64(time.Second))
				}
			}
		}
		if wait > importMaxRetryWait {
			wait = importMaxRetryWait
		}
		if err := r.imports.sleep(ctx, wait); err != nil {
			return err
		}
	}
	return last
}

// ImportItem is what the id map knows about one of the service's items.
type ImportItem struct {
	// LocalID is the app's record for the item, "" when it is new.
	LocalID string
	// Changed is true when the item is new or its hash differs from the
	// one recorded, so the app's record has to be written.
	Changed bool
}

// ImportHash returns a stable hash of the values that make up an item, for
// Lookup and Record.
func ImportHash(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		_, _ = h.Write([]byte(strconv.Itoa(len(part)) + ":" + part))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Lookup says whether the item is already imported and whether it changed.
func (r *ImportRun) Lookup(externalID, hash string) (ImportItem, error) {
	var localID, recorded string
	err := r.db.QueryRow(`SELECT local_id, hash FROM `+importItemsTable+` WHERE project_id=? AND source=? AND external_id=?`,
		r.status.ProjectID, r.source.Source, externalID).Scan(&localID, &recorded)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportItem{Changed: true}, nil
	}
	if err != nil {
		return ImportItem{}, err
	}
	return ImportItem{LocalID: localID, Changed: recorded != hash}, nil
}

// Record notes that externalID is now the app's record localID, with this
// hash, and counts it as created or updated. Call it after the app's own
// write succeeded. With tx, the note commits with the app's write.
func (r *ImportRun) Record(tx *sql.Tx, externalID, localID, hash string) error {
	if externalID == "" || localID == "" {
		return errors.New("imports: Record needs the service's id and the app's id")
	}
	var exists int
	_ = r.db.QueryRow(`SELECT 1 FROM `+importItemsTable+` WHERE project_id=? AND source=? AND external_id=?`,
		r.status.ProjectID, r.source.Source, externalID).Scan(&exists)
	if !r.status.Preview {
		const upsert = `INSERT INTO ` + importItemsTable + ` (project_id, source, external_id, local_id, hash, updated_at) VALUES (?,?,?,?,?,?)
			ON CONFLICT(project_id, source, external_id) DO UPDATE SET local_id=excluded.local_id, hash=excluded.hash, updated_at=excluded.updated_at`
		args := []any{r.status.ProjectID, r.source.Source, externalID, localID, hash, r.imports.now().UTC().Format(time.RFC3339)}
		var err error
		if tx != nil {
			_, err = tx.Exec(upsert, args...)
		} else {
			_, err = r.db.Exec(upsert, args...)
		}
		if err != nil {
			return fmt.Errorf("imports: record item: %w", err)
		}
	}
	r.count(func(s *ImportStatus) {
		if exists == 1 {
			s.Updated++
		} else {
			s.Created++
		}
	})
	return nil
}

// WouldWrite counts an item a preview would create or update.
func (r *ImportRun) WouldWrite(existing bool) {
	r.count(func(s *ImportStatus) {
		if existing {
			s.Updated++
		} else {
			s.Created++
		}
	})
}

// Unchanged counts an item that is already imported and did not change.
func (r *ImportRun) Unchanged() { r.count(func(s *ImportStatus) { s.Unchanged++ }) }

// Skipped counts an item the app does not import, with the reason.
func (r *ImportRun) Skipped(externalID, title, reason string) {
	r.count(func(s *ImportStatus) {
		s.Skipped++
		if len(s.SkippedItems) < importDetailsKept {
			s.SkippedItems = append(s.SkippedItems, ImportItemNote{ExternalID: externalID, Title: title, Reason: reason})
		}
	})
}

// Failed counts an item that could not be imported; the run goes on.
func (r *ImportRun) Failed(externalID, title string, err error) {
	reason := "unknown error"
	if err != nil {
		reason = err.Error()
	}
	r.count(func(s *ImportStatus) {
		s.Failed++
		if len(s.FailedItems) < importDetailsKept {
			s.FailedItems = append(s.FailedItems, ImportItemNote{ExternalID: externalID, Title: title, Reason: reason})
		}
	})
}

// SetTotal says how many items the source expects, when it knows.
func (r *ImportRun) SetTotal(total int) { r.count(func(s *ImportStatus) { s.Total = total }) }

// Progress names what is being imported right now.
func (r *ImportRun) Progress(current string) { r.count(func(s *ImportStatus) { s.Current = current }) }

func (r *ImportRun) count(change func(*ImportStatus)) {
	r.mu.Lock()
	change(&r.status)
	due := r.imports.now().Sub(r.lastSaved) >= time.Second
	r.mu.Unlock()
	if due {
		r.save()
	}
}

// Status is the run as it stands.
func (r *ImportRun) Status() ImportStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := r.status
	status.SkippedItems = append([]ImportItemNote(nil), r.status.SkippedItems...)
	status.FailedItems = append([]ImportItemNote(nil), r.status.FailedItems...)
	return status
}

func (r *ImportRun) recordJSON() string {
	raw, _ := json.Marshal(r.status)
	return string(raw)
}

func (r *ImportRun) save() {
	r.mu.Lock()
	r.lastSaved = r.imports.now()
	record, status, finished := r.recordJSON(), r.status.Status, r.status.FinishedAt
	r.mu.Unlock()
	_, _ = r.db.Exec(`UPDATE `+importRunsTable+` SET status=?, finished_at=?, record_json=? WHERE id=?`, status, finished, record, r.status.ID)
}

func (r *ImportRun) execute(ctx context.Context) {
	err := func() (err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("import source panicked: %v", recovered)
			}
		}()
		return r.source.Run(ctx, r)
	}()
	r.mu.Lock()
	r.status.Current = ""
	r.status.FinishedAt = r.imports.now().UTC().Format(time.RFC3339)
	if err != nil {
		r.status.Status, r.status.Error = ImportFailed, err.Error()
	} else {
		r.status.Status = ImportSucceeded
	}
	succeeded, preview, next := err == nil, r.status.Preview, r.nextCursor
	r.mu.Unlock()
	if succeeded && !preview && next != r.cursor {
		_, _ = r.db.Exec(`INSERT INTO `+importCursorsTable+` (project_id, source, cursor) VALUES (?,?,?)
			ON CONFLICT(project_id, source) DO UPDATE SET cursor=excluded.cursor`, r.status.ProjectID, r.source.Source, next)
	}
	r.save()
}
