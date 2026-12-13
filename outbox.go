package sdk

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Event outbox.
//
// An app saves a record and then tells the platform about it. If the app
// stops between those two steps, the event is lost, and the platform cannot
// replay what it never received. The outbox closes that gap: the app adds the
// event in the same database transaction as the record, and the SDK delivers
// it afterwards, with retries.
//
//	tx, _ := ctx.AppDB().BeginTx(c, nil)
//	// ... write the payment ...
//	err := ctx.EventOutbox().Add(tx, sdk.OutboxEvent{
//		ProjectID: projectID,
//		EventID:   "payment:" + paymentUUID,
//		Topic:     "payment.recorded",
//		Data:      payload,
//	})
//	tx.Commit()
//
// The event is sent only if the transaction commits. Delivery is at least
// once; consumers deduplicate on the event id.
//
// Storage is bounded. A delivered event is kept for a short time and then
// removed. Events of a topic marked `history: true` are kept longer so the
// SDK can answer history requests from them, up to a limit per topic. Nothing
// is kept forever unless the app asks for that by name.

const outboxTable = "_apteva_outbox"

const (
	// OutboxMaxPayloadBytes is the largest event payload Add accepts. The
	// platform refuses a published event above 256 KiB including its
	// envelope, and a row it will never accept must not enter the outbox.
	OutboxMaxPayloadBytes = 200 << 10
	// OutboxMaxEventIDLength matches the platform's limit on event ids.
	OutboxMaxEventIDLength = 160

	outboxBatchSize       = 50
	outboxSweepInterval   = 30 * time.Second
	outboxPruneInterval   = time.Hour
	outboxPruneBatch      = 2000
	outboxPruneRounds     = 10
	outboxBackoffBase     = 2 * time.Second
	outboxBackoffCap      = 10 * time.Minute
	outboxFailedRetention = 30 * 24 * time.Hour

	outboxPending   = "pending"
	outboxDelivered = "delivered"
	outboxFailed    = "failed"
	outboxCancelled = "cancelled"
)

// Defaults for how long the outbox keeps rows.
const (
	// OutboxDefaultDeliveredRetention is how long a delivered event of an
	// ordinary topic stays, so that adding the same event again is still
	// recognised as a repeat.
	OutboxDefaultDeliveredRetention = 7 * 24 * time.Hour
	// OutboxDefaultHistoryMaxAge and OutboxDefaultHistoryMaxRows bound a
	// history topic that sets no limit of its own.
	OutboxDefaultHistoryMaxAge  = 90 * 24 * time.Hour
	OutboxDefaultHistoryMaxRows = 50000
)

var (
	// ErrOutboxEventConflict means the event id was already added with a
	// different project, topic or payload. An event id names one event.
	ErrOutboxEventConflict = errors.New("outbox: event_id was already used with different content")
	// ErrOutboxPayloadTooLarge means the payload is over OutboxMaxPayloadBytes.
	ErrOutboxPayloadTooLarge = errors.New("outbox: event payload is too large")
	// ErrOutboxUnavailable means the app has no database to keep an outbox in.
	ErrOutboxUnavailable = errors.New("outbox: the app has no database")
)

// OutboxEvent is one event to deliver.
type OutboxEvent struct {
	ProjectID string
	// EventID is required and names this event for good: adding it again
	// with the same content does nothing, and with different content fails.
	// Build it from something that is never reused, such as a UUID stored on
	// the record. A row number can be handed out again after a restore.
	EventID string
	Topic   string
	// Data is encoded as JSON once, when the event is added, and sent as
	// stored.
	Data any
	// RecordedAt is when the event happened. Zero means now.
	RecordedAt time.Time
	// OrderKey is optional. Events that share a key are delivered in the
	// order they were added: one that is still waiting holds back the later
	// ones. Use the id of the record the events are about. Events with no
	// key, or with different keys, are delivered independently.
	OrderKey string
}

// OutboxHistoryLimit bounds how much of one history topic the outbox keeps.
type OutboxHistoryLimit struct {
	// MaxAge removes delivered events older than this. Zero means the default.
	MaxAge time.Duration
	// MaxRows keeps at most this many delivered events, newest first. Zero
	// means the default.
	MaxRows int
	// Forever keeps every event of the topic. The table then grows without
	// bound, so this has to be asked for by name.
	Forever bool
}

