// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package flex implements the pure algorithmic steps of W3C CSS Flexible Box
// Layout Module Level 1 (§9): order sorting, line breaking, §9.7 iterative
// flexible-length resolution, and main/cross-axis alignment distribution.
package flex

import (
	"cmp"
	"math"
	"slices"
)

// Item holds the resolved inputs and mutable outputs for one in-flow flex item.
type Item struct {
	Index int   // original child slice index (tie-breaker for Order)
	Order int32 // CSS order property

	FlexGrow   float32
	FlexShrink float32

	FlexBaseSize float32 // inner/border main base size (consistent with MinMain/MaxMain)
	HypoMainSize float32 // FlexBaseSize clamped to [MinMain, MaxMain]
	MinMain      float32
	MaxMain      float32 // +Inf when unconstrained

	MarginMainStart     float32
	MarginMainEnd       float32
	AutoMarginMainStart bool
	AutoMarginMainEnd   bool

	MarginCrossStart     float32
	MarginCrossEnd       float32
	AutoMarginCrossStart bool
	AutoMarginCrossEnd   bool

	// Solved main size & violation state during §9.7
	TargetMainSize float32
	Frozen         bool
	MinViolation   bool
	MaxViolation   bool

	// Cross-axis metrics populated after main sizes are resolved
	HypoCrossSize float32
	MinCross      float32
	MaxCross      float32 // +Inf when unconstrained
	Baseline      float32 // distance from cross-start margin/border edge to baseline
	HasBaseline   bool
	AlignSelf     uint8 // caller alignment code

	// Final solved main/cross sizes and offsets within container content box
	UsedCrossSize float32
	OffsetMain    float32
	OffsetCross   float32
}

// OuterHypoMain returns HypoMainSize plus non-auto main margins.
func (it *Item) OuterHypoMain() float32 {
	return it.HypoMainSize + it.MarginMainStart + it.MarginMainEnd
}

// OuterTargetMain returns TargetMainSize plus main margins.
func (it *Item) OuterTargetMain() float32 {
	return it.TargetMainSize + it.MarginMainStart + it.MarginMainEnd
}

// Line represents a single flex line collected in §9.3.
type Line struct {
	Items     []*Item
	CrossSize float32
	CrossPos  float32
	MaxAscent float32
}

// SortByOrder sorts items stably by CSS Order ascending, preserving original
// tree order on ties (CSS Flexbox §5.4).
func SortByOrder(items []*Item) {
	slices.SortStableFunc(items, func(a, b *Item) int {
		if c := cmp.Compare(a.Order, b.Order); c != 0 {
			return c
		}
		return cmp.Compare(a.Index, b.Index)
	})
}

// CollectLines partitions ordered items into flex lines per CSS Flexbox §9.3.
// availMain is +Inf when the container's main size is indefinite or nowrap is active.
func CollectLines(items []*Item, availMain, mainGap float32, wrap bool) []Line {
	if len(items) == 0 {
		return nil
	}
	if !wrap || math.IsInf(float64(availMain), 1) {
		return []Line{{Items: items}}
	}

	var lines []Line
	var cur []*Item
	var curMain float32
	for _, it := range items {
		outer := it.OuterHypoMain()
		gap := float32(0)
		if len(cur) > 0 {
			gap = mainGap
		}
		if len(cur) > 0 && curMain+gap+outer > availMain+1e-4 {
			lines = append(lines, Line{Items: cur})
			cur = []*Item{it}
			curMain = outer
		} else {
			cur = append(cur, it)
			curMain += gap + outer
		}
	}
	if len(cur) > 0 {
		lines = append(lines, Line{Items: cur})
	}
	return lines
}

