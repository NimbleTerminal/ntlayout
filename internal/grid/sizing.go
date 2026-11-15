// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package grid

import (
	"cmp"
	"math"
	"slices"

	"nimbleterminal.dev/ntlayout/internal/flex"
)

const inf float32 = float32(math.MaxFloat32)

func isInf(v float32) bool {
	return v >= inf*0.5 || math.IsInf(float64(v), 1)
}

// SizingItem supplies the intrinsic size contributions of one grid item along a
// single axis for W3C CSS Grid Level 1 §11.5–11.7 track sizing.
type SizingItem struct {
	Start int
	End   int

	// AutoMinContribution is the CSS §6.6 automatic minimum size contribution
	// (outer size including item margins), used for "auto" minimum track sizing.
	AutoMinContribution float32
	// MinContentContribution is the item's outer min-content size.
	MinContentContribution float32
	// MaxContentContribution is the item's outer max-content size.
	MaxContentContribution float32
}

// Track holds the solved base size, growth limit, and position of one grid track.
type Track struct {
	Func          TrackFunc
	BaseSize      float32
	GrowthLimit   float32 // inf when unbounded during §11.4–11.5
	FitLimit      float32 // resolved limit for fit-content(limit)
	Offset        float32 // offset from container content-box start
	FinalSize     float32
	IncurredDelta float32
	PlannedDelta  float32
}