// OutboxOptions tunes what the outbox keeps. The zero value uses the defaults.
type OutboxOptions struct {
	// DeliveredRetention is how long a delivered event of an ordinary topic
	// stays. Zero means OutboxDefaultDeliveredRetention.
	DeliveredRetention time.Duration
	// History sets a limit per history topic. A history topic without an
	// entry gets OutboxDefaultHistoryMaxAge and OutboxDefaultHistoryMaxRows.
	History map[string]OutboxHistoryLimit
}

// EventOutboxConfigurer is an optional App interface for changing what the
// outbox keeps.
type EventOutboxConfigurer interface {
	EventOutboxOptions() OutboxOptions
}

// OutboxStats describes the outbox for health reporting.
type OutboxStats struct {
	// Pending is the number of events not delivered yet, and OldestPending
	// how long the oldest of them has waited.
	Pending       int64         `json:"pending"`
	OldestPending time.Duration `json:"-"`
	// OldestPendingSeconds is OldestPending for JSON readers.
	OldestPendingSeconds int64 `json:"oldest_pending_seconds"`
	// Failed is the number of events the platform refused for good.
	Failed int64 `json:"failed"`
	// Rows and PayloadBytes size the whole table. They are measured during
	// pruning, so they can be up to an hour old.
	Rows         int64 `json:"rows"`
	PayloadBytes int64 `json:"payload_bytes"`
}

// OutboxPublisher delivers one stored event to the platform.
type OutboxPublisher func(ctx context.Context, projectID, eventID, topic string, data json.RawMessage) error

// EventOutbox is an app's outbox. Get it from AppCtx.EventOutbox.
type EventOutbox struct {
	ctx *AppCtx

	mu            sync.Mutex
	options       OutboxOptions
	historyTopics map[string]bool
	publisher     OutboxPublisher
	schemaFor     uint64 // database generation the schema was last ensured for
	schemaReady   bool

	wake    chan struct{}
	started atomic.Bool

	cachedRows  atomic.Int64
	cachedBytes atomic.Int64

	now func() time.Time
}

// outboxes holds one outbox per app database. An AppCtx is copied when it is
// scoped to a project, and every copy must reach the same outbox and worker.
var outboxes sync.Map // *sql.DB -> *EventOutbox

// EventOutbox returns the app's event outbox, or nil when the app has no
// database.
func (c *AppCtx) EventOutbox() *EventOutbox {
	if c == nil || c.db == nil {
		return nil
	}
	if existing, ok := outboxes.Load(c.db); ok {
		return existing.(*EventOutbox)
	}
	created := &EventOutbox{ctx: c, wake: make(chan struct{}, 1), historyTopics: map[string]bool{}, now: time.Now}
	if c.manifest != nil {
		for _, event := range c.manifest.Provides.Publishes {
			if event.History && !event.Dynamic {
				created.historyTopics[event.Name] = true
			}
		}
	}
	actual, _ := outboxes.LoadOrStore(c.db, created)
	return actual.(*EventOutbox)
}

