package sdk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type sentEvent struct {
	project, id, topic, data string
}

// outboxHarness is an app database with an outbox whose deliveries are
// captured instead of sent.
type outboxHarness struct {
	t      *testing.T
	db     *sql.DB
	ctx    *AppCtx
	outbox *EventOutbox
	clock  time.Time

	mu   sync.Mutex
	sent []sentEvent
	// fail decides what a delivery returns; nil means the platform accepts.
	fail func(eventID string) error
}

func newOutboxHarness(t *testing.T, publishes ...EventDecl) *outboxHarness {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "app.db")+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE payments (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, amount INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	h := &outboxHarness{t: t, db: db, clock: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	h.ctx = NewAppCtxForTest(&Manifest{Name: "billing", Provides: Provides{Publishes: publishes}}, db, nil, nil, nil)
	h.outbox = h.ctx.EventOutbox()
	h.outbox.now = func() time.Time { return h.clock }
	h.outbox.SetPublisher(func(_ context.Context, project, id, topic string, data json.RawMessage) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.fail != nil {
			if err := h.fail(id); err != nil {
				return err
			}
		}
		h.sent = append(h.sent, sentEvent{project, id, topic, string(data)})
		return nil
	})
	return h
}

// record writes a payment and its event in one transaction, then commits or
// rolls back.
func (h *outboxHarness) record(id string, commit bool, edit ...func(*OutboxEvent)) error {
	h.t.Helper()
	tx, err := h.db.Begin()
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO payments (id, project_id, amount) VALUES (?, 'p1', 100)`, id); err != nil {
		h.t.Fatal(err)
	}
	event := OutboxEvent{ProjectID: "p1", EventID: "payment:" + id, Topic: "payment.recorded", Data: map[string]any{"id": id, "amount": 100}}
	for _, apply := range edit {
		apply(&event)
	}
	if err := h.outbox.Add(tx, event); err != nil {
		_ = tx.Rollback()
		return err
	}
	if !commit {
		return tx.Rollback()
	}
	return tx.Commit()
}

func (h *outboxHarness) deliver() int {
	h.t.Helper()
	n, err := h.outbox.DeliverPending(context.Background())
	if err != nil {
		h.t.Fatalf("deliver: %v", err)
	}
	return n
}

func (h *outboxHarness) sentIDs() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := make([]string, len(h.sent))
	for i, event := range h.sent {
		ids[i] = event.id
	}
	return strings.Join(ids, ",")
}

func (h *outboxHarness) status(eventID string) string {
	h.t.Helper()
	var status string
	if err := h.db.QueryRow(`SELECT status FROM `+outboxTable+` WHERE event_id = ?`, eventID).Scan(&status); err != nil {
		return "missing"
	}
	return status
}

func (h *outboxHarness) count() int {
	h.t.Helper()
	var n int
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM ` + outboxTable).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

// The event follows the record: sent once if the transaction commits, never
// if it rolls back, and still sent after a crash between commit and delivery.
func TestOutboxFollowsTheTransaction(t *testing.T) {
	h := newOutboxHarness(t)
	if err := h.record("a", false); err != nil {
		t.Fatal(err)
	}
	if h.deliver() != 0 || h.sentIDs() != "" {
		t.Fatalf("a rolled-back transaction sent %q", h.sentIDs())
	}
	if err := h.record("b", true); err != nil {
		t.Fatal(err)
	}
	// A crash here loses nothing: the row is in the database. A fresh outbox
	// on the same database, as after a restart, delivers it.
	outboxes.Delete(h.db)
	restarted := NewAppCtxForTest(&Manifest{Name: "billing"}, h.db, nil, nil, nil).EventOutbox()
	if restarted == h.outbox {
		t.Fatal("expected a new outbox after the restart")
	}
	var got []string
	restarted.SetPublisher(func(_ context.Context, _, id, _ string, data json.RawMessage) error {
		got = append(got, id+" "+string(data))
		return nil
	})
	if n, err := restarted.DeliverPending(context.Background()); err != nil || n != 1 {
		t.Fatalf("after restart: delivered %d err=%v", n, err)
	}
	if len(got) != 1 || got[0] != `payment:b {"amount":100,"id":"b"}` {
		t.Fatalf("delivered %q", got)
	}
	if n, _ := restarted.DeliverPending(context.Background()); n != 0 {
		t.Fatalf("delivered %d more after everything was sent", n)
	}
}

