# Phase 0 Notes: Existing Layout Code, Reference Engines, and CSS Specs

<!--
Copyright (c) 2026 Neomantra Corp. All rights reserved.
SPDX-License-Identifier: MIT
-->

This document records the Phase 0 survey conducted before designing `ntlayout`'s
declarative spec and Go types.

---

## 1. Nebula's Layout Reality (`nebula` & `ntnodegraph`)

Neither `nebula` (`../nebula`) nor `ntnodegraph` (`../ntnodegraph`) currently has
a standalone CSS Grid / Flexbox layout engine. Layout across Nebula falls into
three distinct layers:

### 1.1 Nebula Studio Shell Chrome (`../nebula/studio/studio.go`, `../nebula/studio/params_dock.go`)

`studio.Model` implements a responsive two-pane IDE shell in terminal cells using
hand-rolled integer math:

- **Top bar + body (`bodyHeight`, lines 1296–1301)**:
  - Row `0`: full-width studio pill bar (`renderStudioTopBar`, `1` row).
  - Rows `1..rows-1`: main workspace body (`max(6, rows-1)`).
- **Responsive viewport collapse & split modes (`paneWidths`, lines 1303–1332)**:
  - Supports 3 modes: `LayoutSplit`, `LayoutGraphFull`, `LayoutOutputFull`.
  - **Breakpoint**: when `cols < 76`, `LayoutSplit` collapses to a single full-width
    pane (`editor` when graph-focused, `viewer` when output-focused).
  - **Split tracks**: `leftW` (`editor`) + `1` col vertical divider (`│` / `┃` when
    dragging) + `rightW` (`viewer`).
  - Default `rightW = max(32, min(58, cols*2/5))` (`minmax(32ch, min(58ch, 40%))`).
  - Interactive mouse splitter drag sets `customRightCols`, clamped to
    `[28, cols-44]` (preserving at least `43` cols for `editor` + `1` col divider).
- **Right viewer pane vertical stack (`rightPaneLayout`, lines 1353–1394)**:
  - `1` row header (`renderViewerHeader`, focus pill + A/B compare status).
  - Flexible scrollable output viewport (`contentRows`, minimum `6` rows), which
    itself can split horizontally in **A/B compare mode** into two equal columns
    with a gap.
  - Optional docked `ntimgui` parameter inspector (`paramsDock`, `dockRows`
    clamped so `contentRows >= 6`).
  - Optional `3`-row live telemetry block (`node metrics / schedule`).
- **Kitty graphics placement requirement (`applyPaneGeometry` & `syncSurfacePicGeometry`, lines 1334–1437)**:
  - Both `editor.Model` and `studio.Model.surfacePic` (`ntpicture.Picture`) emit
    Kitty graphics placements that require **both** cell dimensions
    (`SetSize(cols, rows)`) **and** absolute terminal screen cell coordinates
    (`SetScreenOffset(col, row)`), plus `SetVisible(false)` when collapsed to `0`
    width/height, and capping Kitty Unicode placeholder width at `297` cells.
  - Cell overlays (`../nebula/overlay.go`: `CellOverlay`, `CompositeCellOverlay`)
    composite HUD text onto ANSI/Kitty grids via `ntvideo.OverlayCells` without
    corrupting `U+10EEEE` Kitty placeholder cells.

**Gate check**: Every feature of Nebula Studio's shell chrome (fixed `1row`
bars, `1ch` divider, `1fr` + clamped track widths, `$right-pane` variable updated
on splitter drag, nested vertical flex/grid with `min-height: 6row` output area,
A/B `repeat(2, 1fr)` split, and `< 76ch` viewport breakpoint) is **100%
expressible in CSS Grid Level 1 + Flexbox Level 1 + `ntlayout` breakpoints**.

### 1.2 `ntnodegraph/editor` Canvas vs. Chrome (`../ntnodegraph/editor/`)

- **Infinite DAG canvas (`editor/scene.go`, `editor/render_grid.go`, `editor/render_vector.go`)**:
  Continuous pan/zoom 2D world plane (`Camera{PanX, PanY, Zoom}`) with Sugiyama
  layered topological placement (`AutoLayout`) and cubic Bezier / orthogonal
  wire routing. Per design agreement with Evan, the infinite DAG canvas stays
  graph-specific and outside `ntlayout`.
- **Editor chrome & drawers (`editor/model.go`, `editor/panels.go`)**:
  1-row header, optional collapsible right-hand inspector drawer, modal node
  palette / quick-connect overlays, and 1-row footer — standard Flex/Grid chrome.

