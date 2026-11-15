# Architectural & Specification Decisions

<!--
Copyright (c) 2026 Neomantra Corp. All rights reserved.
SPDX-License-Identifier: MIT
-->

This file records deliberate design decisions and any intentional deviations from
browser CSS defaults in `ntlayout`.

---

## D1. License and Visibility

- **Decision**: License `ntlayout` under the **MIT License**
  (`SPDX-License-Identifier: MIT`, `Copyright (c) 2026 Neomantra Corp. All rights reserved.`),
  matching `ntnodegraph`, `ntcanvas`, `ntpicture`, `ntcharts`, and `nt3d`.
- **Visibility**: Keep the repository private and do not tag or publish releases
  until Evan decides.

## D2. Module Boundaries and Zero-Dependency Core

- **Decision**: Module path is `nimbleterminal.dev/ntlayout` with standalone
  `examples/go.mod` and `tools/fixturegen/go.mod` modules so demo and headless
  Chrome dependencies never enter consumers' module graphs.
- Within `nimbleterminal.dev/ntlayout`:
  - Root `ntlayout`, `internal/{grid,flex,block,cache}`, `round/`, and `spatial/`
    import **only Go standard library packages** (verified by `import_guard_test.go`).
  - Why keep `spatial/` stdlib-only too? `nt3dmath.Mat4` is `type Mat4 [16]float32`
    (column-major) and `nt3dmath.Vec3` is `struct{ X, Y, Z float32 }`. Defining
    compatible plain value structs in `spatial/` lets `nt3d` callers convert
    `nt3dmath.Mat4(panel.Transform)` directly without pulling WebGPU (`wgpu`/`goffi`)
    into `ntlayout/go.mod` for terminal-only consumers.
  - `spec/` (YAML support), `term/` (Bubble Tea v2 / Lip Gloss v2 / `x/ansi`),
    and `px/` (`nttypeset`) live in their own subpackages and depend unidirectionally
    on `ntlayout`.

## D3. `box-sizing: border-box` Default (Intentional CSS Deviation)

- **CSS default**: `content-box`.
- **`ntlayout` default**: `border-box` (`BoxSizingBorderBox` is the zero value of
  `BoxSizing`, and `"border-box"` is the default in `"ntlayout": "1"` specs).
  `BoxSizingContentBox` (`"content-box"`) remains explicitly selectable per node.
- **Why**: In an `80×24` terminal or fixed-slot dashboard, adding a `1ch` border
  or padding to a `width: 100%` or `28ch` sidebar under `content-box` causes
  silent clipping or unexpected line wraps. `border-box` is universal best
  practice on the modern web (`*, *::before, *::after { box-sizing: border-box }`).
- **Conformance impact**: `tools/fixturegen` injects `box-sizing: border-box` as
  the base reset rule in HTML fixtures unless a fixture explicitly sets
  `box-sizing: content-box`.

## D4. Dual Unrounded / Final Layout Storage (`NodeState`)

- **Decision**: Each node's `NodeState` stores **both** `Unrounded Layout`
  (exact `float32` output from `ComputeLayout`) and `Final Layout` ( initially
  equal to `Unrounded`, updated by `round.ToGrid(tree, root, step)`).
- **Why**:
  1. Calling `round.ToGrid` is idempotent and non-destructive: rounding to a
     terminal grid (`step = 1`) never mutates the cached `float32` measurements
     used by subsequent incremental relayouts.
  2. Custom `Tree` implementations embed a single `ntlayout.NodeState` value field
     on their node struct and implement `NodeState(NodeID) *NodeState` instead of
     nearly a dozen boilerplate layout/cache/dirty getters and setters.

## D5. `px/` Sits Above `nttypeset` (Box Layout vs. Inline Typesetting)

- **Decision**: `ntlayout/px` sits **above** `nttypeset` as the 2D box layout
  engine (Grid, Flex, Block, margins, borders, padding, scroll/clip), while
  `nttypeset` handles inline shaping (`go-text/typesetting`), font fallback,
  paragraph line breaking, link hit rectangles, and glyph rasterization inside
  leaf slots.
- **Rejected alternative**: Replacing `nttypeset`'s internal paragraph/section
  layout. `nttypeset` already caches HarfBuzz-shaped runs, handles multi-face
  glyph fallback, code chips, blockquotes, and tables cleanly; duplicating inline
  line-breaking inside `ntlayout` would violate `ntlayout`'s out-of-scope boundary.