func TestOutboxRepeatAndConflict(t *testing.T) {
	h := newOutboxHarness(t)
	for i := 0; i < 3; i++ {
		if err := h.record("a", true); err != nil {
			t.Fatalf("repeat %d: %v", i, err)
		}
	}
	if h.count() != 1 || h.deliver() != 1 {
		t.Fatalf("a repeated event is stored %d times", h.count())
	}
	// A repeat after delivery is still a no-op and is not sent again.
	if err := h.record("a", true); err != nil || h.deliver() != 0 {
		t.Fatalf("repeat after delivery: err=%v", err)
	}
	for name, edit := range map[string]func(*OutboxEvent){
		"different payload": func(e *OutboxEvent) { e.Data = map[string]any{"id": "a", "amount": 999} },
		"different topic":   func(e *OutboxEvent) { e.Topic = "payment.refunded" },
		"different project": func(e *OutboxEvent) { e.ProjectID = "p2" },
	} {
		if err := h.record("a", true, edit); !errors.Is(err, ErrOutboxEventConflict) {
			t.Errorf("%s: err = %v, want ErrOutboxEventConflict", name, err)
		}
	}
	for name, edit := range map[string]func(*OutboxEvent){
		"no id":          func(e *OutboxEvent) { e.EventID = " " },
		"id too long":    func(e *OutboxEvent) { e.EventID = strings.Repeat("x", OutboxMaxEventIDLength+1) },
		"no topic":       func(e *OutboxEvent) { e.Topic = "" },
		"wildcard topic": func(e *OutboxEvent) { e.Topic = "payment.*" },
		"not JSON":       func(e *OutboxEvent) { e.Data = make(chan int) },
	} {
		if err := h.record("z", true, edit); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	big := func(e *OutboxEvent) { e.Data = strings.Repeat("x", OutboxMaxPayloadBytes) }
	if err := h.record("big", true, big); !errors.Is(err, ErrOutboxPayloadTooLarge) {
		t.Fatalf("oversized payload: err = %v", err)
	}
	if h.status("payment:z") != "missing" || h.status("payment:big") != "missing" {
		t.Fatal("a refused event was stored")
	}
}

// A failed delivery is retried later with a growing wait, and does not hold
// back events it has nothing to do with.
func TestOutboxRetriesWithBackoff(t *testing.T) {
	h := newOutboxHarness(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := h.record(id, true); err != nil {
			t.Fatal(err)
		}
	}
	h.fail = func(id string) error {
		if id == "payment:b" {
			return &platformHTTPError{path: "/emit", status: 503, body: "busy"}
		}
		return nil
	}
	if h.deliver() != 2 || h.sentIDs() != "payment:a,payment:c" {
		t.Fatalf("sent %q, want a and c while b fails", h.sentIDs())
	}
	if h.status("payment:b") != outboxPending {
		t.Fatalf("b status = %s", h.status("payment:b"))
	}
	// Not due yet: nothing is attempted.
	h.fail = func(string) error { t.Fatal("b retried before its wait was over"); return nil }
	h.deliver()
	// Once the wait has passed it goes out.
	h.fail = nil
	h.clock = h.clock.Add(outboxBackoffBase * 2)
	if h.deliver() != 1 || h.status("payment:b") != outboxDelivered {
		t.Fatalf("b after the wait: status=%s sent=%q", h.status("payment:b"), h.sentIDs())
	}
	for attempts, floor := range map[int]time.Duration{1: outboxBackoffBase * 8 / 10, 4: outboxBackoffBase * 8 * 8 / 10, 40: outboxBackoffCap * 8 / 10} {
		if got := outboxBackoff(attempts); got < floor || got > outboxBackoffCap*12/10 {
			t.Errorf("backoff after %d attempts = %v", attempts, got)
		}
	}
}

// What the platform refuses for good is marked failed and never retried.
func TestOutboxMarksPermanentFailures(t *testing.T) {
	h := newOutboxHarness(t)
	for _, id := range []string{"a", "b"} {
		if err := h.record(id, true); err != nil {
			t.Fatal(err)
		}
	}
	h.fail = func(id string) error {
		if id == "payment:a" {
			return &platformHTTPError{path: "/emit", status: 409, body: "event_id was reused with different content"}
		}
		return nil
	}
	if h.deliver() != 1 || h.status("payment:a") != outboxFailed || h.status("payment:b") != outboxDelivered {
		t.Fatalf("a=%s b=%s", h.status("payment:a"), h.status("payment:b"))
	}
	h.fail = func(string) error { t.Fatal("a refused event was sent again"); return nil }
	h.clock = h.clock.Add(24 * time.Hour)
	h.deliver()
	stats, err := h.outbox.Stats(context.Background())
	if err != nil || stats.Failed != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v err=%v", stats, err)
	}
	// An unreachable platform is not a refusal: the event keeps waiting.
	if err := h.record("c", true); err != nil {
		t.Fatal(err)
	}
	h.fail = func(string) error { return errors.New("dial tcp: connection refused") }
	h.deliver()
	if h.status("payment:c") != outboxPending {
		t.Fatalf("c status = %s", h.status("payment:c"))
	}
	h.clock = h.clock.Add(90 * time.Second)
	stats, _ = h.outbox.Stats(context.Background())
	if stats.Pending != 1 || stats.OldestPendingSeconds != 90 {
		t.Fatalf("stats = %+v", stats)
	}
}

