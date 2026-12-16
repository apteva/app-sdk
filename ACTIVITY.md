# Project activity from AppBus

Publish the business event once through AppBus. On a Server that supports
activity mappings, the installed manifest selects which fields are visible
to authorized project observers. Existing subscriptions, notifications
and event history can use the same event.

## Declare a mapping

```yaml
schema: apteva-app/v1
name: sample
version: 1.0.0
provides:
  activity_view: pipeline
  publishes:
    - name: step.changed
      activity:
        contract: workflow
        version: 1
        when: {visibility: project}
        action_field: to_state
        actions: {running: step_started, completed: step_completed}
        fields: {workflow_id: process_id, run_id: run_id, step_id: step_id, agent_id: executor.agent_id}
        snapshot: {revision: revision, title: public_title, completed: percent, total: 100}
```

With this mapping, a project-visible event with `to_state: completed`
produces `workflow.step_completed` and updates the installation's card.
A private event or an unmapped state produces no activity. In tests, use
`manifest.Provides.ProjectActivity(manifest.Name, topic, data)` to check
the result for a JSON payload before installing the app.

Publish with the actual project ID. Use the existing AppBus delivery
mechanism, such as `app.EventOutbox().Add(tx, event)` for transactional
delivery. Keep the event ID stable across retries. A successful publish
acknowledges the business event even if its activity projection is invalid.

| Key | Meaning |
| --- | --- |
| `contract`, `version` | One supported contract at version 1 per exact AppBus topic. Wildcards and dynamic topics cannot define an activity mapping. |
| `action` | Fixed action, such as `replied`. Omit for a snapshot-only mapping. |
| `action_field`, `actions` | Alternative to a fixed action. Map selected payload values to known actions. Unlisted values are ignored. |
| `when` | Optional equality conditions. All must match. Use quoted string values for numbers and booleans. Missing fields fail closed. |
| `fields` | Keys name allowed contract outputs. Values are paths inside the AppBus data object. Use plain names or nested names such as `executor.agent_id`. No scripting, templates, array indexing or arbitrary object copying. |
| `snapshot` | Optional resulting public card state. Requires an explicit `provides.activity_view`. |
| `activity_view` | One presentation per installation. Choose `activity`, `pipeline`, `conversation`, `progress`, `tasks`, `files`, `publication` or [`automation`](docs/automation.md). |

### Contract reference

Use the action suffix in the manifest. Server generates the full event type, for example `workflow.step_completed`. Each mapping can also select an optional `trace_id`.

| Contract | Actions | Field names |
| --- | --- | --- |
| `collaboration` | sent, received, replied, handoff, failed | `sender_agent_id`, `recipient_agent_id`, `correlation_id` |
| `conversation` | inbound, routed, outbound, escalated, closed | `conversation_id`, `agent_id`, optional `previous_agent_id` |
| `workflow` | started, blocked, completed, failed, cancelled, step_started, step_blocked, step_completed, step_failed | `workflow_id`, `run_id`, `step_id` for step actions, optional `agent_id` |
| `mission` | created, assigned, started, progress, blocked, completed, failed, cancelled | `mission_id`, optional `task_id` and `agent_id` |
| `task` | created, assigned, started, blocked, completed, failed, cancelled, reopened | `task_id` and `agent_id` for assignment. Agent optional otherwise. |
| `external` | started, completed, failed | `service`, `request_id`, optional `status_code` |
| `custom.<manifest-name>.<name>` | App-defined lowercase action | `object_id`, optional `agent_id` |
| `snapshot` | Server generates `snapshot.updated` | Only a snapshot mapping is required. |

IDs must be opaque. String identifiers use `^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,127}$`. Numeric object IDs are supported. Each referenced agent must be a user-kind agent in the same project. Do not use a human user ID, helper, remote peer ID or unrelated agent as a substitute. Omit optional agent references if no eligible agent exists. Collaboration requires two distinct agents.

## Snapshots and visibility

Keep a single current snapshot per project and installation. Use a
persisted, increasing positive integer revision, including after restarts.
Map `title` and optionally `items` to project-visible labels of up to 100
bytes each, with at most six items. The counts `completed` and `total`
can be integer constants or paths. To remove the snapshot, map `clear`
to a boolean field and send true with a newer revision.

Use opaque identifiers and public labels only. Exclude message text,
credentials, tool arguments, URLs and personal information. A notification
recipient list does not restrict who can see the activity. Use `when`
to exclude private records. Use trace IDs for correlation only.

## Read activity

Readers need a compatible Server and permission to observe telemetry
(`platform.telemetry.observe` for apps). For a specific project, call
`app.WithProject(projectID).ActivityAPI()` and use `Providers(ctx)` for
discovery and `Snapshots(ctx)` for the current state. A remote consumer
can create a reader with `sdk.NewActivityReader(serverURL, token, projectID)`.

Use the existing [telemetry client](TELEMETRY.md) for history and live updates.
Pass the query to `QueryTelemetry` or as the `Query` of a `TelemetryWatch`
for `WatchTelemetry`. Decode each event with `event.ActivityMetadata()`.

```go
query := sdk.TelemetryQuery{
    ProjectID: projectID,
    Activity: true,
    Events: []string{"workflow.step_started", "workflow.step_completed"},
}
```