// SizeTracks executes W3C CSS Grid Level 1 §11.4–11.8 on one axis:
//  1. §11.4 Initialize Track Sizes
//  2. §11.5 Resolve Intrinsic Track Sizes (span 1, then span >= 2 non-flex, then span >= 2 flex)
//  3. §11.6 Maximize Tracks
//  4. §11.7 Expand Flexible Tracks ("fr" sizing & "find the size of an fr")
//  5. §11.8 Stretch "auto" Tracks
//  6. Compute Track.Offset and total grid breadth with alignment distribution.
//
// sizingMode: 0 = Definite(innerSize), 1 = MinContent, 2 = MaxContent (or auto indefinite).
func SizeTracks(
	defs []TrackFunc,
	items []SizingItem,
	innerSize float32,
	hasDefiniteInner bool,
	sizingMode uint8,
	gap float32,
	alignMode uint8, // flex.DistributeSpace code; stretchTracks controls §11.8
	stretchAutoTracks bool,
) (tracks []Track, usedContentExtent float32) {
	n := len(defs)
	if n == 0 {
		return nil, 0
	}
	tracks = make([]Track, n)

	// Count active (non-collapsed) gaps between tracks.
	spanGaps := func(start, end int) float32 {
		active := 0
		for i := start; i < end && i < n; i++ {
			if !defs[i].Collapsed {
				active++
			}
		}
		if active <= 1 {
			return 0
		}
		return float32(active-1) * gap
	}
	totalGaps := spanGaps(0, n)

	// §11.4 Initialize Track Sizes.
	for i, d := range defs {
		tr := &tracks[i]
		tr.Func = d
		if d.Collapsed {
			tr.BaseSize = 0
			tr.GrowthLimit = 0
			continue
		}
		// Min track sizing function:
		if v, ok := d.Min.ResolveDefinite(innerSize, hasDefiniteInner); ok {
			tr.BaseSize = v
		} else {
			// Intrinsic min (auto, min-content, max-content, or % against indefinite -> auto)
			tr.BaseSize = 0
		}

		// Max track sizing function:
		if v, ok := d.Max.ResolveDefinite(innerSize, hasDefiniteInner); ok {
			tr.GrowthLimit = v
		} else if d.Max.Kind == BreadthFitContent {
			if d.Max.Pct {
				if hasDefiniteInner {
					tr.FitLimit = max32(0, innerSize*d.Max.Value*0.01)
					tr.GrowthLimit = inf
				} else {
					tr.FitLimit = inf
					tr.GrowthLimit = inf
				}
			} else {
				tr.FitLimit = max32(0, d.Max.Value)
				tr.GrowthLimit = inf
			}
		} else {
			// auto, min-content, max-content, fr, or % against indefinite -> infinity initially
			tr.GrowthLimit = inf
		}
		if tr.GrowthLimit < tr.BaseSize {
			tr.GrowthLimit = tr.BaseSize
		}
	}

	effMinKind := func(tr *Track) BreadthKind {
		if tr.Func.Min.Kind == BreadthPercent && !hasDefiniteInner {
			return BreadthAuto
		}
		return tr.Func.Min.Kind
	}
	effMaxKind := func(tr *Track) BreadthKind {
		if tr.Func.Max.Kind == BreadthPercent && !hasDefiniteInner {
			return BreadthAuto
		}
		return tr.Func.Max.Kind
	}
	hasIntrinsicMin := func(tr *Track) bool {
		if tr.Func.Collapsed {
			return false
		}
		k := effMinKind(tr)
		return k == BreadthAuto || k == BreadthMinContent || k == BreadthMaxContent
	}
	hasIntrinsicMax := func(tr *Track) bool {
		if tr.Func.Collapsed {
			return false
		}
		k := effMaxKind(tr)
		return k == BreadthAuto || k == BreadthMinContent || k == BreadthMaxContent || k == BreadthFitContent
	}
	spansFlex := func(it SizingItem) bool {
		for i := it.Start; i < it.End && i < n; i++ {
			if !tracks[i].Func.Collapsed && tracks[i].Func.Max.IsFlexible() {
				return true
			}
		}
		return false
	}

	useMaxForAutoMin := (!hasDefiniteInner && sizingMode == 2)

	// §11.5 Step 2: Size tracks to fit non-spanning items (span == 1).
	for _, it := range items {
		if it.End-it.Start != 1 || it.Start < 0 || it.Start >= n {
			continue
		}
		tr := &tracks[it.Start]
		if tr.Func.Collapsed {
			continue
		}
		switch effMinKind(tr) {
		case BreadthMinContent:
			tr.BaseSize = max32(tr.BaseSize, it.MinContentContribution)
		case BreadthMaxContent:
			tr.BaseSize = max32(tr.BaseSize, it.MaxContentContribution)
		case BreadthAuto:
			if useMaxForAutoMin && !tr.Func.Max.IsFlexible() {
				tr.BaseSize = max32(tr.BaseSize, it.MaxContentContribution)
			} else {
				tr.BaseSize = max32(tr.BaseSize, it.AutoMinContribution)
			}
		}

		switch effMaxKind(tr) {
		case BreadthMinContent:
			v := it.MinContentContribution
			if isInf(tr.GrowthLimit) {
				tr.GrowthLimit = v
			} else {
				tr.GrowthLimit = max32(tr.GrowthLimit, v)
			}
		case BreadthMaxContent, BreadthAuto:
			v := it.MaxContentContribution
			if isInf(tr.GrowthLimit) {
				tr.GrowthLimit = v
			} else {
				tr.GrowthLimit = max32(tr.GrowthLimit, v)
			}
		case BreadthFitContent:
			v := min32(it.MaxContentContribution, tr.FitLimit)
			if isInf(tr.GrowthLimit) {
				tr.GrowthLimit = v
			} else {
				tr.GrowthLimit = max32(tr.GrowthLimit, v)
			}
		}
		if tr.GrowthLimit < tr.BaseSize {
			tr.GrowthLimit = tr.BaseSize
		}
	}

	// Clamp any remaining infinite growth limits on span-1 intrinsic tracks that had 0 items?
	// No: CSS Grid §11.5 leaves unpopulated intrinsic GrowthLimit = inf until Step 5!

	// Collect spanning items (span >= 2) sorted by ascending span length.
	var spanNonFlex, spanWithFlex []SizingItem
	for _, it := range items {
		if it.Start < 0 || it.End > n || it.End-it.Start < 2 {
			continue
		}
		if spansFlex(it) {
			spanWithFlex = append(spanWithFlex, it)
		} else {
			spanNonFlex = append(spanNonFlex, it)
		}
	}
	sortBySpan := func(list []SizingItem) {
		slices.SortStableFunc(list, func(a, b SizingItem) int {
			return cmp.Compare(a.End-a.Start, b.End-b.Start)
		})
	}
	sortBySpan(spanNonFlex)
	sortBySpan(spanWithFlex)

	// Helper implementing CSS Grid §11.5.1 "Distributing Extra Space Across Spanned Tracks".
	distributeBatch := func(
		batch []SizingItem,
		forBase bool,
		contribFn func(SizingItem) float32,
		filterFn func(*Track) bool,
		onlyFlex bool,
	) {
		if len(batch) == 0 {
			return
		}
		for i := range tracks {
			tracks[i].PlannedDelta = 0
		}
		for _, it := range batch {
			// Sum current sizes of all spanned tracks + spanned gaps.
			var spannedSum float32
			var affected []int
			for idx := it.Start; idx < it.End; idx++ {
				tr := &tracks[idx]
				if tr.Func.Collapsed {
					continue
				}
				if forBase {
					spannedSum += tr.BaseSize
				} else {
					if isInf(tr.GrowthLimit) {
						spannedSum += tr.BaseSize
					} else {
						spannedSum += tr.GrowthLimit
					}
				}
				if onlyFlex && !tr.Func.Max.IsFlexible() {
					continue
				}
				if filterFn(tr) {
					affected = append(affected, idx)
				}
			}
			extra := contribFn(it) - spannedSum - spanGaps(it.Start, it.End)
			if extra <= 0 || len(affected) == 0 {
				continue
			}

			for _, idx := range affected {
				tracks[idx].IncurredDelta = 0
			}
			frozen := make([]bool, len(affected))
			rem := extra
			for rem > 1e-4 {
				unfrozen := 0
				for k, idx := range affected {
					if !frozen[k] {
						_ = idx
						unfrozen++
					}
				}
				if unfrozen == 0 {
					break
				}
				share := rem / float32(unfrozen)
				cappedAny := false
				for k, idx := range affected {
					if frozen[k] {
						continue
					}
					tr := &tracks[idx]
					limit := inf
					if forBase {
						// Base size growth is bounded by finite GrowthLimit (or FitLimit for fit-content).
						if effMaxKind(tr) == BreadthFitContent {
							limit = tr.FitLimit
						} else if !isInf(tr.GrowthLimit) {
							limit = tr.GrowthLimit
						}
					} else if effMaxKind(tr) == BreadthFitContent {
						limit = tr.FitLimit
					}
					curVal := tr.BaseSize
					if !forBase && !isInf(tr.GrowthLimit) {
						curVal = tr.GrowthLimit
					}
					room := limit - (curVal + tr.IncurredDelta)
					if !isInf(limit) && room < share-1e-5 {
						if room > 0 {
							tr.IncurredDelta += room
							rem -= room
						}
						frozen[k] = true
						cappedAny = true
					}
				}
				if !cappedAny {
					for k, idx := range affected {
						if !frozen[k] {
							tracks[idx].IncurredDelta += share
						}
					}
					rem = 0
					break
				}
			}
			// If all affected tracks hit their GrowthLimit during base distribution and
			// rem > 0 remains, CSS Grid §11.5.1 distributes the remainder beyond limits
			// equally across affected tracks (except fit-content beyond FitLimit).
			if rem > 1e-4 && forBase {
				eligible := 0
				for _, idx := range affected {
					if effMaxKind(&tracks[idx]) != BreadthFitContent {
						eligible++
					}
				}
				if eligible > 0 {
					share := rem / float32(eligible)
					for _, idx := range affected {
						if effMaxKind(&tracks[idx]) != BreadthFitContent {
							tracks[idx].IncurredDelta += share
						}
					}
				}
			}

			for _, idx := range affected {
				if tracks[idx].IncurredDelta > tracks[idx].PlannedDelta {
					tracks[idx].PlannedDelta = tracks[idx].IncurredDelta
				}
			}
		}

		for i := range tracks {
			tr := &tracks[i]
			if tr.PlannedDelta <= 0 {
				continue
			}
			if forBase {
				tr.BaseSize += tr.PlannedDelta
				if tr.GrowthLimit < tr.BaseSize {
					tr.GrowthLimit = tr.BaseSize
				}
			} else {
				if isInf(tr.GrowthLimit) {
					tr.GrowthLimit = tr.BaseSize + tr.PlannedDelta
				} else {
					tr.GrowthLimit += tr.PlannedDelta
				}
			}
		}
	}

	// §11.5 Step 3: Increase sizes to accommodate spanning items not crossing flexible tracks, grouped by span count.
	runSpanPhases := func(group []SizingItem, onlyFlex bool) {
		// 1. Intrinsic minimums (auto)
		distributeBatch(group, true, func(it SizingItem) float32 {
			if useMaxForAutoMin && !onlyFlex {
				return it.MaxContentContribution
			}
			return it.AutoMinContribution
		}, func(tr *Track) bool { return hasIntrinsicMin(tr) }, onlyFlex)

		// 2. Content-based minimums (min-content / max-content)
		distributeBatch(group, true, func(it SizingItem) float32 {
			return it.MinContentContribution
		}, func(tr *Track) bool {
			k := effMinKind(tr)
			return k == BreadthMinContent || k == BreadthMaxContent
		}, onlyFlex)

		// 3. Max-content minimums
		distributeBatch(group, true, func(it SizingItem) float32 {
			return it.MaxContentContribution
		}, func(tr *Track) bool {
			return effMinKind(tr) == BreadthMaxContent
		}, onlyFlex)

		if onlyFlex {
			return
		}

		// 4. Intrinsic maximums (growth limits)
		distributeBatch(group, false, func(it SizingItem) float32 {
			return it.MinContentContribution
		}, func(tr *Track) bool {
			return hasIntrinsicMax(tr)
		}, false)

		// 5. Max-content maximums (auto / max-content / fit-content)
		distributeBatch(group, false, func(it SizingItem) float32 {
			return it.MaxContentContribution
		}, func(tr *Track) bool {
			k := effMaxKind(tr)
			return k == BreadthAuto || k == BreadthMaxContent || k == BreadthFitContent
		}, false)
	}

	for s := 0; s < len(spanNonFlex); {
		curSpan := spanNonFlex[s].End - spanNonFlex[s].Start
		e := s + 1
		for e < len(spanNonFlex) && (spanNonFlex[e].End-spanNonFlex[e].Start) == curSpan {
			e++
		}
		runSpanPhases(spanNonFlex[s:e], false)
		s = e
	}

	// §11.5 Step 4: Spanning items crossing flexible tracks distribute ONLY to flexible tracks' intrinsic minimums.
	if len(spanWithFlex) > 0 {
		runSpanPhases(spanWithFlex, true)
	}

	// §11.5 Step 5: Replace any remaining infinite growth limits with BaseSize.
	for i := range tracks {
		if isInf(tracks[i].GrowthLimit) {
			tracks[i].GrowthLimit = tracks[i].BaseSize
		}
		if tracks[i].GrowthLimit < tracks[i].BaseSize {
			tracks[i].GrowthLimit = tracks[i].BaseSize
		}
	}

	// §11.6 Maximize Tracks: grow BaseSize up to GrowthLimit within available free space.
	var baseSum float32
	for i := range tracks {
		baseSum += tracks[i].BaseSize
	}
	if !hasDefiniteInner {
		if sizingMode != 1 { // MaxContent or auto-sized indefinite: maximize up to GrowthLimit
			for i := range tracks {
				tracks[i].BaseSize = tracks[i].GrowthLimit
			}
		}
	} else {
		free := innerSize - baseSum - totalGaps
		if free > 0 {
			growTracksTowardLimits(tracks, free)
		}
	}

	// §11.7 Expand Flexible Tracks ("fr").
	hasFlex := false
	for i := range tracks {
		if !tracks[i].Func.Collapsed && tracks[i].Func.Max.IsFlexible() {
			hasFlex = true
			break
		}
	}
	if hasFlex {
		if hasDefiniteInner {
			allIdx := make([]int, n)
			for i := range n {
				allIdx[i] = i
			}
			frSize := findFrSize(tracks, allIdx, innerSize-totalGaps)
			for i := range tracks {
				if !tracks[i].Func.Collapsed && tracks[i].Func.Max.IsFlexible() {
					cand := tracks[i].Func.Max.Value * frSize
					if cand > tracks[i].BaseSize {
						tracks[i].BaseSize = cand
					}
				}
			}
		} else if sizingMode != 1 {
			// Indefinite free space (MaxContent): CSS Grid §11.7 computes used flex fraction as max over:
			//  - each flexible track: BaseSize / max(flexFactor, 1)
			//  - each item crossing a flexible track: findFrSize(spannedTracks, item.MaxContentContribution - spanGaps)
			var usedFr float32
			for i := range tracks {
				tr := &tracks[i]
				if !tr.Func.Collapsed && tr.Func.Max.IsFlexible() {
					denom := max32(1, tr.Func.Max.Value)
					if q := tr.BaseSize / denom; q > usedFr {
						usedFr = q
					}
				}
			}
			for _, it := range items {
				if !spansFlex(it) {
					continue
				}
				sub := make([]int, 0, it.End-it.Start)
				for k := it.Start; k < it.End && k < n; k++ {
					sub = append(sub, k)
				}
				q := findFrSize(tracks, sub, it.MaxContentContribution-spanGaps(it.Start, it.End))
				if q > usedFr {
					usedFr = q
				}
			}
			for i := range tracks {
				if !tracks[i].Func.Collapsed && tracks[i].Func.Max.IsFlexible() {
					cand := tracks[i].Func.Max.Value * usedFr
					if cand > tracks[i].BaseSize {
						tracks[i].BaseSize = cand
					}
				}
			}
		}
	}

	// §11.8 Stretch "auto" Tracks when alignment is normal or stretch and free space > 0.
	if hasDefiniteInner && stretchAutoTracks {
		var curSum float32
		autoCount := 0
		for i := range tracks {
			curSum += tracks[i].BaseSize
			if !tracks[i].Func.Collapsed && effMaxKind(&tracks[i]) == BreadthAuto {
				autoCount++
			}
		}
		free := innerSize - curSum - totalGaps
		if free > 0 && autoCount > 0 {
			add := free / float32(autoCount)
			for i := range tracks {
				if !tracks[i].Func.Collapsed && effMaxKind(&tracks[i]) == BreadthAuto {
					tracks[i].BaseSize += add
				}
			}
		}
	}

	// Compute FinalSize and Offsets with content-distribution alignment (§10.5).
	activeIndices := make([]int, 0, n)
	var tracksSum float32
	for i := range tracks {
		tracks[i].FinalSize = tracks[i].BaseSize
		tracksSum += tracks[i].FinalSize
		if !tracks[i].Func.Collapsed {
			activeIndices = append(activeIndices, i)
		}
	}
	usedContentExtent = tracksSum + totalGaps

	var lead, between float32
	if hasDefiniteInner && len(activeIndices) > 0 {
		free := innerSize - usedContentExtent
		lead, between = flex.DistributeSpace(alignMode, len(activeIndices), free, false)
	}

	pos := lead
	activeSeen := 0
	for i := range tracks {
		tracks[i].Offset = pos
		if tracks[i].Func.Collapsed {
			continue
		}
		pos += tracks[i].FinalSize
		activeSeen++
		if activeSeen < len(activeIndices) {
			pos += gap + between
		}
	}
	return tracks, usedContentExtent
}

