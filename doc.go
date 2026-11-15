// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package ntlayout implements a zero-dependency, surface-agnostic 2D layout
// engine supporting CSS Grid Level 1, CSS Flexbox Level 1, and vertical Block
// layout over abstract float32 units.
//
// The solver knows nothing about terminal cells, device pixels, or 3D scene
// graphs: callers supply leaf intrinsic sizing via pure [MeasureFunc] (and
// optional [BaselineFunc]) callbacks, solve in float32 via [ComputeLayout], and
// optionally snap solved geometry to a discrete grid in a separate pass
// (subpackage round) before rendering via term, px, or spatial backends.
package ntlayout
