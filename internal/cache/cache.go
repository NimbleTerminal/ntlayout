// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package cache provides float comparison helpers for ntlayout's per-node
// 9-slot intrinsic sizing and final-layout memoization cache.
package cache

import "math"

// FloatEqual reports whether a and b represent the same finite layout scalar
// (treating +0 and -0 as equal, and NaNs as unequal).
func FloatEqual(a, b float32) bool {
	if a == 0 && b == 0 {
		return true
	}
	if math.IsNaN(float64(a)) || math.IsNaN(float64(b)) {
		return false
	}
	return math.Float32bits(a) == math.Float32bits(b)
}

// ApproxEqual reports whether |a - b| <= eps.
func ApproxEqual(a, b, eps float32) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= eps
}