// growTracksTowardLimits distributes positive free space equally across tracks
// whose BaseSize < GrowthLimit until either free space is exhausted or all tracks
// reach their GrowthLimit (§11.6).
func growTracksTowardLimits(tracks []Track, free float32) {
	rem := free
	for rem > 1e-4 {
		growable := 0
		for i := range tracks {
			if tracks[i].GrowthLimit-tracks[i].BaseSize > 1e-5 {
				growable++
			}
		}
		if growable == 0 {
			return
		}
		share := rem / float32(growable)
		capped := false
		for i := range tracks {
			room := tracks[i].GrowthLimit - tracks[i].BaseSize
			if room <= 1e-5 {
				continue
			}
			if room < share-1e-5 {
				tracks[i].BaseSize = tracks[i].GrowthLimit
				rem -= room
				capped = true
			}
		}
		if !capped {
			for i := range tracks {
				if tracks[i].GrowthLimit-tracks[i].BaseSize > 1e-5 {
					tracks[i].BaseSize += share
				}
			}
			return
		}
	}
}

// findFrSize implements W3C CSS Grid Level 1 §11.7.1 "Find the Size of an fr".
func findFrSize(tracks []Track, indices []int, spaceToFill float32) float32 {
	if spaceToFill <= 0 {
		return 0
	}
	inelastic := make([]bool, len(indices))
	for k, idx := range indices {
		tr := &tracks[idx]
		if tr.Func.Collapsed || !tr.Func.Max.IsFlexible() || tr.Func.Max.Value <= 0 {
			inelastic[k] = true
		}
	}

	for {
		leftover := spaceToFill
		var flexFactorSum float32
		anyFlex := false
		for k, idx := range indices {
			if inelastic[k] {
				leftover -= tracks[idx].BaseSize
			} else {
				anyFlex = true
				flexFactorSum += tracks[idx].Func.Max.Value
			}
		}
		if !anyFlex || leftover <= 0 {
			return 0
		}
		denom := max32(1, flexFactorSum)
		hypoFr := leftover / denom

		frozeAny := false
		for k, idx := range indices {
			if inelastic[k] {
				continue
			}
			tr := &tracks[idx]
			if tr.Func.Max.Value*hypoFr < tr.BaseSize-1e-4 {
				inelastic[k] = true
				frozeAny = true
			}
		}
		if !frozeAny {
			return hypoFr
		}
	}
}

// SpanBounds returns the starting offset and spanned size across tracks [start, end)
// given the inter-track gap (plus any distributed alignment space implicitly reflected
// in Track.Offset!).
func SpanBounds(tracks []Track, start, end int) (offset, size float32) {
	if len(tracks) == 0 || start < 0 || end <= start || start >= len(tracks) {
		return 0, 0
	}
	if end > len(tracks) {
		end = len(tracks)
	}
	offset = tracks[start].Offset
	last := tracks[end-1]
	size = (last.Offset + last.FinalSize) - offset
	if size < 0 {
		size = 0
	}
	return offset, size
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
