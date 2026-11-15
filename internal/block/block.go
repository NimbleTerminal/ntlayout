// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package block provides CSS 2.1 §8.3.1 vertical margin collapsing and block
// inline-axis auto-margin resolution helpers for ntlayout.
package block

// MarginSet accumulates adjoining vertical margins for CSS 2.1 §8.3.1 collapse:
// the collapsed margin equals maxPositive + minNegative.
type MarginSet struct {
	MaxPos float32
	MinNeg float32
}

// Include folds m into the adjoining margin set.
func (s *MarginSet) Include(m float32) {
	if m > s.MaxPos {
		s.MaxPos = m
	}
	if m < s.MinNeg {
		s.MinNeg = m
	}
}

// Merge folds another MarginSet into s.
func (s *MarginSet) Merge(other MarginSet) {
	if other.MaxPos > s.MaxPos {
		s.MaxPos = other.MaxPos
	}
	if other.MinNeg < s.MinNeg {
		s.MinNeg = other.MinNeg
	}
}

// Resolve returns the collapsed scalar margin.
func (s MarginSet) Resolve() float32 {
	return s.MaxPos + s.MinNeg
}

// ResolveInlineMargins computes resolved left and right margins for an in-flow
// block child given its outer border-box width and available container content width.
func ResolveInlineMargins(availWidth, childBorderWidth float32, autoLeft, autoRight bool, fixedLeft, fixedRight float32) (left, right float32) {
	free := availWidth - childBorderWidth
	switch {
	case autoLeft && autoRight:
		if free > 0 {
			half := free * 0.5
			return half, free - half
		}
		return 0, free
	case autoLeft:
		left = free - fixedRight
		if left < 0 {
			left = 0
		}
		return left, fixedRight
	case autoRight:
		right = free - fixedLeft
		if right < 0 {
			right = 0
		}
		return fixedLeft, right
	default:
		return fixedLeft, fixedRight
	}
}
