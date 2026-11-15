# Changelog

All notable changes to `nimbleterminal.dev/ntlayout` are documented in this file.

## [0.1.0] - 2026-11-15

### Added

- **`ntlayout` (root package)**: Zero-dependency W3C CSS Grid Level 1, CSS Flexbox Level 1, vertical Block (`DisplayBlock` with CSS 2.1 §8.3.1 sibling margin collapse), and `PositionAbsolute` 2D box layout solver in abstract `float32` units, 9-slot `MeasureFunc` + layout memoization cache with incremental `MarkDirty` invalidation, CSS shorthand parsers & formatters (`grammar.go`), and 25 headless-Chrome conformance fixtures (`fixtures/01..25`).
- **`ntlayout/round`**: Zero-dependency cumulative coordinate grid snapper (`round.ToGrid`) eliminating 1-cell and 1-pixel track seams while keeping `Unrounded` geometry drift-free across repeated DPR/grid snaps.
- **`ntlayout/spec`**: Bounded declarative `"ntlayout": "1"` JSON and YAML specification codec, embedded Draft 2020-12 JSON Schema (`ntlayout.schema.json`), static `$vars` references, viewport `breakpoints` (`min-width`/`max-width`/`min-height`/`max-height`), fluent Go `NodeBuilder`, and byte-stable canonical round-tripping.
- **`ntlayout/term`, `ntlayout/px`, & `ntlayout/spatial`**: Surface adapters for Bubble Tea v2 + Lip Gloss v2 character cells (`term.Container`, collapsed Unicode box-drawing borders `┬┼┴`, ANSI/CJK/Kitty APC-safe clipping, cell hit-testing), HiDPI RGBA + `nttypeset`/`ntfonts` pixel canvases (`px.Solve`, `px.Render`, `px.TypesetSlot`), and zero-dependency 2D-to-3D `Plane`, `Cylinder`, and `Billboard` quad projection (`spatial.ProjectSlots`, `Mat4`).
- **Examples, Fuzzing, CI/CD & GitHub Pages showcase**: Standalone `examples/` module (`trading-dashboard`, `wall-of-screens`, `nebula-editor-shell`, `stickers-parity`) with `booba` OSC 7501 action bars, interactive GitHub Pages browser showcase (`web/`), headless `ntwebterm` + `booba` Node smoke tests (`scripts/`), 9 fuzz targets across all packages (`task fuzz`), `ntrecord` walkthrough GIF (`docs/media/demo.gif`), `THIRD_PARTY_NOTICES.md` generator (`task notices`), and GitHub Actions workflows (`.github/workflows/ci.yml`, `.github/workflows/pages.yml`).