- **Integration seam notes**:
  - `nttypeset` adds a constant `nttypeset.Margin = 50` layout-pixel border around
    a `Document`. `ntlayout/px`'s `nttypeset` slot adapter will account for
    `nttypeset.Margin` when cropping `View{Left: Margin, Top: Margin, ...}` and
    computing `Extent() - 2*Margin` so leaf boxes match CSS content boxes tightly.
  - `Definite(w)` maps to `Engine.Layout(doc, widthWithMargins, opts)` +
    `Complete(ctx)`; `MaxContent` maps to `LayoutOptions{Chop: true}` `ExtentX()`.

## D6. Block Layout Scope and Margin Collapsing in v1

- **Decision**: `DisplayBlock` implements a vertical block formatting context
  stack (`width: auto` stretches to available inline size minus horizontal
  margins; children stack vertically) without CSS floats.
- **Vertical margins in `DisplayBlock`**: Adjacent in-flow block siblings collapse
  vertical margins (`max(posMargins) + min(negMargins)` per CSS 2.1 §8.3.1),
  whereas containers with non-zero border/padding, `overflow != visible`, root
  nodes, Flex items, and Grid items establish independent formatting contexts and
  **never** collapse margins across their boundaries (matching CSS). Keeping
  adjacent sibling margin collapse in `DisplayBlock` ensures `<div>` stacks match
  Chrome conformance fixtures within `0.01`.

## D7. Unit Hints, `Percent(p)` Scale, and Terminal `CellAspect`

- **`Percent(p)` representation**: `Percent(50)` stores `50` (meaning `50%`,
  resolved as `0.50 * basis`) rather than `0.5`. This matches `"50%"` in JSON/CSS
  specs directly, avoids float binary-fraction drift on `"10%"` during
  `spec → tree → spec` round-tripping, and eliminates confusion between `Percent(1)`
  (`1%`) and `100%`.
- **Unit hints (`Unit`)**: `Dimension` carries a 1-byte `Unit` tag (`UnitNone`,
  `UnitCh`, `UnitRow`, `UnitPx`, `UnitM`) inside existing struct alignment padding
  (keeping `sizeof(Dimension) == 8` bytes). Unknown unit suffixes in specs are
  rejected at parse time with `*spec.UnitError`. The core solver treats `Value`
  as abstract `float32` units; backends validate/convert unit hints via an
  explicit unit scale (`UnitScale`) before solving.
- **Terminal `CellAspect` & Kitty placements**: `term/` exposes `CellAspect`
  (default `0.5`, i.e., `1:2` cell width:height) for optional visual aspect-ratio
  scaling, and `term.Container` dispatches both `tea.WindowSizeMsg` and
  `term.BoundsMsg` (carrying absolute cell `(X, Y, Width, Height)` and `Visible`)
  so `ntpicture.Picture` Kitty placements can synchronize `SetScreenOffset` and
  `SetSize` accurately.

## D8. Viewport Breakpoints (`when`) Evaluation Model

- **Decision**: Breakpoints are attached per node (`"breakpoints": [{"when": {...}, ...style overrides...}]`)
  and evaluated purely against the **root viewport's definite `(width, height)`**
  in declaration order before solving.
- **Why**:
  1. Per-node style patches avoid duplicating child slot trees across desktop and
     compact terminal layouts (e.g., Nebula Studio's `< 76ch` collapse).
  2. Evaluating against root viewport dimensions (like CSS `@media`, not CSS
     `@container`) guarantees $O(N)$ evaluation with **zero cyclic layout
     dependencies** and lossless `spec → tree → spec` round-tripping.

## D9. Reserved Hooks for Out-of-Scope Future Features

- **Writing direction**: `Style.Direction` (`DirectionInherit`, `DirectionLTR`,
  `DirectionRTL`) is present on `Style`; v1 implements `LTR` and maps logical
  `Start`/`End` alignment through axis-direction helpers so `RTL` can land later
  without breaking `Style` or alignment enums.
- **Volumetric 3D layout**: `DisplayVolumetric` (`"volumetric"`) is reserved in
  `Display`, and `VolumetricTree` is reserved as an optional extension interface
  next to `Tree`. Passing `DisplayVolumetric` to the v1 2D solver treats it as
  unsupported/zero-sized (or rejected by the v1 2D spec validator unless
  volumetric extensions are enabled).
- **Layout transitions**: `Layout` is a flat, pointer-free value struct of
  `float32` fields so two solved layouts can be interpolated component-wise.
