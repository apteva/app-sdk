# Automation overviews

An app can describe enabled automations through its existing summary export.
The app owns the inventory and the host renders it using local icons.
Use a Server and SDK that support `activity_view: automation` before installing
this manifest. Older strict summary decoders reject the optional field.
Keep unrelated summary exports unchanged.

## Producer declaration

```yaml
schema: apteva-app/v1
name: rules
version: 1.0.0
provides:
  activity_view: automation
  http_routes:
    - prefix: /exports/
  exports:
    - id: overview
      contract: apteva.summary/v1
      label: Enabled rules
      endpoint: /exports/overview
      changes_on: [rule.changed, run.started, run.finished]
  publishes:
    - name: rule.changed
    - name: run.started
      activity:
        contract: workflow
        version: 1
        action: started
        fields: {workflow_id: rule_id, run_id: run_id}
    - name: step.started
      activity:
        contract: workflow
        version: 1
        action: step_started
        fields: {workflow_id: rule_id, run_id: run_id, step_id: step_id}
    - name: run.finished
      activity:
        contract: workflow
        version: 1
        action_field: status
        actions: {completed: completed, failed: failed, cancelled: cancelled}
        fields: {workflow_id: rule_id, run_id: run_id}
```

Register an authenticated [AppExportRoute](../CONTRIBUTIONS.md#export-handlers)
and apply project and user authorization before computing the count or rows.
Use the sole summary export or designate `overview` when declaring several.
An unavailable or denied overview is different from zero enabled automations.

## Example response

```json
{
  "contract": "apteva.summary/v1",
  "sections": [{
    "id": "overview",
    "label": "Rules",
    "metrics": [{"id":"enabled","label":"Enabled","value":2}]
  }],
  "automation": {
    "enabled": 2,
    "rows": [
      {
        "id": "42", "name": "Booking reminders", "trigger": "event",
        "steps": [
          {"id":"find","app":"calendar"},
          {"id":"choose","kind":"branch"},
          {"id":"send","connection_id":7}
        ],
        "running": true, "run_id": "187", "current_step": "send"
      },
      {
        "id": "43", "name": "Archive records", "trigger": "manual",
        "steps": [{"id":"read","app":"tables"},{"id":"archive","app":"storage"}]
      }
    ]
  }
}
```

- Return `sdk.SummaryExport` with `Automation: &sdk.AutomationOverview{...}`.
  Keep `sections` as an array for consumers that show ordinary metrics.
  Emit `{"enabled":0,"rows":[]}` when nothing is enabled.
- `enabled` counts all enabled records in scope, including those never run.
  Return a stable ordered subset of up to 200 rows with up to 200 steps each
  within the existing 1 MiB export limit. Return the currently executing step
  in that subset when specifying `current_step`.
- Row IDs match `workflow_id`. Step IDs are unique within each row. IDs are
  strings matching the [activity contract](../ACTIVITY.md). A running row
  includes `run_id` and may include `current_step`. For concurrent runs select
  one consistently and use its actual version. Match live updates by project,
  installation, workflow ID and run ID. A late completion of another run must
  leave the displayed run alone.
- `trigger` and step `kind` are semantic tokens. A step can specify an app
  slug or a positive connection ID. Use a kind such as `http` for a step
  without a visible target. Resolve references only in the viewer's authorized
  inventory. Fall back to the kind or a generic icon if unavailable. These
  references confer no access. Avoid exposing hidden app identities.
- Keep source, arguments, URLs, credentials, outputs and raw errors out of
  the overview. A step list describes the definition. Use actual step events
  to animate branches and retries.
- Publish existing business events through AppBus and map their fields as
  above. Refresh on initial load, reconnect and declared `changes_on` topics.
  Include inventory changes such as disabling, deletion and version changes.
  The workflow actions in [ACTIVITY.md](../ACTIVITY.md) also support step
  completion and failure. Map cancellation only when the run has stopped.
