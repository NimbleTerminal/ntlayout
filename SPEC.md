# `ntlayout` Specification v1 (`"ntlayout": "1"`)

<!--
Copyright (c) 2026 Neomantra Corp. All rights reserved.
SPDX-License-Identifier: MIT
-->

`ntlayout` is a declarative, surface-agnostic 2D layout specification for the
NimbleTerminal platform (Bubble Tea TUIs, `ntbrowser` / `nthtml`, `ntcharts`
dashboards, `nebula` studio & multi-surface apps, and `nt3d` spatial scenes).

**Design Mantra:** *The spec is a document, never a programming language.*
It describes box hierarchy, CSS Grid / Flexbox / Block geometry, named content
slots, track variables, and viewport breakpoints. It never embeds content,
markup, styles/colors, expressions (`calc`), loops, or scripts.

---

## 1. Document Envelope & Formats

- **Canonical format**: UTF-8 JSON (`.json`), validated against
  [`spec/ntlayout.schema.json`](spec/ntlayout.schema.json).
- **Accepted input formats**: JSON and YAML 1.2 (`.yaml` / `.yml`). YAML anchors
  or duplicate keys are rejected or normalized before schema validation; canonical
  output is deterministic JSON with stable field ordering.

### Top-Level Object

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `"ntlayout"` | `"1"` | **Yes** | Specification version string. Must equal `"1"`. |
| `"id"` | `string` | No | Optional human/tool identifier (`[A-Za-z0-9_.-]+`). |
| `"vars"` | `map[string]string` | No | Named track/length variables keyed by `"$<ident>"` (e.g. `"$sidebar": "28ch"`). Keys are sorted lexicographically in canonical output. |
| `"root"` | `Node` | **Yes** | Root layout node of the tree. |

---

## 2. Node Schema

Every node in `"root"` or `"children"` is a JSON object. A node is either a
**container** (has `"children"` or no `"slot"`) or a **slot leaf** (has
`"slot"`). A node **must not** declare both `"slot"` and non-empty `"children"`.

### 2.1 Identity, Hierarchy & Content Binding

| Property | Type | Default | Description |
| --- | --- | --- | --- |
| `"id"` | `string` | `""` | Optional unique node identifier within the document (`[A-Za-z0-9_.-]+`). |
| `"slot"` | `string` | `""` | Leaf content slot name (`[A-Za-z0-9_./:-]+`). Bound at runtime by the host to a `MeasureFunc` and surface renderer. |
| `"children"` | `Node[]` | `[]` | Ordered child nodes (forbidden when `"slot"` is set). |
| `"breakpoints"` | `Breakpoint[]` | `[]` | Ordered viewport-conditional style overrides for this node (see §4). |

### 2.2 Display, Box Model & Positioning

| Property | Type / Grammar | Default | Description |
| --- | --- | --- | --- |
| `"display"` | `"grid" \| "flex" \| "block" \| "none" \| "volumetric"` | `"block"` (`"grid"`/`"flex"` when explicitly set) | Layout mode. `"volumetric"` is reserved for future 3D solvers and rejected by v1 2D validators unless volumetric extensions are enabled. |
| `"direction"` | `"inherit" \| "ltr" \| "rtl"` | `"inherit"` | Inline progression direction. v1 solves `"ltr"` (root `"inherit"` resolves to `"ltr"`); `"rtl"` is reserved for future versions. |
| `"box-sizing"` | `"border-box" \| "content-box"` | `"border-box"` | **Note deviation from CSS**: defaults to `"border-box"` so borders and padding never overflow fixed terminal/panel tracks unexpectedly. |
| `"position"` | `"relative" \| "absolute"` | `"relative"` | `"absolute"` removes the node from normal flow and positions it against its containing block via `"inset"`. |
| `"inset"` | `Edges<Dimension>` | `"auto"` | Offsets (`top`, `right`, `bottom`, `left`) for positioned boxes. |
| `"width"`, `"height"` | `Dimension` | `"auto"` | Preferred box dimensions. |
| `"min-width"`, `"min-height"` | `Dimension` | `"auto"` | Minimum box dimensions (`"auto"` implements CSS Flexbox §4.5 / Grid §6.6 automatic minimum size). |
| `"max-width"`, `"max-height"` | `Dimension` | `"auto"` (`none`) | Maximum box dimensions (`"auto"` or `"none"` means unconstrained; canonical JSON omits unset `"auto"`). |
| `"aspect-ratio"` | `AspectRatio` | unset | Preferred width/height ratio (`1.7778` or `"16/9"`). Must be strictly positive. |
| `"padding"` | `Edges<LengthPercent>` | `0` | Inner padding edges (non-negative; `"auto"` forbidden). |
| `"border"` | `Edges<Length>` | `0` | Border thickness edges in layout units (non-negative; `"auto"` and `%` forbidden). |
| `"margin"` | `Edges<Dimension>` | `0` | Outer margin edges (`"auto"` supported). |
| `"overflow"` | `Overflow \| {"x": Overflow, "y": Overflow}` | `"visible"` | `"visible" \| "clip" \| "scroll"`. Non-`"visible"` overflow clamps automatic minimum size to `0` per CSS. |
| `"scrollbar-width"` | `Length` | `0` | Gutter reserved on the inline-end / block-end edge when `"overflow"` is `"scroll"`. |

