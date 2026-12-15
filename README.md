# ntlayout — 2D CSS Grid, Flexbox & spatial layout engine for Bubble Tea & Go

<p>
    <a href="https://pkg.go.dev/nimbleterminal.dev/ntlayout"><img src="https://pkg.go.dev/badge/nimbleterminal.dev/ntlayout.svg" alt="Go Reference"></a>
    <a href="https://github.com/NimbleTerminal/ntlayout/actions/workflows/ci.yml"><img src="https://github.com/NimbleTerminal/ntlayout/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT"></a>
    <a href="./CODE_OF_CONDUCT.md"><img src="https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg" alt="Code Of Conduct"></a>
</p>

Solve **W3C CSS Grid Level 1**, **CSS Flexbox Level 1**, and **Block** box
layouts in pure Go (`CGO_ENABLED=0`) and project the same declarative layout
across [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) terminal
cells, HiDPI pixel canvases, and 3D surfaces. `ntlayout`
(`nimbleterminal.dev/ntlayout`) is free of host filesystem and network I/O and
runs identically in native terminals and `GOOS=js GOARCH=wasm` browser sessions.

- **`ntlayout` & `ntlayout/round`** compute exact `float32` box geometry with a
  9-slot intrinsic measurement cache and incremental `MarkDirty` relayout, then
  snap cumulatively onto discrete cell or device-pixel grids (`round.ToGrid`)
  with zero 1-cell/1-pixel track seams.
- **`ntlayout/spec`** parses, validates (Draft 2020-12 JSON Schema), and
  canonically serializes declarative `"ntlayout": "1"` JSON and YAML documents
  with static `$vars` and viewport `breakpoints`—without turning layout files
  into a scripting language.