// Events about the same record stay in order; others pass.
func TestOutboxOrderKeyKeepsARecordInOrder(t *testing.T) {
	h := newOutboxHarness(t)
	invoice := func(key string) func(*OutboxEvent) {
		return func(e *OutboxEvent) { e.OrderKey = key }
	}
	for _, step := range []struct{ id, key string }{{"inv1-created", "inv1"}, {"inv1-paid", "inv1"}, {"inv2-created", "inv2"}, {"free", ""}} {
		if err := h.record(step.id, true, invoice(step.key)); err != nil {
			t.Fatal(err)
		}
	}
	h.fail = func(id string) error {
		if id == "payment:inv1-created" {
			return &platformHTTPError{status: 503}
		}
		return nil
	}
	h.deliver()
	if h.sentIDs() != "payment:inv2-created,payment:free" {
		t.Fatalf("sent %q: inv1-paid must wait for inv1-created, the others must not", h.sentIDs())
	}
	h.fail = nil
	h.clock = h.clock.Add(time.Minute)
	h.deliver()
	if h.sentIDs() != "payment:inv2-created,payment:free,payment:inv1-created,payment:inv1-paid" {
		t.Fatalf("sent %q, want inv1 created before paid", h.sentIDs())
	}
	// A refused event does not block the ones after it for ever.
	if err := h.record("inv3-created", true, invoice("inv3")); err != nil {
		t.Fatal(err)
	}
	if err := h.record("inv3-paid", true, invoice("inv3")); err != nil {
		t.Fatal(err)
	}
	h.fail = func(id string) error {
		if id == "payment:inv3-created" {
			return &platformHTTPError{status: 400}
		}
		return nil
	}
	h.deliver()
	if h.status("payment:inv3-created") != outboxFailed || h.status("payment:inv3-paid") != outboxDelivered {
		t.Fatalf("created=%s paid=%s", h.status("payment:inv3-created"), h.status("payment:inv3-paid"))
	}
}

func historyIDs(page EventHistoryPage) string {
	ids := make([]string, len(page.Events))
	for i, event := range page.Events {
		ids[i] = event.EventID
	}
	return strings.Join(ids, ",")
}

