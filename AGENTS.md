# AGENTS.md

Project rules and architectural invariants for agents and humans working on
`ntlayout` (`nimbleterminal.dev/ntlayout`).

## Core Principles

1. **The spec is a document, never a programming language.**
   `ntlayout` specs declare 2D box topology (`children`), CSS-flavored Grid,
   Flexbox, and Block properties, named `slot` bindings, track `$variables`,
   and viewport `breakpoints` (`when`). Never add expressions (`calc`), loops,
   general conditionals, or scripting to the spec.
2. **Zero-dependency, surface-agnostic core.**
   The root `nimbleterminal.dev/ntlayout` package, solver internals
   (`internal/*`), rounding (`round/`), and 3D surface math (`spatial/`) must
   import **only Go standard library packages** and never import host I/O
   (`os`, `net`, `syscall`, `plugin`, `unsafe`). Backends (`term/`, `px/`)
   depend on the core, never the reverse.
3. **Solve in floats; round in a separate pass.**
   The solver works exclusively in abstract `float32` units and never rounds
   intermediate tracks or boxes. Grid-snapping (`round.ToGrid`) uses cumulative
   absolute-edge rounding over the unrounded layout so adjacent tracks and
   siblings never leave gaps or overlap.
4. **Pure, deterministic `MeasureFunc` and diff-stable output.**
   Measure and baseline callbacks must be pure functions of their inputs.
   Never rely on Go map iteration order in layout solving, error reporting, or
   spec serialization.
5. **Separate `examples/` module.**
   Interactive terminal and browser WASM demos (`examples/trading-dashboard`,
   `examples/wall-of-screens`, `examples/nebula-editor-shell`,
   `examples/stickers-parity`) live in `examples/go.mod` so `ntcharts`, `nt3d`,
   `ntpicture`, and `booba` browser assets never pollute `nimbleterminal.dev/ntlayout`'s
   module graph.
6. **Pure Go, WASM & TinyGo discipline.**
   `ntlayout` and `examples/` build and test with `GOWORK=off` and
   `CGO_ENABLED=0`, and must pass native `-race` tests, `GOOS=js GOARCH=wasm`
   Node execution tests, headless `booba` + `ntwebterm` browser demo smoke
   checks, TinyGo 0.45.0+ (`-gc=boehm`) WebAssembly tests and demo smoke checks
   (`task check-tinygo`, skipped only when `tinygo` is not installed; older
   releases or dev builds fail `task tinygo-version`; `px/` runs under TinyGo
   `wasip1` rather than `-target=wasm` while transitive `ntconfine` uses
   `os.SameFile`), and bounded fuzzing (`task ci`).
7. **MIT licensing and third-party notices.**
   Every Go source file carries `Copyright (c) 2026 Neomantra Corp. All rights reserved.`
   and `SPDX-License-Identifier: MIT`. Run `task notices` whenever dependencies
   or browser runtime assets change; `task check` verifies `THIRD_PARTY_NOTICES.md`
   is up to date. Keep the repository unpublished / untagged unless explicitly
   instructed.
