# Event outbox

An app saves a record and then tells the platform about it. If the app stops
between those two steps, the event is lost: the platform cannot replay what it
never received. The outbox closes that gap. The app adds the event in the same
database transaction as the record, and the SDK delivers it afterwards.

```go
tx, err := ctx.AppDB().BeginTx(c, nil)
// ... write the payment ...
err = ctx.EventOutbox().Add(tx, sdk.OutboxEvent{
    ProjectID: projectID,
    EventID:   "payment:" + payment.UUID,
    Topic:     "payment.recorded",
    Data:      payload,
    OrderKey:  payment.UUID, // optional
})
err = tx.Commit()
```

The app writes no outbox table, no worker and no delivery code. It needs a
database (`db:` in the manifest); `EventOutbox()` is nil without one.

## What Add guarantees

- The event is sent only if the transaction commits.
- Adding the same `EventID` with the same content again does nothing, so a
  retried transaction is safe.
- The same `EventID` with a different project, topic or payload returns
  `ErrOutboxEventConflict`.
- A payload over `OutboxMaxPayloadBytes` returns `ErrOutboxPayloadTooLarge`.
  The platform would refuse it, so it never enters the outbox.
- `Add` never opens a transaction of its own.

**Choose event ids that are never reused.** Build them from a UUID stored on
the record, not from a row number: a row number can be handed out again.

## Delivery

The SDK runs one delivery worker per app. It looks for new events when `Add`
is called, a few more times in the two seconds after (the transaction may not
have committed yet), and every 30 seconds.

- Delivery is at least once. Consumers deduplicate on the event id.
- A delivery the platform cannot take right now is retried with a growing
  wait, from 2 seconds up to 10 minutes. Other events keep flowing.
- A delivery the platform refuses for good (a bad request, a project the
  install may not publish to, an id already used for other content) is marked
  failed and not retried. It shows in health.
- **Order.** Events that share an `OrderKey` are delivered in the order they
  were added; one that is still waiting holds back the later ones. Use the id
  of the record the events are about. Events with no key, or different keys,
  are delivered independently and can overtake each other.

`/health` gains an `outbox` object while anything is waiting or failed:
`pending`, `oldest_pending_seconds`, `failed`, `rows`, `payload_bytes`.

## What is kept, and for how long

The outbox is bounded by default.

| Rows | Kept |
|---|---|
| Waiting to be delivered | until delivered |
| Delivered, ordinary topic | 7 days, to recognise a repeat |
| Delivered, topic marked `history: true` | 90 days and at most 50,000 per topic |
| Refused or cancelled | 30 days |

Change these in code with the optional `EventOutboxConfigurer` interface:

```go
func (a *App) EventOutboxOptions() sdk.OutboxOptions {
    return sdk.OutboxOptions{
        DeliveredRetention: 3 * 24 * time.Hour,
        History: map[string]sdk.OutboxHistoryLimit{
            "payment.recorded": {MaxAge: 365 * 24 * time.Hour, MaxRows: 200000},
            "contract.signed":  {Forever: true},
        },
    }
}
```

`Forever` is the only way to keep a topic without limit, and it has to be set
per topic. An event costs about 500 bytes plus indexes, so 1,000 events a day
kept forever is roughly 350 MB a year. Deleting rows stops the file growing; it
does not shrink it.

`Forget(ctx, eventIDs...)` removes events by id, for when the record they
describe is deleted and its data must not remain in history.

## History from the outbox

For a topic marked `history: true`, an app that does not implement
`EventHistory` gets it for free: the SDK answers history requests from the
outbox, with the ids and payloads the events were published with.

That history reaches back only as far as the outbox does. An app that also has
older records implements `EventHistory` itself and calls
`sdk.OutboxHistory(ctx, req)` for the part the outbox covers. An app whose
events can be rebuilt from its own tables can do that for all of them and let
the outbox prune early.

## Restore

A restore puts the app's database back from a snapshot, outbox included. The
SDK then moves the outbox's rows to the new project, like the app's own
tables, and cancels events that were still waiting when the snapshot was
taken. A restored copy does not announce them again.

## Moving an existing outbox

`sdk.ImportOutbox(ctx, tx, events)` copies an app's own outbox rows into the
SDK outbox with the same ids and delivery state. An id already present is
skipped, so the import can run more than once. Run it in the migration that
retires the app's table.

## Tests

`SetPublisher` replaces delivery, and `DeliverPending` runs one delivery pass:

```go
outbox := ctx.EventOutbox()
outbox.SetPublisher(func(_ context.Context, project, id, topic string, data json.RawMessage) error {
    sent = append(sent, id)
    return nil
})
// ... run the code under test ...
outbox.DeliverPending(context.Background())
```