// ResolveFlexibleLengths executes W3C CSS Flexbox Level 1 §9.7 on a single line.
// If definiteContainerMain is false (indefinite main size), items freeze at
// HypoMainSize unless shrinking below max-size constraints applies.
func ResolveFlexibleLengths(line *Line, containerMain float32, definiteContainerMain bool, mainGap float32) {
	items := line.Items
	if len(items) == 0 {
		return
	}
	if !definiteContainerMain {
		for _, it := range items {
			it.TargetMainSize = it.HypoMainSize
			it.Frozen = true
		}
		return
	}

	gapTotal := float32(0)
	if len(items) > 1 {
		gapTotal = mainGap * float32(len(items)-1)
	}

	// §9.7 Step 1: Determine the used flex factor (grow vs shrink).
	var sumHypoOuter float32
	for _, it := range items {
		sumHypoOuter += it.OuterHypoMain()
	}
	growing := sumHypoOuter+gapTotal <= containerMain

	// §9.7 Step 2: Size inflexible items and freeze them immediately.
	for _, it := range items {
		it.Frozen = false
		factor := it.FlexShrink
		if growing {
			factor = it.FlexGrow
		}
		if factor == 0 ||
			(growing && it.FlexBaseSize > it.HypoMainSize) ||
			(!growing && it.FlexBaseSize < it.HypoMainSize) {
			it.TargetMainSize = it.HypoMainSize
			it.Frozen = true
		} else {
			it.TargetMainSize = it.FlexBaseSize
		}
	}

	// §9.7 Step 3: Calculate initial free space.
	calcFreeSpace := func() (free float32, unfrozenFactorSum float32, unfrozenScaledShrinkSum float32, anyUnfrozen bool) {
		used := gapTotal
		for _, it := range items {
			margin := it.MarginMainStart + it.MarginMainEnd
			if it.Frozen {
				used += it.TargetMainSize + margin
			} else {
				anyUnfrozen = true
				used += it.FlexBaseSize + margin
				if growing {
					unfrozenFactorSum += it.FlexGrow
				} else {
					unfrozenFactorSum += it.FlexShrink
					unfrozenScaledShrinkSum += it.FlexShrink * it.FlexBaseSize
				}
			}
		}
		return containerMain - used, unfrozenFactorSum, unfrozenScaledShrinkSum, anyUnfrozen
	}

	initialFreeSpace, _, _, anyUnfrozen := calcFreeSpace()
	if !anyUnfrozen {
		return
	}

	// §9.7 Step 4: Loop until all items are frozen (at most len(items)+1 iterations).
	for range len(items) + 2 {
		remFree, factorSum, scaledShrinkSum, hasUnfrozen := calcFreeSpace()
		if !hasUnfrozen {
			break
		}

		// Step 4b: If sum of unfrozen flex factors < 1, clamp magnitude against
		// initialFreeSpace * factorSum.
		if factorSum < 1 {
			scaledInitial := initialFreeSpace * factorSum
			if math.Abs(float64(scaledInitial)) < math.Abs(float64(remFree)) {
				remFree = scaledInitial
			}
		}

		// Step 4c: Distribute remaining free space proportional to flex factors.
		if remFree != 0 {
			if growing && factorSum > 0 {
				for _, it := range items {
					if !it.Frozen {
						it.TargetMainSize = it.FlexBaseSize + remFree*(it.FlexGrow/factorSum)
					}
				}
			} else if !growing && scaledShrinkSum > 0 {
				for _, it := range items {
					if !it.Frozen {
						ratio := (it.FlexShrink * it.FlexBaseSize) / scaledShrinkSum
						it.TargetMainSize = it.FlexBaseSize - float32(math.Abs(float64(remFree)))*ratio
					}
				}
			} else {
				for _, it := range items {
					if !it.Frozen {
						it.TargetMainSize = it.FlexBaseSize
					}
				}
			}
		} else {
			for _, it := range items {
				if !it.Frozen {
					it.TargetMainSize = it.FlexBaseSize
				}
			}
		}

		// Step 4d: Fix min/max violations.
		var totalViolation float32
		for _, it := range items {
			if it.Frozen {
				continue
			}
			it.MinViolation = false
			it.MaxViolation = false
			clamped := it.TargetMainSize
			if !math.IsInf(float64(it.MaxMain), 1) && clamped > it.MaxMain {
				clamped = it.MaxMain
			}
			if clamped < it.MinMain {
				clamped = it.MinMain
			}
			if clamped < 0 {
				clamped = 0
			}
			diff := clamped - it.TargetMainSize
			if diff > 1e-5 {
				it.MinViolation = true
			} else if diff < -1e-5 {
				it.MaxViolation = true
			}
			totalViolation += diff
			it.TargetMainSize = clamped
		}

		// Step 4e: Freeze over-constrained items.
		for _, it := range items {
			if it.Frozen {
				continue
			}
			switch {
			case totalViolation > 1e-5:
				if it.MinViolation {
					it.Frozen = true
				}
			case totalViolation < -1e-5:
				if it.MaxViolation {
					it.Frozen = true
				}
			default:
				it.Frozen = true
			}
		}
	}
}

// DistributeSpace computes initial leading offset and extra gap between N items
// (or lines/tracks) given freeSpace and a normalized alignment mode.
//
// Alignment mode codes:
//
//	0 = start / flex-start / normal / stretch
//	1 = end / flex-end
//	2 = center
//	3 = space-between
//	4 = space-around
//	5 = space-evenly
func DistributeSpace(mode uint8, count int, freeSpace float32, isReverse bool) (leadOffset, betweenOffset float32) {
	if count <= 0 {
		return 0, 0
	}
	switch mode {
	case 0: // start
		if isReverse {
			return freeSpace, 0
		}
		return 0, 0
	case 1: // end
		if isReverse {
			return 0, 0
		}
		return freeSpace, 0
	case 2: // center
		return freeSpace * 0.5, 0
	case 3: // space-between
		if freeSpace <= 0 || count == 1 {
			// CSS Box Alignment §6.3 fallback for space-between is flex-start.
			if isReverse {
				return freeSpace, 0
			}
			return 0, 0
		}
		return 0, freeSpace / float32(count-1)
	case 4: // space-around
		if freeSpace <= 0 {
			// CSS Box Alignment §6.3 fallback for space-around is center.
			return freeSpace * 0.5, 0
		}
		perItem := freeSpace / float32(count)
		return perItem * 0.5, perItem
	case 5: // space-evenly
		if freeSpace <= 0 {
			// CSS Box Alignment §6.3 fallback for space-evenly is center.
			return freeSpace * 0.5, 0
		}
		slot := freeSpace / float32(count+1)
		return slot, slot
	default:
		return 0, 0
	}
}