### 2.3 CSS Grid Container & Item Properties

| Property | Type / Grammar | Default | Description |
| --- | --- | --- | --- |
| `"columns"` | `TrackTemplate` | `""` | Explicit column track list (`"grid-template-columns"` is accepted by loaders as an alias and normalized to `"columns"`). |
| `"rows"` | `TrackTemplate` | `""` | Explicit row track list (`"grid-template-rows"` is accepted by loaders as an alias and normalized to `"rows"`). |
| `"grid-template-areas"` | `string[]` | `[]` | CSS grid area matrix (e.g. `["header header", "nav main"]`). Every row must have the same column count; named regions must be non-empty connected rectangles; `.` (or `...`) denotes an empty cell. |
| `"auto-columns"` | `TrackList` | `"auto"` | Implicit column track cycle (`repeat()` forbidden). |
| `"auto-rows"` | `TrackList` | `"auto"` | Implicit row track cycle (`repeat()` forbidden). |
| `"auto-flow"` | `"row" \| "column" \| "row dense" \| "column dense"` | `"row"` | Grid auto-placement cursor mode. |
| `"gap"` | `GapShorthand` | `0` | `<row-gap>` or `<row-gap> <column-gap>` (`LengthPercent`, non-negative). |
| `"row-gap"`, `"column-gap"` | `LengthPercent` | `0` | Individual axis gutters (override `"gap"` when specified). |
| `"grid-area"` | `GridArea` | `"auto"` | Named area (`"main"`) or 4-slash placement `"<row-start> / <col-start> / <row-end> / <col-end>"`. |
| `"grid-row"` | `GridLineRange` | `"auto"` | `"<start>"` or `"<start> / <end>"`. |
| `"grid-column"` | `GridLineRange` | `"auto"` | `"<start>"` or `"<start> / <end>"`. |

### 2.4 CSS Flexbox Container & Item Properties

| Property | Type / Grammar | Default | Description |
| --- | --- | --- | --- |
| `"flex-direction"` | `"row" \| "column" \| "row-reverse" \| "column-reverse"` | `"row"` | Main axis orientation. |
| `"flex-wrap"` | `"nowrap" \| "wrap" \| "wrap-reverse"` | `"nowrap"` | Single-line vs. multi-line wrapping. |
| `"flex-grow"` | `number` (`>= 0`) | `0` | Main-axis positive free-space grow factor. |
| `"flex-shrink"` | `number` (`>= 0`) | `1` | Main-axis negative free-space shrink factor. |
| `"flex-basis"` | `Dimension \| "content"` | `"auto"` | Initial main size before growing/shrinking. |
| `"order"` | `integer` | `0` | Visual/placement order inside Flex and Grid containers (ties broken by tree order). |

### 2.5 Box Alignment Properties

