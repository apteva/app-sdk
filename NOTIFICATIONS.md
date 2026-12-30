# App notifications

User notifications reuse `provides.publishes` and the existing app event bus.
Adding `notification` to an event makes that event available under dashboard
Settings → General → Notifications, and from the installed app's Settings tab.
Existing apps and event subscribers remain compatible. An event without this
metadata does not generate user notifications.

```yaml
provides:
  publishes:
    - name: task.assigned
      description: A task was assigned to a person.
      notification:
        id: task-assigned
        name: Task assigned to me
        description: Work assigned to you in this project.
        audience: recipients
        recipients_field: assignee_user_id
        title: "Assigned to you: {title}"
        body: "Due: {due_date}"
        link: "?task_id={task_id}"
        group_by: task_id
        defaults: {in_app: true, tab: true, desktop: false, mobile: false}
        filters:
          - {field: task_id, label: Task ID}
          - field: creator_user_id
            label: Created by
            options:
              - {value: "$me", label: Me}
```

## Event delivery

Publish with the same authenticated app event API:

```go
err := ctx.EventBusAPI().PublishAppEvent(projectID, eventID, "task.assigned", map[string]any{
    "task_id": task.ID,
    "title": task.Title,
    "assignee_user_id": platformUserID,
    "creator_user_id": creatorPlatformUserID,
    "due_date": task.DueDate,
})
```

Use a stable `eventID` for retries. The server acknowledges only after storing
agent/app deliveries and user notifications in the same transaction. Duplicate
IDs with the same topic/project/payload are idempotent; conflicting reuse fails.
A producer needing delivery guarantees should store an outgoing event with its
business transaction and retry this acknowledged API. `ctx.EmitWithProject`
continues to work, but is a best-effort, fire-and-forget producer.

## Audiences and authorization

- `audience: recipients` requires `recipients_field` pointing to one platform
  user ID or an array of platform user IDs. IDs can be JSON numbers or strings.
- `audience: project` means authorized project members/admins with a matching
  subscription. For unscoped global events, only the install owner/admins qualify.
- Use recipients for private resources. A project-wide declaration deliberately
  makes its notification text visible to project subscribers. The server cannot
  infer an app's internal resource ACL or translate its local account IDs.
- The server intersects recipients with current installation/project access at
  creation, inbox access and push delivery. Apps cannot bypass that restriction.
- Sidecar tokens and delegated app identities cannot manage a platform user's
  personal preferences. Use the Web SDK from the user's platform session.
- The producer remains responsible for enforcing its resource access rules.

## Stable types, templates, filters and defaults

Notification IDs are stable within an installation. Do not rename them on each
release. Defaults are snapshotted when a type first becomes available to a user
in a scope; subsequent reads/events do not overwrite saved preferences.
Desktop and mobile defaults must be false. The user enables those channels in
both personal delivery preferences and the desired notification subscription.

Templates interpolate scalar payload fields using `{field}` or `{nested.field}`.
They are plain text. Link templates are app-relative query strings; the server
escapes substituted values and sets the app installation and project itself.
`group_by` names a payload field. The bell groups matching entries and acknowledges
only the event IDs displayed when clicked, preserving newer arrivals.

Each filter is an exact match on a declared payload field. An empty options list
accepts a resource ID; an options list limits allowed values. `$me` resolves to
the authenticated platform user's ID. Multiple filters are ANDed. No executable
expressions or arbitrary payload fields are accepted.

Each user subscription has an installation, project, notification type, channels,
filters and a key. The empty key is the broad type rule. Named keys identify
resource follows. Matching enabled rules combine their delivery channels.
A matching disabled resource rule suppresses the event even if a broad rule
matches. Disabling the broad rule stops broad delivery; explicitly followed
resources remain followed. Personal channel preferences pause all such rules.
Reset removes a rule: the broad rule returns to app defaults; a resource rule
returns to broad-rule behavior. Unsubscribe instead persists an explicit opt-out.