func TestOutboxHistory(t *testing.T) {
	h := newOutboxHarness(t, EventDecl{Name: "payment.recorded", History: true}, EventDecl{Name: "payment.updated"})
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	at := func(day int) func(*OutboxEvent) {
		return func(e *OutboxEvent) { e.RecordedAt = base.AddDate(0, 0, day) }
	}
	// Added out of order, and two at the same instant.
	for _, step := range []struct {
		id  string
		day int
	}{{"d3", 3}, {"d1", 1}, {"d2b", 2}, {"d2a", 2}, {"d5", 5}} {
		if err := h.record(step.id, true, at(step.day)); err != nil {
			t.Fatal(err)
		}
	}
	other := func(e *OutboxEvent) { e.ProjectID = "p2"; e.RecordedAt = base.AddDate(0, 0, 1) }
	if err := h.record("other-project", true, other); err != nil {
		t.Fatal(err)
	}
	h.deliver()
	read := func(req EventHistoryRequest) EventHistoryPage {
		t.Helper()
		req.Topic, req.ProjectID = "payment.recorded", "p1"
		page, err := OutboxHistory(h.ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	all := read(EventHistoryRequest{})
	if historyIDs(all) != "payment:d1,payment:d2a,payment:d2b,payment:d3,payment:d5" || all.NextCursor != "" {
		t.Fatalf("all = %q next=%q", historyIDs(all), all.NextCursor)
	}
	if string(all.Events[0].Data) != `{"amount":100,"id":"d1"}` || !all.Events[0].RecordedAt.Equal(base.AddDate(0, 0, 1)) || all.Events[0].Topic != "payment.recorded" {
		t.Fatalf("first event = %+v", all.Events[0])
	}
	// Pages, including a page boundary between two events of the same instant.
	var paged []string
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		page := read(EventHistoryRequest{Limit: 2, Cursor: cursor})
		paged = append(paged, historyIDs(page))
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if strings.Join(paged, " | ") != "payment:d1,payment:d2a | payment:d2b,payment:d3 | payment:d5" {
		t.Fatalf("pages = %q", paged)
	}
	// Since is inclusive and Until exclusive.
	ranged := read(EventHistoryRequest{Since: base.AddDate(0, 0, 2), Until: base.AddDate(0, 0, 5)})
	if historyIDs(ranged) != "payment:d2a,payment:d2b,payment:d3" {
		t.Fatalf("range = %q", historyIDs(ranged))
	}
	if _, err := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "p1", Cursor: "not a cursor"}); err == nil {
		t.Fatal("a bad cursor was accepted")
	}
	// The built-in handler answers only for topics the manifest offers.
	source := outboxHistorySource{}
	if page, err := source.EventHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "p2"}); err != nil || historyIDs(page) != "payment:other-project" {
		t.Fatalf("other project: %q err=%v", historyIDs(page), err)
	}
	if _, err := source.EventHistory(h.ctx, EventHistoryRequest{Topic: "payment.updated", ProjectID: "p1"}); !errors.Is(err, ErrEventHistoryUnsupported) {
		t.Fatalf("topic without history: err = %v", err)
	}
	// A refused event is not history; one still waiting is.
	h.fail = func(string) error { return &platformHTTPError{status: 400} }
	if err := h.record("refused", true, at(6)); err != nil {
		t.Fatal(err)
	}
	h.deliver()
	h.fail = func(string) error { return errors.New("offline") }
	if err := h.record("waiting", true, at(7)); err != nil {
		t.Fatal(err)
	}
	h.deliver()
	if got := historyIDs(read(EventHistoryRequest{Since: base.AddDate(0, 0, 6)})); got != "payment:waiting" {
		t.Fatalf("after a refusal and a pending event: %q", got)
	}
}