| Property | Allowed Values | Default |
| --- | --- | --- |
| `"justify-content"` | `"normal" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "space-between" \| "space-around" \| "space-evenly"` | `"normal"` |
| `"align-content"` | `"normal" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "space-between" \| "space-around" \| "space-evenly"` | `"normal"` |
| `"justify-items"` | `"auto" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "baseline"` | `"auto"` |
| `"align-items"` | `"auto" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "baseline"` | `"auto"` |
| `"justify-self"` | `"auto" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "baseline"` | `"auto"` |
| `"align-self"` | `"auto" \| "start" \| "end" \| "flex-start" \| "flex-end" \| "center" \| "stretch" \| "baseline"` | `"auto"` |

---

## 3. Precise Value Grammar (EBNF)

`ntlayout` intentionally defines a **strict, closed grammar** rather than
"whatever CSS accepts". Expressions (`calc(...)`, `min(...)`, `clamp(...)`),
viewport units (`vw`, `vh`), font-relative units (`em`, `rem`), and scientific
notation (`1e5`) are syntax errors.

```ebnf
Sign          = "+" | "-" ;
Digits        = DIGIT { DIGIT } ;
Number        = [ Sign ] ( Digits [ "." Digits ] | "." Digits ) ;
NonNegNumber  = [ "+" ] ( Digits [ "." Digits ] | "." Digits ) ;
PosInt        = ( "1".."9" ) { DIGIT } ;

IdentStart    = "A".."Z" | "a".."z" | "_" ;
IdentChar     = IdentStart | DIGIT | "-" ;
Ident         = IdentStart { IdentChar } ;          (* must not be "span" or "auto" where ambiguous *)
VarRef        = "$" Ident ;

UnitHint      = "ch" | "row" | "px" | "m" ;
Length        = Number [ UnitHint ] ;               (* JSON number n is equivalent to unitless Length *)
NonNegLength  = NonNegNumber [ UnitHint ] ;
Percent       = Number "%" ;
NonNegPercent = NonNegNumber "%" ;

LengthPercent = Length | Percent ;
Dimension     = Length | Percent | "auto" | "none" | VarRef ; (* "none" valid only on max-width/max-height *)

AspectRatio   = NonNegNumber | ( NonNegNumber [ WS ] "/" [ WS ] NonNegNumber ) ;

(* Edges: JSON number, 1..4 whitespace-separated tokens (CSS TRBL order), or explicit object *)
EdgesString   = EdgeToken { WS EdgeToken } ;        (* 1: all; 2: V H; 3: T H B; 4: T R B L *)

(* Grid Track Sizing *)
FlexBreadth   = NonNegNumber "fr" ;
InflexibleMin = NonNegLength | NonNegPercent | "auto" | "min-content" | "max-content" ;
TrackMax      = InflexibleMin | FlexBreadth ;
MinMax        = "minmax(" [ WS ] InflexibleMin [ WS ] "," [ WS ] TrackMax [ WS ] ")" ;
FitContent    = "fit-content(" [ WS ] ( NonNegLength | NonNegPercent ) [ WS ] ")" ;
TrackSize     = TrackMax | MinMax | FitContent | VarRef ;

LineNames     = "[" [ WS ] Ident { WS Ident } [ WS ] "]" ;
FixedTrack    = NonNegLength | NonNegPercent ;      (* required in auto-fill / auto-fit per CSS Grid §7.2.3 *)
AutoTrackSize = FixedTrack
              | "minmax(" [ WS ] FixedTrack [ WS ] "," [ WS ] TrackMax [ WS ] ")"
              | "minmax(" [ WS ] InflexibleMin [ WS ] "," [ WS ] FixedTrack [ WS ] ")" ;

RepeatCount   = PosInt | "auto-fill" | "auto-fit" ;
RepeatTrack   = "repeat(" [ WS ] RepeatCount [ WS ] "," [ WS ]
                  [ LineNames [ WS ] ] TrackSize { WS [ LineNames WS ] TrackSize } [ WS LineNames ]
                [ WS ] ")" ;

TrackEntry    = TrackSize | RepeatTrack ;
TrackTemplate = "none"
              | [ LineNames [ WS ] ] TrackEntry { WS [ LineNames WS ] TrackEntry } [ WS LineNames ] ;

(* Grid Item Placement *)
LineIndex     = [ "-" ] PosInt ;                    (* 0 is invalid per CSS Grid §8.1 *)
GridLine      = "auto"
              | LineIndex [ WS Ident ]
              | Ident
              | "span" WS ( PosInt [ WS Ident ] | Ident [ WS PosInt ] ) ;
GridLineRange = GridLine [ [ WS ] "/" [ WS ] GridLine ] ;
```