- **`ntlayout/term`, `ntlayout/px`, & `ntlayout/spatial`** adapt solved trees to
  Bubble Tea v2 + Lip Gloss v2 terminal containers (with collapsed `┬┼┴`
  Unicode borders and Kitty graphics preservation), HiDPI `*image.RGBA` +
  [`nttypeset`](https://github.com/NimbleTerminal/nttypeset) typography, and
  3D `Plane`, `Cylinder`, and `Billboard` transforms compatible with
  [`nt3d`](https://github.com/NimbleTerminal/nt3d).

`ntlayout` powers the responsive IDE shell chrome and `surface/layout@1`
multi-stream app compositor in [Nebula](https://github.com/NimbleTerminal/nebula).

[**Try the interactive browser demos →**](https://nimbleterminal.github.io/ntlayout/) · [Changelog](./CHANGELOG.md) · [Specification](./SPEC.md) · [Design Decisions](./DECISIONS.md) · [Architecture & Invariants](./AGENTS.md)

<p>
  <a href="https://nimbleterminal.github.io/ntlayout/"><img src="docs/media/demo.gif" alt="Interactive terminal showcase of ntlayout: CSS Grid trading dashboard, 3D curved cylinder projection of the same spec, and Nebula Studio responsive shell" width="840"></a>
</p>

## Install

Requires Go 1.26.8 or later. TinyGo 0.45.0 or later (`-gc=boehm`) is supported
for WebAssembly builds across `ntlayout`, `ntlayout/round`, `ntlayout/spec`,
`ntlayout/term`, and `ntlayout/spatial` on both browser (`-target=wasm`,
`GOOS=js`) and WASI (`-target=wasip1`) targets; `ntlayout/px` supports standard
Go (`native`, `js/wasm`, `wasip1/wasm`) and TinyGo `-target=wasip1`, while
TinyGo's browser target (`-target=wasm`) is currently unsupported for
`ntlayout/px` because `nttypeset`'s transitive `ntconfine` dependency calls
`os.SameFile` (omitted from TinyGo 0.45.0's `GOOS=js` `os` package).

```sh
go get nimbleterminal.dev/ntlayout@latest
```

To match `ntlayout/px` and `nttypeset`'s SVG glyph outline renderer, include
the same `replace` directive in your application's `go.mod` (Go does not
inherit replacements from dependencies):

```go
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1
```

> **Note:** Importing only `nimbleterminal.dev/ntlayout`, `ntlayout/round`, or
> `ntlayout/spatial` pulls in **zero external packages** beyond the Go standard
> library.

## Quick start

### Solve a CSS Grid in Go and snap to terminal cells

```go
package main

import (
	"fmt"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

func main() {
	tree := ntlayout.NewTree()

	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackCh(28), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)
	rootStyle.GridTemplateRows = ntlayout.NewGridTemplate(
		ntlayout.TrackRow(1), ntlayout.TrackFr(1),
	)
	root := tree.NewNode(rootStyle)

	for range 6 {
		tree.AppendChild(root, tree.NewNode(ntlayout.DefaultStyle()))
	}

	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(30)))
	round.ToGrid(tree, root, 1) // snap cumulatively to integer terminal cells
	fmt.Print(ntlayout.Debug(tree, root))
}
```

### Load a declarative `"ntlayout": "1"` spec into Bubble Tea v2

```go
doc, err := spec.ParseJSON([]byte(`{
  "ntlayout": "1",
  "id": "studio-shell",
  "vars": { "$right-pane": "40ch" },
  "root": {
    "display": "grid",
    "width": "100%",
    "height": "100%",
    "rows": "1row 1fr",
    "children": [
      { "id": "topbar", "slot": "topbar" },
      {
        "id": "workspace",
        "display": "grid",
        "columns": "1fr 1ch $right-pane",
        "breakpoints": [
          { "when": { "max-width": "75ch" }, "columns": "1fr" }
        ],
        "children": [
          { "id": "editor", "slot": "editor" },
          {
            "id": "splitter",
            "slot": "splitter",
            "breakpoints": [{ "when": { "max-width": "75ch" }, "display": "none" }]
          },
          {
            "id": "viewer",
            "slot": "viewer",
            "breakpoints": [{ "when": { "max-width": "75ch" }, "display": "none" }]
          }
        ]
      }
    ]
  }
}`))
if err != nil {
	log.Fatal(err)
}

ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
```

## Packages

| Package | Description |
| --- | --- |
| `nimbleterminal.dev/ntlayout` | Zero-dependency CSS Grid Level 1, Flexbox Level 1, Block, and `PositionAbsolute` solver, `ArenaTree`, 9-slot measurement cache, incremental `MarkDirty`, and CSS shorthand grammars. |
| `nimbleterminal.dev/ntlayout/round` | Zero-dependency cumulative discrete grid snapper (`round.ToGrid`) preserving `Unrounded` geometry across repeated cell or DPR snaps. |
| `nimbleterminal.dev/ntlayout/spec` | Declarative `"ntlayout": "1"` JSON/YAML codecs, Draft 2020-12 JSON Schema, static `$vars`, viewport `breakpoints`, and fluent `NodeBuilder`. |
| `nimbleterminal.dev/ntlayout/term` | Bubble Tea v2 `Container`, Lip Gloss v2 slot composition, collapsed Unicode box-drawing junctions (`┬┼┴`), ANSI/CJK/Kitty APC-safe clipping, and cell hit-testing. |
| `nimbleterminal.dev/ntlayout/px` | Logical-to-device-pixel DPR snapping (`px.Solve`), border/background RGBA rendering (`px.Render`), and [`nttypeset`](https://github.com/NimbleTerminal/nttypeset) + [`ntfonts`](https://github.com/NimbleTerminal/ntfonts) leaf text layout (standard Go `native`/`js/wasm`/`wasip1` and TinyGo `wasip1`; not TinyGo `-target=wasm` due to `ntconfine`'s `os.SameFile`). |
| `nimbleterminal.dev/ntlayout/spatial` | Zero-dependency 2D-to-3D `Plane`, `Cylinder`, and `Billboard` quad projection (`spatial.ProjectSlots`, column-major `Mat4` matching `nt3d/math`). |

## Intentional CSS deviations

All deviations from browser CSS defaults are recorded in [DECISIONS.md](./DECISIONS.md)
and verified against **25 headless-Chrome conformance fixtures** (`fixtures/01..25`)
within `0.01` float tolerance (`TestChromeConformance`):

| Area | Browser CSS Default | `ntlayout` v1 | Rationale |
| --- | --- | --- | --- |
| `box-sizing` | `content-box` | `border-box` (`content-box` opt-in) | Prevents 1-cell border/padding overflow in `80×24` terminals and fixed dashboard slots (`DECISIONS.md` D3). |
| Block floats & inline flow | CSS 2.1 floats + inline IFC | Vertical BFC stack (`DisplayBlock`) with CSS 2.1 §8.3.1 sibling margin collapse; inline shaping delegated to leaf `MeasureFunc` (`term` / `nttypeset`) | Keeps box layout orthogonal to glyph shaping (`DECISIONS.md` D5, D6). |
| Units | Viewport/font-relative (`em`, `rem`, `vw`, `pt`) | Explicit unit hints (`ch`, `row`, `px`, `m`, `%`, `fr`, unitless) | Fails closed with `*ntlayout.UnitError` when a surface backend has no scale for a unit (`DECISIONS.md` D7). |
| Writing mode | `ltr` / `rtl` / vertical | `ltr` in v1 (`Style.Direction` reserved for `rtl`) | Preserves forward-compatible logical alignment enums (`DECISIONS.md` D9). |

## Benchmarks (Apple M5 Max, `darwin/arm64`, Go 1.26)

| Benchmark | Workload | Time / op | Bytes / op | Allocs / op |
| --- | --- | ---: | ---: | ---: |
| `BenchmarkDashboard200Full` | ~209-node mixed Grid + Flex dashboard (cold scratch) | `1.69 ms` | `3.94 MB` | `8,780` |
| `BenchmarkDashboard200Resize` | ~209-node dashboard viewport width toggle (warm cache) | `556.7 µs` | `1.44 MB` | `3,219` |
| `BenchmarkDashboard200IncrementalLeaf` | Single leaf `MarkDirty` + relayout | `164.5 µs` | `433.6 KB` | `947` |
| `BenchmarkLargeMixedTree10k` | 10,051-node mixed Grid + Flex + Leaf stress tree (cold) | `95.8 ms` | `352.8 MB` | `413,250` |

## Examples

Run the standalone examples natively in your terminal, or serve all four in the
browser via [`booba`](https://github.com/NimbleTerminal/booba) and `ntwebterm`
(with OSC 7501 touch/action bars):

```sh
task run-trading-dashboard    # CSS Grid trading cockpit (ntcharts/v2 + $sidebar + merged borders)
task run-wall-of-screens      # same dashboard.ntlayout.json projected onto 3D Cylinder/Plane/Billboard
task run-nebula-editor-shell  # Nebula Studio IDE shell (<76ch collapse, splitter, A/B split, dock)
task run-stickers-parity      # 3-row Flexbox ratio grid with zero-seam round.ToGrid(step=1)
task serve-wasm-site          # browser showcase at http://127.0.0.1:8000/web/
task serve-wasm-site-tinygo   # TinyGo (-gc=boehm) browser showcase at http://127.0.0.1:8000/
task record-demo              # re-record docs/media/demo.gif with ntrecord
```

See [examples/README.md](./examples/README.md). Examples live in a separate Go
module so chart, 3D, image, and browser dependencies stay outside the core
library.

## Open Collaboration

Run `task ci` before submitting changes. It checks Go formatting, module
tidiness, dependency checksums, `golangci-lint`, `go vet`, race-enabled unit
tests, `GOOS=js GOARCH=wasm` builds and Node execution tests, headless browser
demo smoke checks across all four demos, third-party notices, bounded fuzzing
across all nine fuzz targets, and TinyGo WebAssembly tests and 4-demo browser
builds (`task check-tinygo`, when a TinyGo release of 0.45.0 or newer is
installed; older releases and development builds fail `task tinygo-version`).
It requires Go 1.26.8+, a C compiler for the race detector,
[Task](https://taskfile.dev), and Node.js.

```sh
task check                   # vet, -race tests, js/wasm tests, site smoke checks & notices
task check-tinygo            # TinyGo >= 0.45.0 WASM/WASI tests & 4-demo browser smoke checks
task build-wasm-site-tinygo  # build TinyGo (-gc=boehm) showcase into dist/web-tiny/
task bench                   # compare solver benchmarks across Go and TinyGo toolchains
task lint                    # golangci-lint across library and examples
task fuzz                    # 9 fuzz targets, 2s each (override with DURATION=30s)
task ci                      # full CI preflight matching GitHub Actions
```

Contributions and feedback are welcome. Please follow our
[Code of Conduct](./CODE_OF_CONDUCT.md).

- [Report an issue](https://github.com/NimbleTerminal/ntlayout/issues)
- [Submit a pull request](https://github.com/NimbleTerminal/ntlayout/pulls)

## Acknowledgements

Inspired by the W3C CSS Grid and Flexbox specifications and Rust's
[Taffy](https://github.com/DioxusLabs/taffy) layout architecture. Built on
[Charm](https://charm.land)'s Bubble Tea and Lip Gloss,
[`nttypeset`](https://github.com/NimbleTerminal/nttypeset),
[`ntfonts`](https://github.com/NimbleTerminal/ntfonts),
[`nt3d`](https://github.com/NimbleTerminal/nt3d),
[`ntpicture`](https://github.com/NimbleTerminal/ntpicture),
[`ntcharts`](https://github.com/NimbleMarkets/ntcharts), and
[`booba`](https://github.com/NimbleTerminal/booba), with
[Kitty](https://sw.kovidgoyal.net/kitty/) and [Ghostty](https://ghostty.org)
graphics support.

## License

[MIT License](./LICENSE). Dependency and browser runtime licenses are in
[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).

Copyright (c) 2026 [Neomantra Corp](https://www.neomantra.com).

----
Made with :heart: and :fire: by the team behind [Nimble Terminal](https://nimbleterminal.dev).
