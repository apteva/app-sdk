# Widget heights

A dashboard widget has a width (`supported_sizes`, in quarters of the canvas)
and, optionally, a height in canvas rows. Together they let widgets of
different shapes pack into a mosaic: two short tiles stack beside a tall one,
and a small widget moves up into a gap instead of starting a new line.

Heights are optional. A widget that declares none behaves as before: it is as
tall as its content.

```yaml
provides:
  ui_components:
    - name: revenue
      entry: /ui/RevenueWidget.mjs
      slots: [dashboard.home]
      supported_sizes: [quarter, half, full]
      default_size: quarter
      supported_rows: [1, 2]
      default_rows: 1
```

| Field | Meaning |
| --- | --- |
| `supported_rows` | Heights the widget is designed for: `1` (short), `2` (medium), `3` (tall). Omit to allow all three. |
| `default_rows` | Height a new instance starts at. Omit and it fits its content. Must be in `supported_rows` when that is set. |

One row is 160 px on the web dashboard, with a 16 px gap between rows, so two
rows are 336 px and three are 512 px. Treat these as the host's numbers, not a
contract: size your content to the space you are given.

## What the widget receives

- `widgetSize`: the width, as before.
- `widgetRows`: `1`, `2` or `3` when the operator (or `default_rows`) set a
  height. Absent when the widget fits its content.

## Writing a widget that works at a fixed height

- Fill the space: make the root `height: 100%` and let one inner region
  scroll. The host clips and scrolls the cell if the widget does not, but an
  inner scroll region keeps the header in view.
- At one row, show one number and one small graphic. Leave out filters,
  tables and secondary figures.
- Keep the last data on a failed refresh. A fixed tile that turns into an
  error message is worse than a slightly stale number.
- Do not rely on a height you did not declare. An operator can still choose
  "Auto", which removes the height.

## Who can set a height

The operator, in Edit layout (Auto, S, M, L). An agent, through `widget_add`
and `widget_configure` with `rows` (`0` clears it). A saved height the widget
no longer supports falls back to fitting the content.

## Compatibility

`supported_rows` and `default_rows` need an Apteva release built on the SDK
version that introduces them: an older server parses manifests strictly and
refuses an app that declares them. Saved layouts with a height are harmless
to an older dashboard, which ignores the field.