### 3.1 Unit Hints & Error Semantics

1. **Solver neutrality**: Inside `ntlayout`'s core solver, all lengths are pure
   `float32` abstract units.
2. **Recognized suffixes**: Only `ch`, `row`, `px`, and `m` (plus `%` and `fr`
   where permitted by the grammar) are valid suffixes.
3. **Unknown suffix rejection**: Any unknown suffix (e.g. `"12pt"`, `"2em"`,
   `"50vw"`) **must** be rejected at spec load time with a descriptive
   `*spec.UnitError` naming the node path, property, and offending token.
4. **Backend unit conversion**:
   - Unitless numbers (`240`, `"240"`) are accepted by every backend as `1:1`
     native surface units (`1` cell in `term/`, `1` CSS px in `px/`, `1` layout
     unit in `spatial/`).
   - Each backend defines a `UnitPolicy`:
     - `term/`: `ch` = 1 horizontal cell, `row` = 1 vertical cell (cross-axis use
       converts via `CellAspect` when enabled); `px` and `m` require an explicit
       `PixelsPerCell` / `MetersPerCell` scale in options or return `*UnitError`.
     - `px/`: `px` = 1 layout pixel; `ch`/`row` convert via configured font cell
       metrics or return `*UnitError`.
     - `spatial/`: converts via `Surface.UnitsPerMeter` (`m` = `UnitsPerMeter`
       abstract units) and panel pixel density (`PixelsPerMeter`).

### 3.2 Track Variables (`"vars"` & `"$name"`)

- `"vars"` declares string values matching `TrackTemplate` or `LengthPercent`
  (e.g. `"$sidebar": "28ch"`, `"$panel": "minmax(24ch, 1fr)"`).
- Variables may be referenced as standalone tokens (`"$sidebar"`) inside
  `"columns"`, `"rows"`, `"auto-columns"`, `"auto-rows"`, `"gap"`, `"width"`,
  `"height"`, `"min-width"`, `"min-height"`, `"max-width"`, `"max-height"`,
  `"padding"`, `"margin"`, and `"inset"`.
- Variables **may not** reference other variables (no recursive expansion).
  Referencing an undefined `"$var"` fails validation with `*spec.VarError`.

---

## 4. Responsive Viewport Breakpoints (`"breakpoints"`)

Each node may carry an ordered `"breakpoints"` array:

```json
{
  "when": {
    "min-width": "76ch",
    "max-width": "160ch",
    "min-height": "20row",
    "max-height": "80row"
  },
  "columns": "1fr 1ch $right-pane",
  "grid-template-areas": [
    "toolbar toolbar toolbar",
    "editor  divider viewer"
  ]
}
```

### Semantics

1. `"when"` requires **at least one** of `"min-width"`, `"max-width"`,
   `"min-height"`, `"max-height"` (`NonNegLength`). All specified bounds in a
   `"when"` object are combined with logical **AND** (`min <= viewport <= max`,
   inclusive).
2. Breakpoints are evaluated solely against the **root viewport's definite
   `(width, height)`** prior to layout solving — never against parent or child
   sizes — guaranteeing $O(N)$ rule evaluation and unit-scaling callbacks with
   zero layout cycles (when a child uses an axis-asymmetric surface `UnitPolicy`
   on `flex-basis`, 2D schedule verification over $R$ parent/child flex rules
   may perform $O(R^2)$ slab checks while keeping scaling callbacks $O(R)$).
