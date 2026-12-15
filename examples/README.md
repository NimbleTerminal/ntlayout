# ntlayout Examples

Standalone interactive Bubble Tea v2 and 3D demos for `nimbleterminal.dev/ntlayout`.
The examples live in a separate Go module (`nimbleterminal.dev/ntlayout/examples`)
so chart (`ntcharts/v2`), 3D (`nt3d`), image (`ntpicture`), and browser (`booba`)
dependencies stay outside `ntlayout`'s core dependency graph.

## Demos

- **`trading-dashboard`** (`task run-trading-dashboard`) — Multi-panel CSS Grid
  trading cockpit (`dashboard.ntlayout.json`) with live `ntcharts/v2` streamline
  charts, runtime `$sidebar` width cycling (`w`), collapsed box-drawing border
  style/merge toggles (`b`, `m`), and `< 88ch` responsive column collapse.
- **`nebula-editor-shell`** (`task run-nebula-editor-shell`) — Nebula Studio's
  responsive IDE shell chrome (`ntlayout/spec` + `ntlayout/term`), featuring a
  mouse-draggable `$right-pane` splitter (`[` / `]` / `r`), `repeat(2, 1fr)` A/B
  output comparison (`b`), collapsible parameter dock (`d`), and `< 76ch`
  single-pane collapse.
- **`stickers-parity`** (`task run-stickers-parity`) — Classic `76creates/stickers`
  3-row Flexbox ratio grid rebuilt on `ntlayout` + `round.ToGrid(step=1)` with
  live ratio presets (`p`) and collapsed Unicode junctions (`b`, `m`) showing zero
  1-cell seams across terminal resizes.
- **`wall-of-screens`** (`task run-wall-of-screens`) — Loads
  `trading-dashboard/dashboard.ntlayout.json` **unmodified**, solves the 2D CSS
  Grid, projects all 7 panels onto 3D `spatial.Cylinder`, `spatial.Plane`, and
  `spatial.Billboard` surfaces (`s`), rasterizes panel textures via `ntlayout/px`
  + `nttypeset`, and renders an interactive 3D control-room camera (`h`/`l`/`j`/`k`)
  via `nt3d` and `ntpicture` (Kitty graphics with half-block glyph fallback).

Pass `-once` to any demo (or `-out /tmp/wall.png` to `wall-of-screens`) for
deterministic headless snapshots:

```sh
task run-trading-dashboard -- -once -cols 120 -rows 32
task run-wall-of-screens -- -out /tmp/wall.png
```

## Browser WASM Site & Recording

```sh
task serve-wasm-site
# Open http://127.0.0.1:8000/web/

task serve-wasm-site-tinygo
# Build with TinyGo >= 0.45.0 (-target wasm -no-debug -gc=boehm) into dist/web-tiny/
# and serve at http://127.0.0.1:8000/

task record-demo
# Re-records examples/demo.tape -> docs/media/demo.gif via ntrecord (with Kitty graphics)
```