// Storage stays bounded: ordinary topics are short-lived, history topics are
// capped, and nothing waiting is ever removed.
func TestOutboxPruneKeepsStorageBounded(t *testing.T) {
	h := newOutboxHarness(t, EventDecl{Name: "payment.recorded", History: true})
	start := h.clock
	add := func(id, topic string) {
		t.Helper()
		if err := h.record(id, true, func(e *OutboxEvent) { e.Topic = topic }); err != nil {
			t.Fatal(err)
		}
	}
	add("old-plain", "payment.updated")
	add("old-history", "payment.recorded")
	h.deliver()
	h.fail = func(string) error { return errors.New("offline") }
	add("old-waiting", "payment.updated")
	h.deliver()
	h.fail = nil

	// Eight days on: the delivered ordinary event is past its seven days.
	h.clock = start.Add(8 * 24 * time.Hour)
	add("new-plain", "payment.updated")
	if err := h.outbox.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"payment:old-plain": "missing", "payment:old-history": outboxDelivered,
		"payment:old-waiting": outboxPending, "payment:new-plain": outboxPending,
	} {
		if got := h.status(id); got != want {
			t.Errorf("after 8 days %s = %s, want %s", id, got, want)
		}
	}
	// Past the default history age the history event goes too.
	h.clock = start.Add(OutboxDefaultHistoryMaxAge + 24*time.Hour)
	if err := h.outbox.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.status("payment:old-history") != "missing" || h.status("payment:old-waiting") != outboxPending {
		t.Fatalf("history=%s waiting=%s", h.status("payment:old-history"), h.status("payment:old-waiting"))
	}
	stats, _ := h.outbox.Stats(context.Background())
	if stats.Rows != int64(h.count()) || stats.PayloadBytes == 0 {
		t.Fatalf("stats = %+v, rows in table = %d", stats, h.count())
	}

	// A row cap keeps the newest, and Forever keeps everything.
	h.outbox.configure(OutboxOptions{History: map[string]OutboxHistoryLimit{"payment.recorded": {MaxRows: 3}}})
	for i := 0; i < 8; i++ {
		add(fmt.Sprintf("h%d", i), "payment.recorded")
	}
	h.deliver()
	if err := h.outbox.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	page, _ := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "p1"})
	if historyIDs(page) != "payment:h5,payment:h6,payment:h7" {
		t.Fatalf("after a 3-row cap: %q", historyIDs(page))
	}
	h.outbox.configure(OutboxOptions{History: map[string]OutboxHistoryLimit{"payment.recorded": {Forever: true}}})
	h.clock = h.clock.Add(10 * 365 * 24 * time.Hour)
	if err := h.outbox.Prune(context.Background()); err != nil {
		t.Fatal(err)
	}
	if page, _ := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "p1"}); len(page.Events) != 3 {
		t.Fatalf("Forever kept %d events, want 3", len(page.Events))
	}

	// Forget removes what the app deletes, but never an event still waiting.
	h.fail = func(string) error { return errors.New("offline") }
	add("still-waiting", "payment.updated")
	h.deliver()
	removed, err := h.outbox.Forget(context.Background(), "payment:h5", "payment:still-waiting", "payment:none")
	if err != nil || removed != 1 || h.status("payment:h5") != "missing" || h.status("payment:still-waiting") != outboxPending {
		t.Fatalf("forget removed %d err=%v h5=%s waiting=%s", removed, err, h.status("payment:h5"), h.status("payment:still-waiting"))
	}
}

func TestOutboxImportKeepsIDsAndDeliveryState(t *testing.T) {
	h := newOutboxHarness(t, EventDecl{Name: "payment.recorded", History: true})
	rows := []OutboxImport{
		{EventID: "old-1", ProjectID: "p1", Topic: "payment.recorded", Payload: json.RawMessage(`{"id":1}`), RecordedAt: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Delivered: true},
		{EventID: "old-2", ProjectID: "p1", Topic: "payment.recorded", Payload: json.RawMessage(`{"id":2}`), RecordedAt: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)},
	}
	importAll := func() int {
		t.Helper()
		tx, err := h.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		n, err := ImportOutbox(h.ctx, tx, rows)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := importAll(); n != 2 {
		t.Fatalf("imported %d, want 2", n)
	}
	if n := importAll(); n != 0 {
		t.Fatalf("second import copied %d, want 0", n)
	}
	// Only the one that was still waiting is sent.
	if h.deliver() != 1 || h.sentIDs() != "old-2" {
		t.Fatalf("sent %q, want old-2 only", h.sentIDs())
	}
	page, _ := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "p1"})
	if historyIDs(page) != "old-1,old-2" || string(page.Events[0].Data) != `{"id":1}` {
		t.Fatalf("history after import = %q", historyIDs(page))
	}
	tx, _ := h.db.Begin()
	defer tx.Rollback()
	if _, err := ImportOutbox(h.ctx, tx, []OutboxImport{{EventID: "bad", Topic: "t", Payload: json.RawMessage(`{`)}}); err == nil {
		t.Fatal("an invalid payload was imported")
	}
}