func outboxSchema() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS ` + outboxTable + ` (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			event_id TEXT NOT NULL UNIQUE,
			project_id TEXT NOT NULL DEFAULT '',
			topic TEXT NOT NULL,
			payload TEXT NOT NULL,
			payload_hash TEXT NOT NULL,
			order_key TEXT NOT NULL DEFAULT '',
			recorded_at INTEGER NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			next_attempt_at INTEGER NOT NULL DEFAULT 0,
			delivered_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS ` + outboxTable + `_due ON ` + outboxTable + ` (status, next_attempt_at, seq)`,
		`CREATE INDEX IF NOT EXISTS ` + outboxTable + `_history ON ` + outboxTable + ` (topic, project_id, recorded_at, event_id)`,
		`CREATE INDEX IF NOT EXISTS ` + outboxTable + `_order ON ` + outboxTable + ` (order_key, status, seq) WHERE order_key <> ''`,
	}
}

type outboxExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// ensureSchema creates the table once per database. It runs on whatever is
// passed in: the app's transaction during Add, so that it never waits for a
// second connection, or the database itself at startup. Only a creation made
// outside a transaction is remembered: one made inside the app's transaction
// disappears if that transaction rolls back.
func (o *EventOutbox) ensureSchema(ctx context.Context, on outboxExecer) error {
	generation := o.ctx.AppDBGeneration()
	o.mu.Lock()
	ready := o.schemaReady && o.schemaFor == generation
	o.mu.Unlock()
	if ready {
		return nil
	}
	for _, statement := range outboxSchema() {
		if _, err := on.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("outbox: create table: %w", err)
		}
	}
	if _, inTransaction := on.(*sql.Tx); !inTransaction {
		o.mu.Lock()
		o.schemaReady, o.schemaFor = true, generation
		o.mu.Unlock()
	}
	return nil
}

func outboxPayload(data any) (string, error) {
	if data == nil {
		return "null", nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("outbox: encode event data: %w", err)
	}
	return string(raw), nil
}

// outboxHash covers the topic and payload. The project is compared on its own
// column, because a restore rewrites it.
func outboxHash(topic, payload string) string {
	sum := sha256.Sum256([]byte(topic + "\x00" + payload))
	return hex.EncodeToString(sum[:])
}

// To correlate a durable event with an MCP invocation, capture ActivityTrace(ctx)
// at the original call, include the nonempty value in the stored event data,
// and map it with activity.fields.trace_id in the manifest. The delivery
// worker's own context is unrelated to the invocation.
//
// Add stores an event in the app's transaction. The event is delivered only
// if tx commits, and not at all if it rolls back. Add never opens a
// transaction of its own.
//
// Adding the same event id with the same content again does nothing, so a
// retried transaction is safe. The same id with different content returns
// ErrOutboxEventConflict.
func (o *EventOutbox) Add(tx *sql.Tx, event OutboxEvent) error {
	if o == nil {
		return ErrOutboxUnavailable
	}
	if tx == nil {
		return errors.New("outbox: Add needs the app's transaction")
	}
	event.EventID = strings.TrimSpace(event.EventID)
	event.Topic = strings.TrimSpace(event.Topic)
	if event.EventID == "" || len(event.EventID) > OutboxMaxEventIDLength || strings.ContainsAny(event.EventID, "\r\n\x00") {
		return fmt.Errorf("outbox: event_id is required, at most %d characters, with no line breaks", OutboxMaxEventIDLength)
	}
	if event.Topic == "" || strings.HasSuffix(event.Topic, "*") {
		return errors.New("outbox: topic is required and must be an exact name")
	}
	payload, err := outboxPayload(event.Data)
	if err != nil {
		return err
	}
	if len(payload) > OutboxMaxPayloadBytes {
		return fmt.Errorf("%w: %d bytes, limit %d", ErrOutboxPayloadTooLarge, len(payload), OutboxMaxPayloadBytes)
	}
	ctx := context.Background()
	if err := o.ensureSchema(ctx, tx); err != nil {
		return err
	}
	now := o.now().UTC()
	recorded := event.RecordedAt
	if recorded.IsZero() {
		recorded = now
	}
	hash := outboxHash(event.Topic, payload)
	result, err := tx.ExecContext(ctx, `INSERT INTO `+outboxTable+`
		(event_id, project_id, topic, payload, payload_hash, order_key, recorded_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(event_id) DO NOTHING`,
		event.EventID, event.ProjectID, event.Topic, payload, hash, strings.TrimSpace(event.OrderKey), recorded.UTC().UnixNano(), now.UnixNano())
	if err != nil {
		return fmt.Errorf("outbox: store event: %w", err)
	}
	if inserted, _ := result.RowsAffected(); inserted == 0 {
		var existing, existingProject string
		if err := tx.QueryRowContext(ctx, `SELECT payload_hash, project_id FROM `+outboxTable+` WHERE event_id = ?`, event.EventID).Scan(&existing, &existingProject); err != nil {
			return fmt.Errorf("outbox: read existing event: %w", err)
		}
		if existing != hash || existingProject != event.ProjectID {
			return fmt.Errorf("%w: %s", ErrOutboxEventConflict, event.EventID)
		}
		return nil
	}
	o.Flush()
	return nil
}

// Flush asks the delivery worker to look for new events now. Add calls it;
// the worker checks again a few times shortly afterwards, because the
// transaction that added the event may not have committed yet. Calling Flush
// after a commit is optional and only shortens the wait.
func (o *EventOutbox) Flush() {
	if o == nil {
		return
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// SetPublisher replaces how events are delivered. Tests use it to capture
// events; apps normally leave the default, which publishes to the platform.
func (o *EventOutbox) SetPublisher(publisher OutboxPublisher) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.publisher = publisher
	o.mu.Unlock()
}

func (o *EventOutbox) configure(options OutboxOptions) {
	o.mu.Lock()
	o.options = options
	o.mu.Unlock()
}

func (o *EventOutbox) publish(ctx context.Context, projectID, eventID, topic string, data json.RawMessage) error {
	o.mu.Lock()
	publisher := o.publisher
	o.mu.Unlock()
	if publisher != nil {
		return publisher(ctx, projectID, eventID, topic, data)
	}
	bus := o.ctx.EventBusAPI()
	if bus == nil {
		return errors.New("outbox: the platform client cannot publish events")
	}
	return bus.PublishAppEvent(projectID, eventID, topic, data)
}

// outboxPermanent reports whether the platform refused the event in a way
// that sending it again cannot fix: a bad request, a project the install may
// not publish to, an id already used for something else, or a payload that is
// too large. Anything else, including an unreachable platform, is retried.
func outboxPermanent(err error) bool {
	var httpErr *platformHTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	switch httpErr.status {
	case 400, 403, 404, 409, 413, 422:
		return true
	}
	return false
}

func outboxBackoff(attempts int) time.Duration {
	delay := outboxBackoffBase
	for i := 1; i < attempts && delay < outboxBackoffCap; i++ {
		delay *= 2
	}
	if delay > outboxBackoffCap {
		delay = outboxBackoffCap
	}
	// Spread retries so many rows do not all come due in the same instant.
	return time.Duration(float64(delay) * (0.8 + 0.4*rand.Float64()))
}

type outboxRow struct {
	seq       int64
	eventID   string
	projectID string
	topic     string
	payload   string
	attempts  int
}

// DeliverPending sends every event that is due and returns how many the
// platform accepted. The worker calls it; tests and tools may call it
// directly. Events that share an order key go out in the order they were
// added, and one that is still waiting holds back the later ones.
func (o *EventOutbox) DeliverPending(ctx context.Context) (int, error) {
	if o == nil {
		return 0, ErrOutboxUnavailable
	}
	db := o.ctx.AppDB()
	if db == nil {
		return 0, ErrOutboxUnavailable
	}
	if err := o.ensureSchema(ctx, db); err != nil {
		return 0, err
	}
	delivered := 0
	for ctx.Err() == nil {
		rows, err := o.dueRows(ctx)
		if err != nil {
			return delivered, err
		}
		if len(rows) == 0 {
			return delivered, nil
		}
		for _, row := range rows {
			if ctx.Err() != nil {
				return delivered, ctx.Err()
			}
			err := o.publish(ctx, row.projectID, row.eventID, row.topic, json.RawMessage(row.payload))
			now := o.now().UTC().UnixNano()
			switch {
			case err == nil:
				_, err = db.ExecContext(ctx, `UPDATE `+outboxTable+` SET status = ?, delivered_at = ?, attempts = attempts + 1, last_error = '' WHERE seq = ? AND status = ?`,
					outboxDelivered, now, row.seq, outboxPending)
				if err != nil {
					return delivered, fmt.Errorf("outbox: record delivery: %w", err)
				}
				delivered++
			case outboxPermanent(err):
				if _, updateErr := db.ExecContext(ctx, `UPDATE `+outboxTable+` SET status = ?, attempts = attempts + 1, last_error = ? WHERE seq = ? AND status = ?`,
					outboxFailed, outboxErrorText(err), row.seq, outboxPending); updateErr != nil {
					return delivered, fmt.Errorf("outbox: record failure: %w", updateErr)
				}
				if o.ctx.logger != nil {
					o.ctx.logger.Warn("outbox event refused for good", "event_id", row.eventID, "topic", row.topic, "error", outboxErrorText(err))
				}
			default:
				next := o.now().UTC().Add(outboxBackoff(row.attempts + 1)).UnixNano()
				if _, updateErr := db.ExecContext(ctx, `UPDATE `+outboxTable+` SET attempts = attempts + 1, last_error = ?, next_attempt_at = ? WHERE seq = ? AND status = ?`,
					outboxErrorText(err), next, row.seq, outboxPending); updateErr != nil {
					return delivered, fmt.Errorf("outbox: record retry: %w", updateErr)
				}
				var httpErr *platformHTTPError
				if !errors.As(err, &httpErr) {
					// The platform could not be reached at all. Trying the
					// rest of the batch would only fail the same way.
					return delivered, nil
				}
			}
		}
	}
	return delivered, ctx.Err()
}

func outboxErrorText(err error) string {
	text := err.Error()
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

func (o *EventOutbox) dueRows(ctx context.Context) ([]outboxRow, error) {
	// Read on the writer pool: a row added a moment ago must be visible.
	rows, err := o.ctx.AppDB().QueryContext(ctx, `SELECT o.seq, o.event_id, o.project_id, o.topic, o.payload, o.attempts
		FROM `+outboxTable+` o
		WHERE o.status = ? AND o.next_attempt_at <= ?
		  AND NOT EXISTS (
			SELECT 1 FROM `+outboxTable+` earlier
			WHERE o.order_key <> '' AND earlier.order_key = o.order_key AND earlier.status = ? AND earlier.seq < o.seq)
		ORDER BY o.seq LIMIT ?`, outboxPending, o.now().UTC().UnixNano(), outboxPending, outboxBatchSize)
	if err != nil {
		return nil, fmt.Errorf("outbox: read pending events: %w", err)
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var row outboxRow
		if err := rows.Scan(&row.seq, &row.eventID, &row.projectID, &row.topic, &row.payload, &row.attempts); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// start runs the delivery worker until ctx ends. It is started once by the
// SDK; the app declares nothing for it.
func (o *EventOutbox) start(ctx context.Context) {
	if o == nil || !o.started.CompareAndSwap(false, true) {
		return
	}
	go o.run(ctx)
}

func (o *EventOutbox) run(ctx context.Context) {
	logFailure := func(what string, err error) {
		if err != nil && ctx.Err() == nil && o.ctx.logger != nil {
			o.ctx.logger.Warn("outbox "+what+" failed", "error", err.Error())
		}
	}
	deliver := func() {
		_, err := o.DeliverPending(ctx)
		logFailure("delivery", err)
	}
	prune := func() {
		logFailure("pruning", o.Prune(ctx))
	}
	deliver()
	prune()
	sweep := time.NewTicker(outboxSweepInterval)
	defer sweep.Stop()
	pruneTick := time.NewTicker(outboxPruneInterval)
	defer pruneTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-o.wake:
			// The hint comes from inside the app's transaction. Look now and
			// a few more times shortly after, so the event goes out soon
			// after the commit without waiting for the next sweep.
			for _, wait := range []time.Duration{0, 100 * time.Millisecond, 400 * time.Millisecond, 1500 * time.Millisecond} {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
				deliver()
			}
		case <-sweep.C:
			deliver()
		case <-pruneTick.C:
			prune()
		}
	}
}

func (o *EventOutbox) historyLimit(topic string) OutboxHistoryLimit {
	o.mu.Lock()
	limit := o.options.History[topic]
	o.mu.Unlock()
	if limit.MaxAge <= 0 {
		limit.MaxAge = OutboxDefaultHistoryMaxAge
	}
	if limit.MaxRows <= 0 {
		limit.MaxRows = OutboxDefaultHistoryMaxRows
	}
	return limit
}

func (o *EventOutbox) deleteBatched(ctx context.Context, where string, args ...any) error {
	db := o.ctx.AppDB()
	for round := 0; round < outboxPruneRounds && ctx.Err() == nil; round++ {
		// Small batches keep each write short: the app writes to the same
		// database and must not wait behind a long delete.
		result, err := db.ExecContext(ctx, `DELETE FROM `+outboxTable+` WHERE seq IN (SELECT seq FROM `+outboxTable+` WHERE `+where+` LIMIT `+strconv.Itoa(outboxPruneBatch)+`)`, args...)
		if err != nil {
			return fmt.Errorf("outbox: prune: %w", err)
		}
		if removed, _ := result.RowsAffected(); removed < outboxPruneBatch {
			return nil
		}
	}
	return ctx.Err()
}

// Prune removes what the outbox no longer needs: delivered events of
// ordinary topics past the retention time, refused and cancelled events after
// 30 days, and history-topic events beyond their topic's limit. Events still
// waiting to be delivered are never removed. The worker runs it hourly.
func (o *EventOutbox) Prune(ctx context.Context) error {
	if o == nil {
		return ErrOutboxUnavailable
	}
	db := o.ctx.AppDB()
	if db == nil {
		return ErrOutboxUnavailable
	}
	if err := o.ensureSchema(ctx, db); err != nil {
		return err
	}
	o.mu.Lock()
	retention := o.options.DeliveredRetention
	topics := make([]string, 0, len(o.historyTopics))
	for topic := range o.historyTopics {
		topics = append(topics, topic)
	}
	o.mu.Unlock()
	if retention <= 0 {
		retention = OutboxDefaultDeliveredRetention
	}
	now := o.now().UTC()

	// Ordinary topics: delivered rows only serve to recognise a repeat.
	notHistory := ""
	args := []any{outboxDelivered, now.Add(-retention).UnixNano()}
	if len(topics) > 0 {
		notHistory = ` AND topic NOT IN (?` + strings.Repeat(",?", len(topics)-1) + `)`
		for _, topic := range topics {
			args = append(args, topic)
		}
	}
	if err := o.deleteBatched(ctx, `status = ? AND delivered_at < ?`+notHistory, args...); err != nil {
		return err
	}
	if err := o.deleteBatched(ctx, `status IN (?, ?) AND created_at < ?`, outboxFailed, outboxCancelled, now.Add(-outboxFailedRetention).UnixNano()); err != nil {
		return err
	}
	for _, topic := range topics {
		limit := o.historyLimit(topic)
		if limit.Forever {
			continue
		}
		if err := o.deleteBatched(ctx, `status = ? AND topic = ? AND recorded_at < ?`, outboxDelivered, topic, now.Add(-limit.MaxAge).UnixNano()); err != nil {
			return err
		}
		var cutoff sql.NullInt64
		err := db.QueryRowContext(ctx, `SELECT seq FROM `+outboxTable+` WHERE status = ? AND topic = ? ORDER BY seq DESC LIMIT 1 OFFSET ?`,
			outboxDelivered, topic, limit.MaxRows).Scan(&cutoff)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("outbox: prune: %w", err)
		}
		if cutoff.Valid {
			if err := o.deleteBatched(ctx, `status = ? AND topic = ? AND seq <= ?`, outboxDelivered, topic, cutoff.Int64); err != nil {
				return err
			}
		}
	}
	var rows, bytes int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(LENGTH(payload)), 0) FROM `+outboxTable).Scan(&rows, &bytes); err != nil {
		return fmt.Errorf("outbox: measure: %w", err)
	}
	o.cachedRows.Store(rows)
	o.cachedBytes.Store(bytes)
	return nil
}