## App UI controls

`@apteva/web-sdk` exposes `client.notifications`:

- `sources(projectId, installId)` lists declarations and effective subscriptions.
- `subscribe(rule)` saves a broad rule or named resource follow.
- `unsubscribe(rule)` saves an explicit opt-out; `reset(rule)` removes an override.
- `preferences()` / `setPreferences(channels)` manage personal delivery switches.
- `list(before?)`, `get(id)`, `markRead(id)`, `dismiss(id)` access the durable inbox.
- `stream(callback)` sends authoritative snapshots, including cross-device read
  state. Reconnect restores the latest snapshot without a process-local cursor.
- `settingsURL(installId)` links to the shared settings UI, scoped to the client
  project and installation. Apps may use this instead of building their own form.

App events still wake agents and feed other apps through their existing
subscriptions. Personal notifications do not create an agent thought.

## Delivery surfaces

In-app bell, tab title, desktop popup, and mobile push are separate channels.
Desktop alerts require browser permission and an open dashboard. Phone delivery
requires a registered device, OS permission, and a configured Push relay.
Push payloads contain the notification ID, project ID and opaque instance reference;
notification text stays on the originating server by default. A user may enable
`Show notification previews` through `GET`/`PUT /api/notifications/previews`
(`mobile_preview`: `hidden` or `content`). With explicit opt-in, Server forwards
the already-rendered title and body to the relay/provider for the phone banner.
This setting is independent of delivery channels and is rechecked on retries.
The relay bounds the preview and does not persist it in delivery history. Native clients fetch
`GET /api/notifications/{id}` with their own authenticated session before opening it.

Deployment order: release this SDK, update the server/dashboard, release adopted
apps with the SDK containing these declarations, then update the Push relay and
native clients. Go consumers need the new SDK release for runtime manifest
serialization; merely adding YAML while keeping an older runtime SDK can drop the
new metadata. No registry or remote deployment is performed by a local build.

## Ask for a decision in Inbox

Use `SystemAPI().Ask` for a text question or a short list of choices. Use
`AskCard` when you need fields. Both require `platform.owner.ask` and work
even when the project has no agents. Apteva delivers the question to Inbox
and the bell. Publishing another notification for the same question would
duplicate it.

```go
system := appCtx.SystemAPI()
question, err := system.AskCard(ctx, "contact-"+contactID, "Where should I send the summary?", sdk.MessageCard{
    Type: "form", Title: "Choose a recipient",
    Fields: []sdk.CardField{
        {Key: "email", Type: "email", Label: "Email address", Required: true},
    },
    Actions: []sdk.CardAction{
        {ID: "save", Label: "Use this address"},
        {ID: "decline", Label: "Skip"},
    },
})
if err != nil {
    return err
}
// Store question.ID with the contact and retrieve the answer with
// system.Result(ctx, question.ID) when the owner responds.
```

Reuse the same key and payload on retry. Inspect the reply’s `Choice` for the
action ID and `Data["values"]` for the submitted fields. The reserved
`decline` action submits no values. `WithDelivery(sdk.SystemDelivery{Notify: true})`
uses the existing answer event and requires event subscription permission.
Deduplicate by event ID. A proposal can produce several messages with the
same parent. Dismiss and reopen send `notice` events, and submitting an
action sends one `reply`. Use `Result` to read the private history and
check `Action` before processing the answer. Only a native approval can
authorize a protected tool call. The card never invokes a tool or app
endpoint. An agent acting on the reply uses its own authorized MCP tools.

Use `form`, `confirmation` or `proposal` with 1–8 actions and up to 12
`text`, `textarea` or `email` fields. Use unique keys and action IDs.
For an optional preview, set `Component` to the name of a component
declared by the same installation in `provides.ui_components` for
`chat.message_attachment`. The host passes `requestId` when the user opens
the preview. Check access to the underlying record in your app. Keep the
question usable without the preview. Apteva renders and validates the actions.