// A restore brings the outbox back with the snapshot. Its project ids follow
// the app's tables, and what was still waiting is not announced again.
func TestOutboxAfterRestore(t *testing.T) {
	h := newOutboxHarness(t, EventDecl{Name: "payment.recorded", History: true})
	for _, id := range []string{"sent", "waiting"} {
		if err := h.record(id, true, func(e *OutboxEvent) { e.ProjectID = "old-project" }); err != nil {
			t.Fatal(err)
		}
	}
	h.fail = func(id string) error {
		if id == "payment:waiting" {
			return errors.New("offline")
		}
		return nil
	}
	h.deliver()
	if _, err := h.db.Exec(`UPDATE payments SET project_id = 'old-project'`); err != nil {
		t.Fatal(err)
	}
	rc := RestoreContext{ID: "restore-1", OldProjectID: "old-project", NewProjectID: "new-project"}
	if _, err := ApplyRestore(context.Background(), h.ctx, &metaTestApp{}, rc); err != nil {
		t.Fatal(err)
	}
	if h.status("payment:sent") != outboxDelivered || h.status("payment:waiting") != outboxCancelled {
		t.Fatalf("sent=%s waiting=%s", h.status("payment:sent"), h.status("payment:waiting"))
	}
	h.fail = func(string) error { t.Fatal("a restored outbox announced an event"); return nil }
	h.clock = h.clock.Add(time.Hour)
	h.deliver()
	page, _ := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "new-project"})
	if historyIDs(page) != "payment:sent" {
		t.Fatalf("history under the new project = %q", historyIDs(page))
	}
	if page, _ := OutboxHistory(h.ctx, EventHistoryRequest{Topic: "payment.recorded", ProjectID: "old-project"}); len(page.Events) != 0 {
		t.Fatalf("history still under the old project: %q", historyIDs(page))
	}
	// The same event added again under the new project is a repeat, not a conflict.
	if err := h.record("sent", true, func(e *OutboxEvent) { e.ProjectID = "new-project" }); err != nil {
		t.Fatalf("re-adding a restored event: %v", err)
	}
}

// The worker sends an event soon after its transaction commits.
func TestOutboxWorkerDeliversAfterCommit(t *testing.T) {
	h := newOutboxHarness(t)
	h.outbox.now = time.Now
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.outbox.start(ctx)
	h.outbox.start(ctx) // starting twice runs one worker
	if err := h.record("live", true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && h.sentIDs() == "" {
		time.Sleep(20 * time.Millisecond)
	}
	if h.sentIDs() != "payment:live" {
		t.Fatalf("worker sent %q within 5s, want payment:live", h.sentIDs())
	}
}

func TestOutboxNeedsADatabase(t *testing.T) {
	ctx := NewAppCtxForTest(nil, nil, nil, nil, nil)
	if ctx.EventOutbox() != nil {
		t.Fatal("an app without a database got an outbox")
	}
	var none *EventOutbox
	if err := none.Add(nil, OutboxEvent{}); !errors.Is(err, ErrOutboxUnavailable) {
		t.Fatalf("Add on a nil outbox: %v", err)
	}
	none.Flush()
	if _, err := OutboxHistory(ctx, EventHistoryRequest{Topic: "a.b", ProjectID: "p"}); !errors.Is(err, ErrEventHistoryUnsupported) {
		t.Fatalf("history without a database: %v", err)
	}
}

// Stats works before the worker's first pass and before any event exists.
func TestOutboxStatsBeforeFirstEvent(t *testing.T) {
	h := newOutboxHarness(t)
	stats, err := h.outbox.Stats(context.Background())
	if err != nil || stats.Pending != 0 || stats.Failed != 0 {
		t.Fatalf("stats=%+v err=%v", stats, err)
	}
}