// Stats reports what is waiting and how big the outbox is.
func (o *EventOutbox) Stats(ctx context.Context) (OutboxStats, error) {
	var stats OutboxStats
	if o == nil {
		return stats, ErrOutboxUnavailable
	}
	// Before the worker's first pass or the first committed event the table
	// does not exist yet; create it rather than fail.
	if writer := o.ctx.AppDB(); writer != nil {
		if err := o.ensureSchema(ctx, writer); err != nil {
			return stats, err
		}
	}
	db := o.ctx.AppReadDB()
	if db == nil {
		return stats, ErrOutboxUnavailable
	}
	var oldest sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(created_at) FROM `+outboxTable+` WHERE status = ?`, outboxPending).Scan(&stats.Pending, &oldest)
	if err != nil {
		return stats, fmt.Errorf("outbox: stats: %w", err)
	}
	if oldest.Valid && stats.Pending > 0 {
		stats.OldestPending = o.now().UTC().Sub(time.Unix(0, oldest.Int64))
		if stats.OldestPending < 0 {
			stats.OldestPending = 0
		}
		stats.OldestPendingSeconds = int64(stats.OldestPending / time.Second)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+outboxTable+` WHERE status = ?`, outboxFailed).Scan(&stats.Failed); err != nil {
		return stats, fmt.Errorf("outbox: stats: %w", err)
	}
	stats.Rows, stats.PayloadBytes = o.cachedRows.Load(), o.cachedBytes.Load()
	return stats, nil
}

// Forget removes events by id, for when the record they describe is deleted
// and its data must not stay behind in history. An event still waiting to be
// delivered is left alone. It returns how many were removed.
func (o *EventOutbox) Forget(ctx context.Context, eventIDs ...string) (int64, error) {
	if o == nil {
		return 0, ErrOutboxUnavailable
	}
	db := o.ctx.AppDB()
	if db == nil {
		return 0, ErrOutboxUnavailable
	}
	if err := o.ensureSchema(ctx, db); err != nil {
		return 0, err
	}
	var removed int64
	for start := 0; start < len(eventIDs); start += 500 {
		end := start + 500
		if end > len(eventIDs) {
			end = len(eventIDs)
		}
		chunk := eventIDs[start:end]
		args := make([]any, 0, len(chunk)+1)
		args = append(args, outboxPending)
		for _, id := range chunk {
			args = append(args, id)
		}
		result, err := db.ExecContext(ctx, `DELETE FROM `+outboxTable+` WHERE status <> ? AND event_id IN (?`+strings.Repeat(",?", len(chunk)-1)+`)`, args...)
		if err != nil {
			return removed, fmt.Errorf("outbox: forget: %w", err)
		}
		n, _ := result.RowsAffected()
		removed += n
	}
	return removed, nil
}

func outboxCursor(recordedAt int64, eventID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(recordedAt, 10) + ":" + eventID))
}

func parseOutboxCursor(cursor string) (int64, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", errors.New("outbox: invalid history cursor")
	}
	at, id, found := strings.Cut(string(raw), ":")
	recordedAt, err := strconv.ParseInt(at, 10, 64)
	if !found || err != nil {
		return 0, "", errors.New("outbox: invalid history cursor")
	}
	return recordedAt, id, nil
}

// OutboxHistory answers a history request from the events the outbox holds.
// The SDK uses it by itself for a topic marked `history: true` when the app
// does not implement EventHistory. An app that does can call it for the part
// of its history the outbox covers and rebuild older records itself.
//
// Events come back oldest first with the ids and payloads they were
// published with. Events the platform refused, or that a restore cancelled,
// are left out. What the outbox has pruned is gone from here too.
func OutboxHistory(ctx *AppCtx, req EventHistoryRequest) (EventHistoryPage, error) {
	page := EventHistoryPage{Events: []HistoricalEvent{}}
	outbox := ctx.EventOutbox()
	if outbox == nil {
		return page, ErrEventHistoryUnsupported
	}
	db := ctx.AppReadDB()
	limit := req.Limit
	if limit <= 0 || limit > EventHistoryMaxLimit {
		limit = EventHistoryMaxLimit
	}
	where := `topic = ? AND project_id = ? AND status IN (?, ?)`
	args := []any{req.Topic, req.ProjectID, outboxPending, outboxDelivered}
	if !req.Since.IsZero() {
		where += ` AND recorded_at >= ?`
		args = append(args, req.Since.UTC().UnixNano())
	}
	if !req.Until.IsZero() {
		where += ` AND recorded_at < ?`
		args = append(args, req.Until.UTC().UnixNano())
	}
	if req.Cursor != "" {
		at, id, err := parseOutboxCursor(req.Cursor)
		if err != nil {
			return page, err
		}
		where += ` AND (recorded_at > ? OR (recorded_at = ? AND event_id > ?))`
		args = append(args, at, at, id)
	}
	args = append(args, limit+1)
	rows, err := db.QueryContext(context.Background(), `SELECT event_id, topic, recorded_at, payload FROM `+outboxTable+` WHERE `+where+` ORDER BY recorded_at, event_id LIMIT ?`, args...)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return page, nil
		}
		return page, fmt.Errorf("outbox: read history: %w", err)
	}
	defer rows.Close()
	var lastAt int64
	for rows.Next() {
		var event HistoricalEvent
		var recordedAt int64
		var payload string
		if err := rows.Scan(&event.EventID, &event.Topic, &recordedAt, &payload); err != nil {
			return page, err
		}
		if len(page.Events) == limit {
			page.NextCursor = outboxCursor(lastAt, page.Events[limit-1].EventID)
			break
		}
		event.RecordedAt = time.Unix(0, recordedAt).UTC()
		event.Data = json.RawMessage(payload)
		page.Events = append(page.Events, event)
		lastAt = recordedAt
	}
	return page, rows.Err()
}

// outboxHistorySource answers history requests from the outbox for an app
// that marks topics `history: true` and does not implement EventHistory.
type outboxHistorySource struct{}

func (outboxHistorySource) EventHistory(ctx *AppCtx, req EventHistoryRequest) (EventHistoryPage, error) {
	if ctx == nil || ctx.manifest == nil || !ctx.manifest.SupportsHistory(req.Topic) {
		return EventHistoryPage{}, ErrEventHistoryUnsupported
	}
	return OutboxHistory(ctx, req)
}

// OutboxImport is one event from an app's own outbox table.
type OutboxImport struct {
	EventID    string
	ProjectID  string
	Topic      string
	Payload    json.RawMessage
	RecordedAt time.Time
	OrderKey   string
	// Delivered says the platform already accepted the event. It is then
	// kept for history and repeat detection and never sent again.
	Delivered bool
}

// ImportOutbox copies events from an app's own outbox table into the SDK
// outbox, keeping their ids and whether they were delivered. An id that is
// already present is skipped, so running the import again changes nothing.
// It returns how many events were copied. Run it in the migration that
// retires the app's own table.
func ImportOutbox(ctx *AppCtx, tx *sql.Tx, events []OutboxImport) (int, error) {
	outbox := ctx.EventOutbox()
	if outbox == nil {
		return 0, ErrOutboxUnavailable
	}
	if tx == nil {
		return 0, errors.New("outbox: ImportOutbox needs a transaction")
	}
	background := context.Background()
	if err := outbox.ensureSchema(background, tx); err != nil {
		return 0, err
	}
	now := outbox.now().UTC().UnixNano()
	copied := 0
	for _, event := range events {
		if strings.TrimSpace(event.EventID) == "" || strings.TrimSpace(event.Topic) == "" {
			return copied, errors.New("outbox: imported events need an event_id and a topic")
		}
		payload := string(event.Payload)
		if payload == "" {
			payload = "null"
		}
		if !json.Valid([]byte(payload)) {
			return copied, fmt.Errorf("outbox: imported event %s has an invalid payload", event.EventID)
		}
		recorded := event.RecordedAt
		if recorded.IsZero() {
			recorded = time.Unix(0, now)
		}
		status, deliveredAt := outboxPending, int64(0)
		if event.Delivered {
			status, deliveredAt = outboxDelivered, now
		}
		result, err := tx.ExecContext(background, `INSERT INTO `+outboxTable+`
			(event_id, project_id, topic, payload, payload_hash, order_key, recorded_at, status, delivered_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(event_id) DO NOTHING`,
			strings.TrimSpace(event.EventID), event.ProjectID, strings.TrimSpace(event.Topic), payload,
			outboxHash(strings.TrimSpace(event.Topic), payload), strings.TrimSpace(event.OrderKey),
			recorded.UTC().UnixNano(), status, deliveredAt, now)
		if err != nil {
			return copied, fmt.Errorf("outbox: import %s: %w", event.EventID, err)
		}
		if n, _ := result.RowsAffected(); n > 0 {
			copied++
		}
	}
	outbox.Flush()
	return copied, nil
}

// outboxAfterRestore runs inside the restore transaction. A restore puts the
// database back from a snapshot, outbox included, and then rewrites project
// ids in the app's own tables. The outbox needs the same rewrite so history
// is found under the new project. Events that were still waiting when the
// snapshot was taken are cancelled: they describe the installation the
// snapshot came from, and a restored copy must not announce them again.
func outboxAfterRestore(ctx context.Context, tx *sql.Tx, rc RestoreContext) error {
	var present int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, outboxTable).Scan(&present); err != nil {
		return err
	}
	if present == 0 {
		return nil
	}
	if rc.OldProjectID != "" && rc.OldProjectID != rc.NewProjectID {
		if _, err := tx.ExecContext(ctx, `UPDATE `+outboxTable+` SET project_id = ? WHERE project_id = ?`, rc.NewProjectID, rc.OldProjectID); err != nil {
			return fmt.Errorf("restore outbox project: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE `+outboxTable+` SET status = ?, last_error = 'cancelled by restore' WHERE status = ?`, outboxCancelled, outboxPending); err != nil {
		return fmt.Errorf("restore outbox: %w", err)
	}
	return nil
}