### 1.3 Multi-Surface App Composition in Nebula Graphs (`../nebula/nodes/`)

Today, a Nebula graph terminates in a single surface sink (`surface/ntcharts@1`,
`surface/nthtml@1`, `surface/image@1`, `surface/nt3d@1`, `surface/video@1`,
`surface/tty@1`). Notably, these nodes already expose cold sizing inlets
(`columns`, `rows`, `width`, `max_rows`) and emit `tty` ANSI strings and/or
`frame<rgba8>` rasters — making them ready-made slot children for a Nebula
`surface/layout@1` composition node powered by `ntlayout`.

---

## 2. Other Layout Code Across NimbleTerminal Repositories

| Repository | Key Paths | What Exists Today & Relevance to `ntlayout` |
| --- | --- | --- |
| **`lipgloss` v2** | `../lipgloss/canvas.go`, `../lipgloss/layer.go`, `../lipgloss/borders.go` | `lipgloss.Canvas` wraps `ultraviolet.ScreenBuffer` (`ansi.GraphemeWidth`), implementing `uv.Screen` (`CellAt`, `SetCell`, `Compose`, `Render() string`). `lipgloss.Layer` wraps styled strings (`uv.NewStyledString.Draw(scr, area)`) with `(x, y, z)` positioning and hit-testing. Ideal cell-compositing foundation for `ntlayout/term` (paired with Kitty-placeholder-safe cell handling). |
| **`ntcanvas`** | `../ntcanvas/canvas.go`, `../ntcanvas/grapheme_grid.go`, `../ntcanvas/styled_grid.go` | Cell-coordinate `Surface` interface (`Bounds() image.Rectangle`, `Render(image.Rectangle) string`), `GraphemeGrid`, `StyledRuneGrid`, and pan/clip `Model` with optional `bubblezone` markers. |
| **`ntcharts`** | `../ntcharts/canvas/canvas.go`, `../ntcharts/spec/spec.go`, `../ntcharts/examples/ohlc-volume/main.go` | Charts render into explicit `(width, height)` cell canvases (`spec.Spec{Width, Height}`). Multi-series combo examples stack canvases manually; there is no multi-chart dashboard grid or `76creates/stickers` dependency anywhere in NT repos today. |
| **`nttypeset`** | `../nttypeset/engine.go`, `../nttypeset/document.go`, `../nttypeset/layout.go`, `../nttypeset/sections.go`, `../nttypeset/raster.go` | Pure-Go HarfBuzz (`go-text/typesetting/shaping`) shaper + incremental paragraph/block layout in integer layout pixels (`Engine.Layout(doc, width, opts)`). Computes `Layout.Bounds() []image.Rectangle`, `Layout.Extent()`, `Layout.ExtentX()` (unwrapped max-content width when `Chop: true`), link hit rects (`Layout.Links`), and scaled RGBA rasters (`Layout.Raster(ctx, View, RasterOptions)`). Note: `nttypeset.Margin` defaults to `50` layout px around pages (`BlockFormat` customizes per-block spacing/padding), and `operation.baseline` is currently package-private. |
| **`nthtml`** | `../nthtml/document/{layout.go,blocks.go,flex.go,grid.go,floats.go}` | Contains an embedded integer-pixel HTML/CSS layout pass over its internal DOM (`maxGridTracks = 16`, column-only grid tracks without `grid-template-areas` or row templates, single-pass flex shrink without iterative freeze loop, inline `int` rounding during layout). |
| **`ntbrowser`** | `../ntbrowser/app/{app.go,chrome.go,viewport.go}` | Bubble Tea browser shell stacking 1-row address/status lines (`chromeLine` via `x/ansi.Truncate` + `StringWidth`) around an `nthtml.Model` (`ntpicture.Picture` Kitty/glyph band viewer), deriving CSS pixel width from `pictureCols() * cellWidth / deviceScale()`. |
| **`booba` / `go-booba`** | `../booba/internal/sipclient/client.go`, `../booba/cmd/wasm-build/` | Terminal PTY/SIP transport and `ntwebterm` WASM host forwarding `SIGWINCH` / `(cols, rows)` resize frames and Kitty graphics/keyboard escapes. |
| **`nt3d`** | `../nt3d/scene.go`, `../nt3d/shapes.go`, `../nt3d/geometry.go`, `../nt3d/math/{mat4.go,vec3.go,affine.go}` | Right-handed 3D scene graph (`NodeID uint64`, Z-up convention in shape builders, CCW outward winding). `nt3dmath.Mat4` is column-major `[16]float32`; `Scene.SetTransform` requires finite, invertible, orientation-preserving affine matrices (`Determinant3() > 0`). Supports UV-mapped triangle quads (`UV` `(0,0)` top-left to `(1,1)` bottom-right), `Geometry.Billboard`, and BVH ray picking (`pick.go`). |
| **`ntimgui`** | `../ntimgui/layout.go`, `../ntimgui/panel.go` | Immediate-mode cursor stack (`PushLayout`, `FlowVertical`, `FlowHorizontal`, `SameLine`, `AllocateRect`) for compact widget controls inside an already-allocated panel rectangle (such as Studio's `paramsDock`). Complementary to `ntlayout`: `ntlayout` places panels; `ntimgui` populates immediate-mode controls inside a panel. |
| **`gloss`** | `../gloss/cmd/gloss/` | Terminal document/media CLI viewer orchestrating `nttypeset`, `nthtml`, and `ntvideo` views with 1-row status chrome. |

---

## 3. Reference Layout Engines & Go Ecosystem Check

### 3.1 Taffy (`DioxusLabs/taffy`, Rust, MIT) — Primary Architectural Reference

Taffy implements CSS Block, Flexbox, and CSS Grid in a single surface-agnostic
engine. Key design elements we adopt directly in Go:

1. **Trait-separated tree (`TraversePartialTree` / `LayoutPartialTree` / `RoundTree`)**:
   Container layout algorithms (`compute_flexbox_layout`, `compute_grid_layout`,
   `compute_block_layout`) only inspect a container's own `Style` and immediate
   `Children(id)`, dispatching child sizing through `compute_child_layout` (which
   consults the per-node cache or calls `MeasureFunc` on leaf nodes).
2. **`AvailableSpace` + `Size[Option[float32]]` measure contract**:
   `MeasureFunc(knownDimensions Size[Option[float32]], availableSpace Size[AvailableSpace]) Size[float32]`
   cleanly unifies extrinsic constraints (`knownDimensions` when fixed/stretched)
   and intrinsic sizing probes (`MinContent`, `MaxContent`, `Definite(w)`).
3. **9-slot sizing cache + 1 final-layout slot (`internal/cache`)**:
   During Grid track sizing and Flex line wrapping, a child may be probed
   repeatedly under `(MinContent, MaxContent)`, `(MaxContent, MaxContent)`, and
   `(Definite(w), Auto)`. Taffy partitions cache entries into 1 `PerformLayout`
   slot plus 9 `ComputeSize` slots indexed by `(knownW?, knownH?, availW, availH)`,
   turning exponential nested Flex/Grid probes into linear passes with zero heap
   allocation.
4. **Separate cumulative rounding pass (`round_layout`)**:
   Taffy stores `unrounded_layout` separately from final `layout`. Rounding walks
   down from the root tracking cumulative unrounded `(absX, absY)` and computes
   each rounded box size as `round(absX + unroundedW) - round(absX)`, guaranteeing
   adjacent tracks and items share exact integer boundaries without 1-cell gaps
   or overlaps, while preserving `unrounded_layout` for future incremental passes.

### 3.2 Yoga (`facebook/yoga`, C++, MIT) & Go Ports (`kjk/flex`, `76creates/stickers`)

- **Yoga & `kjk/flex`**: Yoga implements **CSS Flexbox only** — it has no CSS
  Grid, no `fr` tracks, no `minmax()`, and no `grid-template-areas`. `kjk/flex`
  is an unmaintained manual C-to-Go port of an older Yoga snapshot, also lacking
  CSS Grid, modern `gap`, and CSS aspect-ratio interactions. **Not usable.**
- **`76creates/stickers` (`flexbox`)**: Ratio-based `Row` / `Cell` terminal
  helper coupled directly to `lipgloss` strings (`NewFlexBox`, `AddRows`,
  `NewRow`, `NewCell(ratioX, ratioY)`). Cannot express 2D CSS Grid areas,
  intrinsic `min-content`/`max-content` tracks, nested mixed Flex/Grid, or
  non-terminal surfaces, and does not route solved `tea.WindowSizeMsg` dimensions
  to child Bubble Tea models.

**Conclusion**: Build `ntlayout`'s solver natively in pure, zero-dependency Go
modeled on Taffy's tree/cache/rounding architecture, validated against headless
Chrome conformance fixtures.

---

## 4. W3C CSS Specifications Implemented in v1

1. **CSS Grid Layout Module Level 1** (<https://www.w3.org/TR/css-grid-1/>)
   - **§7 Defining the Grid**:
     - §7.2 Explicit Track Sizing: `grid-template-columns`, `grid-template-rows`,
       `<track-size>`, `minmax(min, max)`, `fit-content(limit)`, `<flex>` (`fr`).
     - §7.2.2–7.2.3 Repeating Rows and Columns: `repeat(N, ...)`,
       `repeat(auto-fill, ...)`, `repeat(auto-fit, ...)` (collapsing empty
       `auto-fit` tracks to `0` after placement).
     - §7.3 Named Areas: `grid-template-areas` rectangularity validation and
       §7.3.2 implicit `<area>-start` / `<area>-end` named lines.
     - §7.6 Implicit Grid: `grid-auto-columns`, `grid-auto-rows`, `grid-auto-flow`
       (`row`, `column`, `row dense`, `column dense`).
   - **§8 Placing Grid Items**:
     - §8.1–8.3 Line-based placement (`grid-row`, `grid-column`, `grid-area`:
       positive/negative 1-based lines, named lines, `span N`).
     - §8.5 Grid Item Placement Algorithm (definite row+col, definite single
       axis, auto-positioned items with sparse cursor vs. `dense` backtrack).
   - **§9 Absolute Positioning**: Grid container / grid area as containing block
     for `position: absolute` children (`inset` + alignment).
   - **§10 Alignment and Spacing**: `auto` margins (§10.2), `justify-items` /
     `justify-self` (§10.3), `align-items` / `align-self` (§10.4),
     `justify-content` / `align-content` (§10.5), ` baseline` (§10.6), `row-gap` /
     `column-gap` (§10.1).
   - **§11 Grid Sizing**:
     - §11.1 Grid Sizing Algorithm (column sizing → row sizing → re-resolve
       if column sizes depended on block size).
     - §11.4 Initialize Track Sizes.
     - §11.5 Resolve Intrinsic Track Sizes (`min-content`, `max-content`, `auto`,
       `fit-content`, ordered by span count `1..N`).
     - §11.6 Maximize Tracks.
     - §11.7 Expand Flexible Tracks (`fr` distribution & *"find the size of an `fr`"*).
     - §11.8 Stretch `auto` Tracks.

2. **CSS Flexible Box Layout Module Level 1** (<https://www.w3.org/TR/css-flexbox-1/>)
   - **§4 Flex Items**: §4.1 `position: absolute` children, §4.5 Automatic
     Minimum Size of Flex Items (`min-width: auto` / `min-height: auto` content
     suggestion clamped by specified/transferred size, `0` when `overflow != visible`),
     §5.4 `order` sorting (stable over tree order).
   - **§9 Flex Layout Algorithm**:
     - §9.2 Line Length Determination (flex base size & hypothetical main size).
     - §9.3 Main Size Determination (collecting items into flex lines under
       `nowrap` / `wrap` / `wrap-reverse` with `main-gap`).
     - §9.7 Resolving Flexible Lengths (iterative freeze loop clamping min/max
       violations for `flex-grow` when free space > 0 and scaled `flex-shrink`
       when free space < 0).
     - §9.4 Cross Size Determination (hypothetical cross sizes, line cross sizes,
       `align-content: stretch`, item `align-self: stretch`).
     - §9.5 Main-Axis Alignment (`auto` margins, `justify-content`).
     - §9.6 Cross-Axis Alignment (`auto` margins, `align-self`, `baseline`,
       `wrap-reverse` cross-axis inversion, `align-content`).

3. **CSS Box Alignment Module Level 3** (<https://www.w3.org/TR/css-align-3/>)
   - §4–6 Positional, baseline, and distributed alignment keywords (`start`,
     `end`, `flex-start`, `flex-end`, `center`, `stretch`, `baseline`,
     `space-between`, `space-around`, `space-evenly`) and safe fallback alignment
     when free space is negative; §8 Gaps (`row-gap`, `column-gap`).

4. **CSS Box Model Level 3 / CSS Sizing Level 3 & 4 / CSS Positioned Layout Level 3**
   - <https://www.w3.org/TR/css-box-3/> (`padding`, `border`, `margin`).
   - <https://www.w3.org/TR/css-sizing-3/#box-sizing> (`border-box` vs `content-box`).
   - <https://www.w3.org/TR/css-sizing-4/#aspect-ratio> (`aspect-ratio` preferred
     ratio transfer across width/height and min/max constraints).
   - <https://www.w3.org/TR/css-position-3/#abspos-layout> (`position: absolute`
     with `inset: top/right/bottom/left` and `auto` margins).
