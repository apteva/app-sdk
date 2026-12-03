# Panels that can open any installation

A dashboard panel gets these props:

| Prop | |
|---|---|
| `appName` | the app's name |
| `installId` | the installation the panel is showing |
| `projectId` | the project in view |
| `apiBase` | the path every request of the panel should start with |

`apiBase` is `/api/apps/<name>` for an app's default installation and
`/api/apps/<name>/_install/<id>` for any other, a private installation
included.

## Why

A path built from the app's name (`/api/apps/llm/models`) resolves to the
app's default installation in the project. A panel that builds its own paths
therefore always shows the default one, whichever installation was opened. A
private installation is never the default, so such a panel cannot show it at
all, and would quietly show and change the ordinary installation instead.

## What to do

Use `apiBase` for every request:

```tsx
export default function LLMPanel({ apiBase, projectId }: NativePanelProps) {
  const url = (path: string) => `${apiBase}${path}?project_id=${encodeURIComponent(projectId)}`;
  …
}
```

and declare it in the manifest:

```yaml
provides:
  ui_panels:
    - slot: project.page
      label: Models
      entry: /ui/LLMPanel.mjs
      install_scoped: true
```

The dashboard's Private apps page offers "Open" only for panels that declare
`install_scoped`. An older dashboard passes no `apiBase`; keep a fallback:

```tsx
const base = apiBase || `/api/apps/${appName}`;
```
