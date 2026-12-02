# Imports: pulling existing data in from a connected service

An app can offer to import what a user already has in another service: a
notes app from Notion, a CRM from a mailing-list provider. The app writes one
function per service; the SDK supplies everything around it.

## What the app writes

**Manifest**

```yaml
requires:
  permissions: [platform.connections.execute]   # the import calls the connection
  integrations:
    - role: notion_source
      compatible_slugs: [notion]
provides:
  imports:
    - source: notion            # the connector's slug
      role: notion_source       # the connection to read
      label: Import pages from Notion
      description: Pages become notes. Images and comments are not imported.
  mcp_tools:
    - name: imports_list
    - name: import_start
    - name: import_status
  http_routes:
    - { method: GET,  prefix: /imports }
    - { method: POST, prefix: /imports/start }
    - { method: GET,  prefix: /imports/runs }
```

**Code**

```go
imports := sdk.NewImports(sdk.ImportSource{
    Source: "notion", Role: "notion_source", Run: importNotion,
})

func (a *App) MCPTools() []sdk.Tool    { return append(tools, imports.Tools()...) }
func (a *App) HTTPRoutes() []sdk.Route { return append(routes, imports.Routes(scope)...) }

func importNotion(ctx context.Context, run *sdk.ImportRun) error {
    var page struct{ Results []notionPage }
    if err := run.Call(ctx, "search", map[string]any{"page_size": 100}, &page); err != nil {
        return err                       // the import cannot go on
    }
    for _, p := range page.Results {
        hash := sdk.ImportHash(p.LastEdited)
        item, err := run.Lookup(p.ID, hash)
        if err != nil { return err }
        if !item.Changed { run.Unchanged(); continue }
        if run.Preview() { run.WouldWrite(item.LocalID != ""); continue }
        id, err := saveNote(run.App(), item.LocalID, p)   // create or update
        if err != nil { run.Failed(p.ID, p.Title, err); continue }
        if err := run.Record(nil, p.ID, id, hash); err != nil { return err }
    }
    return nil
}
```

## What the SDK does

| | |
|---|---|
| `run.Call` | Calls a connector tool on the bound connection. A 429 or 5xx is retried, waiting as long as `Retry-After` says (at most 60 s, 5 attempts). |
| `run.Lookup` / `run.Record` | A map from the service's id to the app's record and a hash. An item already imported and unchanged is skipped; a changed one is updated in place. Running an import twice changes nothing. |
| `run.Cursor` / `run.SetCursor` | A value the source saves for the next run, kept only when the run succeeds. |
| `run.Skipped` / `run.Failed` | One item that is not imported, with the reason. The run goes on. The first 50 of each are listed in the result. |
| `run.Preview` | The run counts and writes nothing. |
| Tools and routes | `imports_list`, `import_start`, `import_status`, and `/imports`, `/imports/start`, `/imports/runs`: the same in every app. |

Rules that hold for every import:

- It reads the service and writes the app. It never writes to the service.
- One run per source and project at a time; a second start gets `ErrImportRunning`.
- Each project has its own id map and cursor.
- A run interrupted by a restart is reported as failed; starting it again continues from the id map.
- The 20 most recent runs per source and project are kept.

## Tables

The SDK creates three tables in the app's database: `_apteva_import_items`
(the id map), `_apteva_import_runs` and `_apteva_import_cursors`.

## Testing an importer

`imports.SetCaller` replaces the connector with a function, so an app's test
can feed its importer recorded answers without a platform.
