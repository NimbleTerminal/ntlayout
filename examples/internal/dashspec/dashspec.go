// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package dashspec embeds the canonical trading-dashboard "ntlayout": "1" spec
// so both trading-dashboard (2D terminal) and wall-of-screens (3D spatial
// projection) share identical bytes in native and js/wasm builds.
package dashspec

import (
	_ "embed"
	"slices"
)

//go:embed dashboard.ntlayout.json
var rawDashboardJSON []byte

// DashboardJSON returns a defensive copy of the canonical trading-dashboard spec.
func DashboardJSON() []byte {
	return slices.Clone(rawDashboardJSON)
}