3. Matching rules on a node apply in **declaration order** as shallow property
   overrides over that node's base style. A breakpoint **cannot** add, remove,
   or reorder `"children"` or change `"slot"` / `"id"` (use `"display": "none"`
   on a child's breakpoint to hide a slot below a threshold).

---

## 5. Go Builder Parity & Canonical Round-Trip

The `spec` package provides a fluent Go builder that constructs the exact same
`*ntlayout.ArenaTree` as `spec.LoadJSON` / `spec.LoadYAML`:

```go
doc := spec.NewDocument("dashboard").
    Var("$sidebar", "28ch").
    Root(
        spec.Grid("shell").
            Columns("$sidebar 1fr").
            Rows("1row 1fr").
            Areas("header header", "nav main").
            Children(
                spec.Slot("header").Area("header"),
                spec.Slot("nav").Area("nav"),
                spec.Slot("main").Area("main"),
            ),
    )
```

**Round-Trip Invariant**: For any canonical spec document `D`,
`MarshalJSON(BuildTree(ParseJSON(D)))` produces byte-for-byte identical JSON.

---

## 6. Nebula Layout Specs

### 6.1 Nebula Studio Shell Chrome (`nebula/studio/studio.go`)

Below is Nebula Studio's complete shell layout expressed in `"ntlayout": "1"`,
including the `1row` studio bar, `editor` + `1ch` draggable splitter +
`$right-pane` viewer split, nested right-pane viewer stack (`viewer-header`,
`surface-output`, docked `ntimgui` `params-dock`, `telemetry`), and the `< 76ch`
single-pane collapse breakpoint. Dragging the splitter in Studio updates
`vars["$right-pane"]` (clamped in Go to `[28ch, cols-44ch]`) and marks the root
dirty:

```json
{
  "ntlayout": "1",
  "id": "nebula-studio-shell",
  "vars": {
    "$right-pane": "minmax(32ch, 48ch)"
  },
  "root": {
    "id": "studio-root",
    "display": "grid",
    "columns": "1fr 1ch $right-pane",
    "rows": "1row minmax(6row, 1fr)",
    "grid-template-areas": [
      "toolbar toolbar toolbar",
      "editor  divider viewer"
    ],
    "breakpoints": [
      {
        "when": { "max-width": "75ch" },
        "columns": "1fr",
        "rows": "1row minmax(6row, 1fr)",
        "grid-template-areas": [
          "toolbar",
          "editor"
        ]
      }
    ],
    "children": [
      {
        "id": "toolbar",
        "slot": "studio-toolbar",
        "grid-area": "toolbar"
      },
      {
        "id": "editor",
        "slot": "graph-editor",
        "grid-area": "editor",
        "min-width": "43ch",
        "breakpoints": [
          {
            "when": { "max-width": "75ch" },
            "min-width": "1ch"
          }
        ]
      },
      {
        "id": "divider",
        "slot": "split-divider",
        "grid-area": "divider",
        "breakpoints": [
          {
            "when": { "max-width": "75ch" },
            "display": "none"
          }
        ]
      },
      {
        "id": "viewer",
        "display": "flex",
        "flex-direction": "column",
        "grid-area": "viewer",
        "overflow": "clip",
        "breakpoints": [
          {
            "when": { "max-width": "75ch" },
            "display": "none"
          }
        ],
        "children": [
          {
            "id": "viewer-header",
            "slot": "viewer-header",
            "height": "1row",
            "flex-shrink": 0
          },
          {
            "id": "surface-stage",
            "display": "grid",
            "columns": "1fr",
            "rows": "1fr",
            "flex-grow": 1,
            "min-height": "6row",
            "overflow": "scroll",
            "children": [
              {
                "id": "primary-surface",
                "slot": "surface-a"
              }
            ]
          },
          {
            "id": "params-dock",
            "slot": "ntimgui-params-dock",
            "flex-shrink": 0,
            "max-height": "14row"
          },
          {
            "id": "telemetry",
            "slot": "studio-telemetry",
            "height": "3row",
            "flex-shrink": 0
          }
        ]
      }
    ]
  }
}
```

*(When Studio enters A/B compare mode, `"surface-stage"` switches `"columns"` to
`"repeat(2, minmax(0, 1fr))"` with `"column-gap": "1ch"` and activates slot
`"surface-b"`.)*

### 6.2 Shared Multi-Surface Trading Dashboard (`trading-dashboard` & `wall-of-screens`)

This single spec drives both the Bubble Tea terminal dashboard (`term/`) and the
curved `nt3d` cylinder wall (`spatial/`), and serves directly as the layout spec
for a Nebula composition node:

```json
{
  "ntlayout": "1",
  "id": "trading-dashboard",
  "vars": {
    "$watchlist": "26",
    "$book": "30"
  },
  "root": {
    "id": "desk",
    "display": "grid",
    "columns": "$watchlist minmax(36, 2fr) minmax(24, 1fr) $book",
    "rows": "3 minmax(10, 2fr) minmax(8, 1fr) 1",
    "gap": "1",
    "grid-template-areas": [
      "ticker    ticker      ticker      ticker",
      "watchlist price-chart price-chart order-book",
      "watchlist volume-bars positions   order-book",
      "status    status      status      status"
    ],
    "breakpoints": [
      {
        "when": { "max-width": 96 },
        "columns": "1fr 1fr",
        "rows": "3 minmax(10, 2fr) minmax(8, 1fr) 8 1",
        "grid-template-areas": [
          "ticker      ticker",
          "price-chart price-chart",
          "volume-bars order-book",
          "watchlist   positions",
          "status      status"
        ]
      }
    ],
    "children": [
      { "id": "ticker",      "slot": "ticker",      "grid-area": "ticker" },
      { "id": "watchlist",   "slot": "watchlist",   "grid-area": "watchlist",   "overflow": "scroll" },
      { "id": "price-chart", "slot": "price-chart", "grid-area": "price-chart" },
      { "id": "volume-bars", "slot": "volume-bars", "grid-area": "volume-bars" },
      { "id": "positions",   "slot": "positions",   "grid-area": "positions",   "overflow": "scroll" },
      { "id": "order-book",  "slot": "order-book",  "grid-area": "order-book" },
      { "id": "status",      "slot": "status",      "grid-area": "status" }
    ]
  }
}
```

### 6.3 Sketch: Nebula Multi-Surface Layout Node (`surface/layout@1`)

In `nebula`, a declarative layout node composes upstream surface streams into a
single terminal, raster, or 3D scene without turning the graph spec into code:

- **Node type**: `surface/layout@1`
- **Static params**:
  - `layout`: inline `"ntlayout": "1"` object (or validated spec path via host FS
    capability).
  - `border_collapse`: `bool` (optional shared 1-cell border collapsing in `tty`
    mode).
  - `surface_mode`: `"plane" | "cylinder" | "billboard"` (used when emitting 3D
    spatial panel placements).
- **Cold sizing inlets**:
  - `columns` (`int`, default `120`), `rows` (`int`, default `36`) for terminal
    cell output.
  - `width_px` (`int`, default `1280`), `height_px` (`int`, default `720`),
    `dpr` (`float`, default `1.0`) for pixel output.
- **Hot content inlets (mapped to `"slot"` names)**:
  - `slot_1..slot_8` (or dynamic port map keyed by slot name) accepting upstream
    `tty` (`string`), `raster` (`frame<rgba8>`), or surface descriptors from
    `surface/ntcharts@1`, `surface/nthtml@1`, `surface/image@1`,
    `surface/video@1`, and `surface/nt3d@1`.
- **Outlets**:
  - `tty` (`string`): ANSI / Kitty-composited terminal frame via `ntlayout/term`.
  - `raster` (`frame<rgba8>`): pixel-composited RGBA8 frame via `ntlayout/px`.
  - `panels` (`record[]`): per-slot `{slot, rect, transform_mat4, tex_size}`
    for downstream `nt3d` scene composition via `ntlayout/spatial`.
