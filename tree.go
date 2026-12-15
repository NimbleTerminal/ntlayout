// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"fmt"
	"math"
	"slices"
)

// NodeID uniquely identifies a node within a [Tree]. Zero (NodeID(0)) is a valid
// node identifier so slice-indexed custom trees can map index 0 directly.
type NodeID uint32

// NoNode is the sentinel value for an absent parent or invalid NodeID.
const NoNode NodeID = ^NodeID(0)

// AvailKind classifies the available space constraint passed into layout or a
// [MeasureFunc].
type AvailKind uint8

const (
	AvailDefinite   AvailKind = iota // Definite(Value), Value >= 0 and finite
	AvailMinContent                  // intrinsic min-content sizing probe
	AvailMaxContent                  // intrinsic max-content sizing probe
)

func (k AvailKind) String() string {
	switch k {
	case AvailDefinite:
		return "definite"
	case AvailMinContent:
		return "min-content"
	case AvailMaxContent:
		return "max-content"
	default:
		return fmt.Sprintf("avail(%d)", uint8(k))
	}
}

// AvailableSpace describes space available to a node along one axis: either a
// finite non-negative length or an intrinsic min-content / max-content probe.
type AvailableSpace struct {
	Kind  AvailKind
	Value float32
}

// Definite constructs a definite AvailableSpace of n abstract units.
func Definite(n float32) AvailableSpace {
	return AvailableSpace{Kind: AvailDefinite, Value: n}
}

// AvailMin constructs a min-content AvailableSpace constraint.
func AvailMin() AvailableSpace { return AvailableSpace{Kind: AvailMinContent} }

// AvailMax constructs a max-content AvailableSpace constraint.
func AvailMax() AvailableSpace { return AvailableSpace{Kind: AvailMaxContent} }

// IsDefinite reports whether a carries a definite length.
func (a AvailableSpace) IsDefinite() bool { return a.Kind == AvailDefinite }

// ToOption returns Some(a.Value) when Definite, or None otherwise.
func (a AvailableSpace) ToOption() Option[float32] {
	if a.Kind == AvailDefinite {
		return Some(a.Value)
	}
	return None[float32]()
}

func (a AvailableSpace) String() string {
	if a.Kind == AvailDefinite {
		return fmt.Sprintf("definite(%g)", a.Value)
	}
	return a.Kind.String()
}

// MeasureFunc computes the intrinsic content-box size of a leaf node in abstract
// float32 units.
//
// MeasureFunc may be invoked multiple times per layout pass with varying
// constraints (e.g. MinContent, MaxContent, Definite(w)). Implementations MUST
// be pure and deterministic for a given (known, avail) pair. Enable
// [Options.CheckDeterminism] during testing to trap non-deterministic callbacks.
//
// The solver guarantees it never passes NaN, Inf, or negative definite space into
// a MeasureFunc.
type MeasureFunc func(known Size[Option[float32]], avail Size[AvailableSpace]) Size[float32]

// BaselineFunc returns the vertical offset from a leaf node's content-box top
// edge to its first text baseline when laid out at the given content-box size.
// When nil, baseline alignment falls back to the bottom of the node's box per CSS.
type BaselineFunc func(contentSize Size[float32]) float32

// NumCacheSlots is the number of intrinsic sizing cache slots per node
// (matching Taffy's 9-slot ComputeSize partition).
const NumCacheSlots = 9

// SizeCacheEntry caches one intrinsic sizing probe result for a node.
type SizeCacheEntry struct {
	Known     Size[Option[float32]]
	Parent    Size[Option[float32]]
	Available Size[AvailableSpace]
	Output    Size[float32]
	Baseline  Option[float32]
	Valid     bool
}

// LayoutCacheEntry caches the full PerformLayout pass inputs for a node. If a
// subsequent layout pass requests the exact same (Known, Parent, Available) and
// the node is clean, its subtree is skipped entirely.
type LayoutCacheEntry struct {
	Known     Size[Option[float32]]
	Parent    Size[Option[float32]]
	Available Size[AvailableSpace]
	Valid     bool
}

// Cache holds per-node memoized sizing and layout entries without heap allocation.
type Cache struct {
	Final LayoutCacheEntry
	Sizes [NumCacheSlots]SizeCacheEntry
	Empty bool
}

// Clear invalidates all cached layout and sizing entries on c.
func (c *Cache) Clear() {
	if c.Empty {
		return
	}
	*c = Cache{Empty: true}
}

// CacheSlotIndex maps (knownDimensions, availableSpace) to a deterministic slot
// in [0, NumCacheSlots), following Taffy's 9-slot partition:
//   - 0:    knownW && knownH
//   - 1..2: knownW && !knownH (availH == MinContent ? 2 : 1)
//   - 3..4: !knownW && knownH (availW == MinContent ? 4 : 3)
//   - 5..8: !knownW && !knownH (4 combinations of availW/availH MinContent vs Definite/MaxContent)
func CacheSlotIndex(known Size[Option[float32]], avail Size[AvailableSpace]) int {
	hasW := known.Width.IsSome()
	hasH := known.Height.IsSome()
	switch {
	case hasW && hasH:
		return 0
	case hasW && !hasH:
		if avail.Height.Kind == AvailMinContent {
			return 2
		}
		return 1
	case !hasW && hasH:
		if avail.Width.Kind == AvailMinContent {
			return 4
		}
		return 3
	default:
		wMin := avail.Width.Kind == AvailMinContent
		hMin := avail.Height.Kind == AvailMinContent
		switch {
		case !wMin && !hMin:
			return 5
		case !wMin && hMin:
			return 6
		case wMin && !hMin:
			return 7
		default:
			return 8
		}
	}
}

// NodeState bundles per-node layout outputs, memoization cache, and dirty state.
// Custom [Tree] implementations can embed a single NodeState field on each of
// their domain nodes and return &node.State from Tree.NodeState(id).
type NodeState struct {
	// Unrounded holds the exact float32 geometry computed by ComputeLayout.
	Unrounded Layout
	// Final holds the geometry read by callers and backends; initialized to
	// Unrounded by ComputeLayout and snapped idempotently by round.ToGrid.
	Final Layout
	// Cache memoizes intermediate sizing probes and final subtree layout.
	Cache Cache
	// Dirty indicates this node or one of its descendants changed since the last
	// ComputeLayout pass.
	Dirty bool
}

// Tree is the minimal node-hierarchy contract required by [ComputeLayout],
// [Debug], and grid rounding.
//
// Callers may use [NewTree] (an arena-backed implementation) or implement Tree
// directly over Bubble Tea component trees, HTML ASTs, or Nebula graph structures
// without copying nodes.
type Tree interface {
	// Children returns the ordered child NodeIDs of id. The returned slice is
	// treated as read-only by the solver.
	Children(id NodeID) []NodeID
	// Style returns a pointer to id's layout Style.
	Style(id NodeID) *Style
	// Measure returns id's intrinsic leaf measurement callback, or nil for containers.
	Measure(id NodeID) MeasureFunc
	// Baseline returns id's optional first-baseline callback, or nil for CSS default.
	Baseline(id NodeID) BaselineFunc
	// NodeState returns a pointer to id's mutable layout/cache/dirty state.
	NodeState(id NodeID) *NodeState
}

// ParentTree is an optional extension interface on [Tree] enabling O(depth)
// [MarkDirty] ancestor invalidation and [AbsoluteLayout] queries without a root scan.
// [ArenaTree] implements ParentTree natively.
type ParentTree interface {
	Tree
	Parent(id NodeID) (NodeID, bool)
}

// VolumetricStyle is a reserved placeholder for future 3D volumetric (x/y/z)
// layout extensions (out of scope for v1; see SPEC.md §2.2 and DECISIONS.md D9).
type VolumetricStyle struct {
	Depth    Dimension
	MinDepth Dimension
	MaxDepth Dimension
	GapZ     Dimension
}

// VolumetricTree is a reserved extension hook so a future volumetric solver can
// share [Tree] and the "ntlayout" spec envelope without breaking v1 callers.
type VolumetricTree interface {
	Tree
	VolumetricStyle(id NodeID) *VolumetricStyle
}

// When represents a viewport media condition on a node [Breakpoint]. Bounds are
// inclusive and combined with logical AND against the root viewport's definite size.
type When struct {
	MinWidth  Option[Dimension]
	MaxWidth  Option[Dimension]
	MinHeight Option[Dimension]
	MaxHeight Option[Dimension]
}

// Breakpoint attaches a viewport-conditional shallow style patch to a node for
// declarative spec loading and round-trip serialization.
type Breakpoint struct {
	When  When
	Apply func(dst *Style) // compiled style patch applied when When matches
	Raw   map[string]any   // preserved canonical property map for lossless spec round-trip
}

// NodeMeta stores declarative spec metadata (node ID, leaf slot name, and
// breakpoints) alongside a node in [ArenaTree] so Go builders and spec loaders
// produce identical round-trippable trees while keeping [Tree] lean.
type NodeMeta struct {
	ID            string
	Slot          string
	Breakpoints   []Breakpoint
	VarRefs       map[string]string // base property -> "$var" token for lossless spec round-trip
	ActiveVarRefs map[string]string // post-breakpoint property -> "$var" token currently active
}

type arenaNode struct {
	style    Style
	base     Style // base style before responsive breakpoint evaluation
	hasBase  bool
	measure  MeasureFunc
	baseline BaselineFunc
	parent   NodeID
	children []NodeID
	state    NodeState
	meta     NodeMeta
}

// UnitScaler converts a parsed length [Dimension] into the active surface's
// abstract layout units (for example scaling `px` or `m` into terminal `ch`/`row`
// cells in `term.ValidateAndScaleTree`, or scaling `ch`/`row`/`m` into logical
// pixels in `px.ValidateAndScaleTree`).
//
// When registered on an [ArenaTree] via [ArenaTree.SetUnitScaler], responsive
// `$var` rebinding and breakpoint evaluation automatically validate and scale
// newly parsed dimensions using the same surface unit policy.
type UnitScaler func(d Dimension, isHorizontal bool) (Dimension, error)

// ResponsiveRebuilder re-applies active responsive state (such as live `$vars`
// and any previously evaluated viewport breakpoints) after surface unit policy
// validation/scaling on an [ArenaTree].
type ResponsiveRebuilder func(tree *ArenaTree, root NodeID) error

// ScaleStyle validates and scales all length dimensions on s using scaler.
// flexBasisHoriz reports whether s.FlexBasis resolves along the horizontal axis
// (true when the parent is a row Flex container, or s.FlexDirection.IsRow() when
// s has no Flex parent).
func ScaleStyle(s Style, flexBasisHoriz bool, scaler UnitScaler) (Style, error) {
	if scaler == nil {
		return s, nil
	}
	var err error
	if s.Size.Width, err = scaler(s.Size.Width, true); err != nil {
		return s, err
	}
	if s.Size.Height, err = scaler(s.Size.Height, false); err != nil {
		return s, err
	}
	if s.MinSize.Width, err = scaler(s.MinSize.Width, true); err != nil {
		return s, err
	}
	if s.MinSize.Height, err = scaler(s.MinSize.Height, false); err != nil {
		return s, err
	}
	if s.MaxSize.Width, err = scaler(s.MaxSize.Width, true); err != nil {
		return s, err
	}
	if s.MaxSize.Height, err = scaler(s.MaxSize.Height, false); err != nil {
		return s, err
	}
	if s.FlexBasis, err = scaler(s.FlexBasis, flexBasisHoriz); err != nil {
		return s, err
	}
	if s.Gap.Width, err = scaler(s.Gap.Width, true); err != nil {
		return s, err
	}
	if s.Gap.Height, err = scaler(s.Gap.Height, false); err != nil {
		return s, err
	}
	if s.Padding, err = scaleEdgeDims(s.Padding, scaler); err != nil {
		return s, err
	}
	if s.Border, err = scaleEdgeDims(s.Border, scaler); err != nil {
		return s, err
	}
	if s.Margin, err = scaleEdgeDims(s.Margin, scaler); err != nil {
		return s, err
	}
	if s.Inset, err = scaleEdgeDims(s.Inset, scaler); err != nil {
		return s, err
	}
	if s.GridTemplateColumns, err = scaleGridTemplate(s.GridTemplateColumns, true, scaler); err != nil {
		return s, err
	}
	if s.GridTemplateRows, err = scaleGridTemplate(s.GridTemplateRows, false, scaler); err != nil {
		return s, err
	}
	if s.GridAutoColumns, err = scaleTrackList(s.GridAutoColumns, true, scaler); err != nil {
		return s, err
	}
	if s.GridAutoRows, err = scaleTrackList(s.GridAutoRows, false, scaler); err != nil {
		return s, err
	}
	return s, nil
}

// ValidateWhenUnits validates all configured bounds on w against scaler.
func ValidateWhenUnits(w When, scaler UnitScaler) error {
	if scaler == nil {
		return nil
	}
	if d, ok := w.MinWidth.Unwrap(); ok {
		if _, err := scaler(d, true); err != nil {
			return err
		}
	}
	if d, ok := w.MaxWidth.Unwrap(); ok {
		if _, err := scaler(d, true); err != nil {
			return err
		}
	}
	if d, ok := w.MinHeight.Unwrap(); ok {
		if _, err := scaler(d, false); err != nil {
			return err
		}
	}
	if d, ok := w.MaxHeight.Unwrap(); ok {
		if _, err := scaler(d, false); err != nil {
			return err
		}
	}
	return nil
}

// WhenMatches reports whether viewport vp satisfies all bounds on w after
// converting length dimensions with scaleFn (or 1:1 when scaleFn is nil).
func WhenMatches(w When, vp Size[float32], scaleFn func(d Dimension, isHorizontal bool) float32) bool {
	if scaleFn == nil {
		scaleFn = func(d Dimension, _ bool) float32 { return d.Value }
	}
	if minW, ok := w.MinWidth.Unwrap(); ok && vp.Width < scaleFn(minW, true)-1e-5 {
		return false
	}
	if maxW, ok := w.MaxWidth.Unwrap(); ok && vp.Width > scaleFn(maxW, true)+1e-5 {
		return false
	}
	if minH, ok := w.MinHeight.Unwrap(); ok && vp.Height < scaleFn(minH, false)-1e-5 {
		return false
	}
	if maxH, ok := w.MaxHeight.Unwrap(); ok && vp.Height > scaleFn(maxH, false)+1e-5 {
		return false
	}
	return true
}

// FlexAxes records which CSS Flexbox main-axis orientations a container can
// assume across its base style and responsive viewport breakpoints.
type FlexAxes struct {
	Horiz bool
	Vert  bool
}

// FlexAxisRule describes one viewport-conditional Display / FlexDirection patch
// on a container node.
type FlexAxisRule struct {
	When        When
	SetsDisplay bool
	Display     Display
	SetsDir     bool
	Dir         FlexDirection
}

// ChildBasisRule describes one viewport-conditional FlexBasis override on a child node.
type ChildBasisRule struct {
	When      When
	FlexBasis Dimension
}

// ParentFlexSchedule captures a parent container's base Display/FlexDirection
// and viewport-conditional FlexAxisRules, lazily computing and caching its
// reachable FlexAxes only when an axis-sensitive child FlexBasis requires it.
type ParentFlexSchedule struct {
	HasParent   bool
	BaseDisplay Display
	BaseDir     FlexDirection
	Rules       []FlexAxisRule
	ScaleFn     func(d Dimension, isHorizontal bool) float32

	axesComputed   bool
	axes           FlexAxes
	compiledParent []compiledAxisRule
	parentCompiled bool
}

// NewParentFlexSchedule constructs a lazy [ParentFlexSchedule] for a container node.
func NewParentFlexSchedule(
	baseDisplay Display,
	baseDir FlexDirection,
	rules []FlexAxisRule,
	scaleFn func(d Dimension, isHorizontal bool) float32,
) ParentFlexSchedule {
	sched := ParentFlexSchedule{
		HasParent:   true,
		BaseDisplay: baseDisplay,
		BaseDir:     baseDir,
		Rules:       rules,
		ScaleFn:     scaleFn,
	}
	if len(rules) == 0 {
		sched.axesComputed = true
		if baseDisplay == DisplayFlex {
			if baseDir.IsRow() {
				sched.axes = FlexAxes{Horiz: true}
			} else {
				sched.axes = FlexAxes{Vert: true}
			}
		}
	}
	return sched
}

func (p *ParentFlexSchedule) getCompiledRules() []compiledAxisRule {
	if p == nil || !p.HasParent {
		return nil
	}
	if !p.parentCompiled {
		p.compiledParent = compileAxisRules(p.Rules, p.ScaleFn)
		p.parentCompiled = true
	}
	return p.compiledParent
}

// EffectiveAxes returns which Flexbox main-axis orientations p can assume at
// any reachable non-negative viewport, computing and caching the result on
// first demand.
func (p *ParentFlexSchedule) EffectiveAxes() FlexAxes {
	if p == nil || !p.HasParent {
		return FlexAxes{}
	}
	if !p.axesComputed {
		p.axes = computeEffectiveFlexAxesCompiled(p.BaseDisplay, p.BaseDir, p.Rules, p.getCompiledRules)
		p.axesComputed = true
	}
	return p.axes
}

// ProbeBreakpointFlexPatches probes a compiled [Breakpoint.Apply] callback to
// detect whether it explicitly overrides Display, FlexDirection, and/or FlexBasis.
func ProbeBreakpointFlexPatches(bp Breakpoint) (rule FlexAxisRule, hasAxisRule bool, basis Dimension, setsBasis bool) {
	if bp.Apply == nil {
		return FlexAxisRule{}, false, Dimension{}, false
	}
	p1 := DefaultStyle()
	p1.Display = DisplayBlock
	p1.FlexDirection = FlexRow
	p1.FlexBasis = Auto()

	p2 := DefaultStyle()
	p2.Display = DisplayGrid
	p2.FlexDirection = FlexColumn
	p2.FlexBasis = BasisContent()

	bp.Apply(&p1)
	bp.Apply(&p2)

	setsDisp := p1.Display == p2.Display
	setsDir := p1.FlexDirection == p2.FlexDirection
	if setsDisp || setsDir {
		rule = FlexAxisRule{
			When:        bp.When,
			SetsDisplay: setsDisp,
			Display:     p1.Display,
			SetsDir:     setsDir,
			Dir:         p1.FlexDirection,
		}
		hasAxisRule = true
	}
	if p1.FlexBasis == p2.FlexBasis {
		basis = p1.FlexBasis
		setsBasis = true
	}
	return rule, hasAxisRule, basis, setsBasis
}

type scaledRect struct {
	startX, endX float32
	startY, endY float32
	xLo, xHi     int
	yLo, yHi     int
	empty        bool
}

type compiledAxisRule struct {
	rect        scaledRect
	setsDisplay bool
	display     Display
	setsDir     bool
	dir         FlexDirection
}

func compileScaledRect(w When, scaleFn func(d Dimension, isHorizontal bool) float32) scaledRect {
	if scaleFn == nil {
		scaleFn = func(d Dimension, _ bool) float32 { return d.Value }
	}
	posInf := float32(math.Inf(1))
	startX, endX := float32(0), posInf
	if minW, ok := w.MinWidth.Unwrap(); ok {
		t := scaleFn(minW, true) - 1e-5
		if !math.IsNaN(float64(t)) {
			if t > math.MaxFloat32 {
				return scaledRect{empty: true}
			}
			if t > startX {
				startX = t
			}
		}
	}
	if maxW, ok := w.MaxWidth.Unwrap(); ok {
		t := scaleFn(maxW, true) + 1e-5
		if !math.IsNaN(float64(t)) {
			if t < 0 {
				return scaledRect{empty: true}
			}
			if t < math.MaxFloat32 {
				if e := math.Nextafter32(t, posInf); e < endX {
					endX = e
				}
			}
		}
	}
	if startX >= endX {
		return scaledRect{empty: true}
	}

	startY, endY := float32(0), posInf
	if minH, ok := w.MinHeight.Unwrap(); ok {
		t := scaleFn(minH, false) - 1e-5
		if !math.IsNaN(float64(t)) {
			if t > math.MaxFloat32 {
				return scaledRect{empty: true}
			}
			if t > startY {
				startY = t
			}
		}
	}
	if maxH, ok := w.MaxHeight.Unwrap(); ok {
		t := scaleFn(maxH, false) + 1e-5
		if !math.IsNaN(float64(t)) {
			if t < 0 {
				return scaledRect{empty: true}
			}
			if t < math.MaxFloat32 {
				if e := math.Nextafter32(t, posInf); e < endY {
					endY = e
				}
			}
		}
	}
	if startY >= endY {
		return scaledRect{empty: true}
	}
	return scaledRect{
		startX: startX,
		endX:   endX,
		startY: startY,
		endY:   endY,
	}
}

func compileAxisRules(rules []FlexAxisRule, scaleFn func(d Dimension, isHorizontal bool) float32) []compiledAxisRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]compiledAxisRule, 0, len(rules))
	for _, r := range rules {
		rect := compileScaledRect(r.When, scaleFn)
		if rect.empty {
			continue
		}
		out = append(out, compiledAxisRule{
			rect:        rect,
			setsDisplay: r.SetsDisplay,
			display:     r.Display,
			setsDir:     r.SetsDir,
			dir:         r.Dir,
		})
	}
	return out
}

func indexRect(rect *scaledRect, xPts, yPts []float32) {
	rect.xLo, _ = slices.BinarySearch(xPts, rect.startX)
	if math.IsInf(float64(rect.endX), 1) {
		rect.xHi = len(xPts)
	} else {
		rect.xHi, _ = slices.BinarySearch(xPts, rect.endX)
	}
	rect.yLo, _ = slices.BinarySearch(yPts, rect.startY)
	if math.IsInf(float64(rect.endY), 1) {
		rect.yHi = len(yPts)
	} else {
		rect.yHi, _ = slices.BinarySearch(yPts, rect.endY)
	}
}

func findNextSlot(next []int, i int) int {
	root := i
	for next[root] != root {
		root = next[root]
	}
	for i != root {
		parent := next[i]
		next[i] = root
		i = parent
	}
	return root
}

// ComputeEffectiveFlexAxes evaluates which CSS Flexbox main-axis orientations
// (horizontal row vs vertical column) a container with (baseDisplay, baseDir)
// and rules can assume at any reachable non-negative viewport (width, height),
// accounting for overlapping breakpoint combinations and declaration precedence.
//
// All rule bounds are pre-scaled at most once (O(R) scaleFn invocations) into
// half-open float32 slabs and evaluated via reverse jump-painting so each
// Y-slab is painted at most once per X-slab.
func ComputeEffectiveFlexAxes(
	baseDisplay Display,
	baseDir FlexDirection,
	rules []FlexAxisRule,
	scaleFn func(d Dimension, isHorizontal bool) float32,
) FlexAxes {
	return computeEffectiveFlexAxesCompiled(baseDisplay, baseDir, rules, func() []compiledAxisRule {
		return compileAxisRules(rules, scaleFn)
	})
}

func computeEffectiveFlexAxesCompiled(
	baseDisplay Display,
	baseDir FlexDirection,
	rawRules []FlexAxisRule,
	getCompiled func() []compiledAxisRule,
) FlexAxes {
	if len(rawRules) == 0 {
		if baseDisplay != DisplayFlex {
			return FlexAxes{}
		}
		if baseDir.IsRow() {
			return FlexAxes{Horiz: true}
		}
		return FlexAxes{Vert: true}
	}
	canFlex := baseDisplay == DisplayFlex
	for _, r := range rawRules {
		if r.SetsDisplay && r.Display == DisplayFlex {
			canFlex = true
			break
		}
	}
	if !canFlex {
		return FlexAxes{}
	}

	compiled := slices.Clone(getCompiled())
	if len(compiled) == 0 {
		if baseDisplay != DisplayFlex {
			return FlexAxes{}
		}
		if baseDir.IsRow() {
			return FlexAxes{Horiz: true}
		}
		return FlexAxes{Vert: true}
	}

	canFlex = baseDisplay == DisplayFlex
	canHoriz := baseDir.IsRow()
	canVert := !baseDir.IsRow()
	anyNonFlex := baseDisplay != DisplayFlex
	for _, r := range compiled {
		if r.setsDisplay {
			if r.display == DisplayFlex {
				canFlex = true
			} else {
				anyNonFlex = true
			}
		}
		if r.setsDir {
			if r.dir.IsRow() {
				canHoriz = true
			} else {
				canVert = true
			}
		}
	}
	if !canFlex {
		return FlexAxes{}
	}
	if !anyNonFlex && (canHoriz != canVert) {
		return FlexAxes{Horiz: canHoriz, Vert: canVert}
	}

	xs := make([]float32, 1, 1+2*len(compiled))
	ys := make([]float32, 1, 1+2*len(compiled))
	xs[0] = 0
	ys[0] = 0
	for _, r := range compiled {
		if r.rect.startX > 0 {
			xs = append(xs, r.rect.startX)
		}
		if !math.IsInf(float64(r.rect.endX), 1) {
			xs = append(xs, r.rect.endX)
		}
		if r.rect.startY > 0 {
			ys = append(ys, r.rect.startY)
		}
		if !math.IsInf(float64(r.rect.endY), 1) {
			ys = append(ys, r.rect.endY)
		}
	}
	slices.Sort(xs)
	xPts := slices.Compact(xs)
	slices.Sort(ys)
	yPts := slices.Compact(ys)
	for i := range compiled {
		indexRect(&compiled[i].rect, xPts, yPts)
	}

	ky := len(yPts)
	disp := make([]Display, ky)
	dir := make([]FlexDirection, ky)
	nextDisp := make([]int, ky+1)
	nextDir := make([]int, ky+1)

	var axes FlexAxes
	for xi := range xPts {
		for y := 0; y < ky; y++ {
			disp[y] = baseDisplay
			dir[y] = baseDir
			nextDisp[y] = y
			nextDir[y] = y
		}
		nextDisp[ky] = ky
		nextDir[ky] = ky
		remDisp, remDir := ky, ky

		for idx := len(compiled) - 1; idx >= 0; idx-- {
			if remDisp == 0 && remDir == 0 {
				break
			}
			r := compiled[idx]
			if xi < r.rect.xLo || xi >= r.rect.xHi {
				continue
			}
			if r.setsDisplay && remDisp > 0 {
				for y := findNextSlot(nextDisp, r.rect.yLo); y < r.rect.yHi; y = findNextSlot(nextDisp, y) {
					disp[y] = r.display
					nextDisp[y] = y + 1
					remDisp--
				}
			}
			if r.setsDir && remDir > 0 {
				for y := findNextSlot(nextDir, r.rect.yLo); y < r.rect.yHi; y = findNextSlot(nextDir, y) {
					dir[y] = r.dir
					nextDir[y] = y + 1
					remDir--
				}
			}
		}

		for y := 0; y < ky; y++ {
			if disp[y] == DisplayFlex {
				if dir[y].IsRow() {
					axes.Horiz = true
				} else {
					axes.Vert = true
				}
				if (!canHoriz || axes.Horiz) && (!canVert || axes.Vert) {
					return axes
				}
			}
		}
	}
	return axes
}

// ValidateChildFlexBasisSchedule validates a child node's base and
// breakpoint-overridden FlexBasis dimensions against scaler across every
// reachable viewport where parent resolves to DisplayFlex.
//
// When all FlexBasis values on the child succeed along both axes (e.g. auto,
// %, ch, row, unitless, or symmetric UnitPolicy), validation finishes in O(1)
// without evaluating parent's breakpoint schedule.
func ValidateChildFlexBasisSchedule(
	parent *ParentFlexSchedule,
	childBaseBasis Dimension,
	childRules []ChildBasisRule,
	scaleFn func(d Dimension, isHorizontal bool) float32,
	scaler UnitScaler,
) error {
	if scaler == nil || parent == nil || !parent.HasParent {
		return nil
	}
	_, baseErrH := scaler(childBaseBasis, true)
	_, baseErrV := scaler(childBaseBasis, false)
	anyErrH := baseErrH != nil
	anyErrV := baseErrV != nil
	var childErrH, childErrV []error
	if len(childRules) > 0 {
		childErrH = make([]error, len(childRules))
		childErrV = make([]error, len(childRules))
		for i, cr := range childRules {
			_, eh := scaler(cr.FlexBasis, true)
			_, ev := scaler(cr.FlexBasis, false)
			childErrH[i] = eh
			childErrV[i] = ev
			if eh != nil {
				anyErrH = true
			}
			if ev != nil {
				anyErrV = true
			}
		}
	}
	if !anyErrH && !anyErrV {
		return nil
	}

	axes := parent.EffectiveAxes()
	if !axes.Horiz && !axes.Vert {
		return nil
	}
	if baseErrH != nil && baseErrV != nil {
		return baseErrH
	}
	if len(childRules) == 0 {
		if axes.Horiz && baseErrH != nil {
			return baseErrH
		}
		if axes.Vert && baseErrV != nil {
			return baseErrV
		}
		return nil
	}

	if scaleFn == nil {
		scaleFn = parent.ScaleFn
	}
	type compiledBasisRule struct {
		rect scaledRect
		errH error
		errV error
	}
	compiledChild := make([]compiledBasisRule, 0, len(childRules))
	for i, cr := range childRules {
		rect := compileScaledRect(cr.When, scaleFn)
		if rect.empty {
			continue
		}
		if childErrH[i] != nil && childErrV[i] != nil {
			return childErrH[i]
		}
		compiledChild = append(compiledChild, compiledBasisRule{
			rect: rect,
			errH: childErrH[i],
			errV: childErrV[i],
		})
	}
	if (!axes.Horiz || !anyErrH) && (!axes.Vert || !anyErrV) {
		return nil
	}
	if len(compiledChild) == 0 {
		if axes.Horiz && baseErrH != nil {
			return baseErrH
		}
		if axes.Vert && baseErrV != nil {
			return baseErrV
		}
		return nil
	}

	compiledParent := slices.Clone(parent.getCompiledRules())
	xs := make([]float32, 1, 1+2*(len(compiledParent)+len(compiledChild)))
	ys := make([]float32, 1, 1+2*(len(compiledParent)+len(compiledChild)))
	xs[0] = 0
	ys[0] = 0
	for _, r := range compiledParent {
		if r.rect.startX > 0 {
			xs = append(xs, r.rect.startX)
		}
		if !math.IsInf(float64(r.rect.endX), 1) {
			xs = append(xs, r.rect.endX)
		}
		if r.rect.startY > 0 {
			ys = append(ys, r.rect.startY)
		}
		if !math.IsInf(float64(r.rect.endY), 1) {
			ys = append(ys, r.rect.endY)
		}
	}
	for _, cr := range compiledChild {
		if cr.rect.startX > 0 {
			xs = append(xs, cr.rect.startX)
		}
		if !math.IsInf(float64(cr.rect.endX), 1) {
			xs = append(xs, cr.rect.endX)
		}
		if cr.rect.startY > 0 {
			ys = append(ys, cr.rect.startY)
		}
		if !math.IsInf(float64(cr.rect.endY), 1) {
			ys = append(ys, cr.rect.endY)
		}
	}
	slices.Sort(xs)
	xPts := slices.Compact(xs)
	slices.Sort(ys)
	yPts := slices.Compact(ys)

	for i := range compiledParent {
		indexRect(&compiledParent[i].rect, xPts, yPts)
	}
	for i := range compiledChild {
		indexRect(&compiledChild[i].rect, xPts, yPts)
	}

	ky := len(yPts)
	disp := make([]Display, ky)
	dir := make([]FlexDirection, ky)
	basisIdx := make([]int, ky)
	nextDisp := make([]int, ky+1)
	nextDir := make([]int, ky+1)
	nextBasis := make([]int, ky+1)

	for xi := range xPts {
		for y := 0; y < ky; y++ {
			disp[y] = parent.BaseDisplay
			dir[y] = parent.BaseDir
			basisIdx[y] = -1
			nextDisp[y] = y
			nextDir[y] = y
			nextBasis[y] = y
		}
		nextDisp[ky] = ky
		nextDir[ky] = ky
		nextBasis[ky] = ky
		remDisp, remDir, remBasis := ky, ky, ky

		for idx := len(compiledParent) - 1; idx >= 0; idx-- {
			if remDisp == 0 && remDir == 0 {
				break
			}
			r := compiledParent[idx]
			if xi < r.rect.xLo || xi >= r.rect.xHi {
				continue
			}
			if r.setsDisplay && remDisp > 0 {
				for y := findNextSlot(nextDisp, r.rect.yLo); y < r.rect.yHi; y = findNextSlot(nextDisp, y) {
					disp[y] = r.display
					nextDisp[y] = y + 1
					remDisp--
				}
			}
			if r.setsDir && remDir > 0 {
				for y := findNextSlot(nextDir, r.rect.yLo); y < r.rect.yHi; y = findNextSlot(nextDir, y) {
					dir[y] = r.dir
					nextDir[y] = y + 1
					remDir--
				}
			}
		}

		for idx := len(compiledChild) - 1; idx >= 0; idx-- {
			if remBasis == 0 {
				break
			}
			cr := compiledChild[idx]
			if xi < cr.rect.xLo || xi >= cr.rect.xHi {
				continue
			}
			for y := findNextSlot(nextBasis, cr.rect.yLo); y < cr.rect.yHi; y = findNextSlot(nextBasis, y) {
				basisIdx[y] = idx
				nextBasis[y] = y + 1
				remBasis--
			}
		}

		for y := 0; y < ky; y++ {
			if disp[y] != DisplayFlex {
				continue
			}
			var err error
			if dir[y].IsRow() {
				if basisIdx[y] < 0 {
					err = baseErrH
				} else {
					err = compiledChild[basisIdx[y]].errH
				}
			} else {
				if basisIdx[y] < 0 {
					err = baseErrV
				} else {
					err = compiledChild[basisIdx[y]].errV
				}
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateStyleExceptFlexSchedule validates all length dimensions on st against
// scaler, deferring st.FlexBasis to [ValidateChildFlexBasisSchedule] only when
// st.FlexBasis fails along st's own axis and parentSched can resolve to
// DisplayFlex at some viewport.
func ValidateStyleExceptFlexSchedule(st Style, parentSched *ParentFlexSchedule, scaler UnitScaler) error {
	if scaler == nil {
		return nil
	}
	if _, err := ScaleStyle(st, st.FlexDirection.IsRow(), scaler); err == nil {
		return nil
	} else if parentSched == nil || !parentSched.HasParent {
		return err
	} else {
		axes := parentSched.EffectiveAxes()
		if !axes.Horiz && !axes.Vert {
			return err
		}
	}
	st.FlexBasis = Auto()
	_, err := ScaleStyle(st, st.FlexDirection.IsRow(), scaler)
	return err
}

// ScaleActiveNodeStyle validates and scales an evaluated Style for a node whose
// parent has responsive schedule parentSched and current evaluated flex state
// (activeParentIsFlex, activeParentHoriz).
func ScaleActiveNodeStyle(
	unscaled Style,
	parentSched *ParentFlexSchedule,
	activeParentIsFlex bool,
	activeParentHoriz bool,
	scaler UnitScaler,
) (Style, error) {
	if scaler == nil {
		return unscaled, nil
	}
	if activeParentIsFlex {
		return ScaleStyle(unscaled, activeParentHoriz, scaler)
	}
	scaled, err := ScaleStyle(unscaled, unscaled.FlexDirection.IsRow(), scaler)
	if err == nil || parentSched == nil || !parentSched.HasParent {
		return scaled, err
	}
	axes := parentSched.EffectiveAxes()
	if !axes.Horiz && !axes.Vert {
		return scaled, err
	}
	origBasis := unscaled.FlexBasis
	unscaled.FlexBasis = Auto()
	scaled, err = ScaleStyle(unscaled, true, scaler)
	if err != nil {
		return scaled, err
	}
	if scaledFB, fbErr := scaler(origBasis, axes.Horiz); fbErr == nil {
		scaled.FlexBasis = scaledFB
	}
	return scaled, nil
}

type scaledNodeCommit struct {
	id      NodeID
	rawBase Style
	setBase bool
	scaled  Style
}

// ValidateAndScaleSubtree validates and scales all styles, `$var`-backed
// scrollbar widths, and breakpoint rules in the subtree rooted at root using
// scaler, and registers scaler on tree for future `$var` rebinding and
// breakpoint evaluations.
//
// Declarative BaseStyle entries remain unscaled so responsive parent axis
// changes (such as a Flexbox breakpoint flipping `flex-direction` between `row`
// and `column` over a literal `160px` child `flex-basis`) re-scale accurately
// along the active axis. Validation is atomic: if any node fails, no styles on
// tree are mutated.
func ValidateAndScaleSubtree(tree *ArenaTree, root NodeID, scaler UnitScaler) error {
	if tree == nil || !tree.Valid(root) || scaler == nil {
		return nil
	}
	commits := make([]scaledNodeCommit, 0, tree.Len())
	scaleFn := func(d Dimension, horiz bool) float32 {
		if sd, err := scaler(d, horiz); err == nil {
			return sd.Value
		}
		return d.Value
	}

	var walk func(id NodeID, parentSched *ParentFlexSchedule, activeParentIsFlex, activeParentHoriz bool) error
	walk = func(id NodeID, parentSched *ParentFlexSchedule, activeParentIsFlex, activeParentHoriz bool) error {
		hasBase := tree.HasBaseStyle(id)
		rawBase := tree.BaseStyle(id)
		if err := ValidateStyleExceptFlexSchedule(rawBase, parentSched, scaler); err != nil {
			return err
		}

		meta := tree.Meta(id)
		var scaledSW *float32
		if swVar, ok := meta.VarRefs["scrollbar-width"]; ok {
			if rawSW, ok := tree.Var(swVar); ok {
				d, _, err := ParseDimension(rawSW, false, false, false, nil)
				if err != nil {
					return err
				}
				sd, err := scaler(d, true)
				if err != nil {
					return err
				}
				v := sd.Value
				scaledSW = &v
			}
		}

		var (
			s   Style
			err error
		)
		if hasBase {
			rawCur := *tree.Style(id)
			s, err = ScaleActiveNodeStyle(rawCur, parentSched, activeParentIsFlex, activeParentHoriz, scaler)
		} else {
			s, err = ScaleActiveNodeStyle(rawBase, parentSched, activeParentIsFlex, activeParentHoriz, scaler)
		}
		if err != nil {
			return err
		}
		if scaledSW != nil {
			s.ScrollbarWidth = *scaledSW
		}

		children := tree.Children(id)
		needProbe := len(children) > 0 || (parentSched != nil && parentSched.HasParent)
		var myFlexRules []FlexAxisRule
		var childBasisRules []ChildBasisRule
		for _, bp := range meta.Breakpoints {
			if err := ValidateWhenUnits(bp.When, scaler); err != nil {
				return err
			}
			if needProbe {
				rule, hasRule, basis, setsBasis := ProbeBreakpointFlexPatches(bp)
				if hasRule && len(children) > 0 {
					myFlexRules = append(myFlexRules, rule)
				}
				if setsBasis && parentSched != nil && parentSched.HasParent {
					childBasisRules = append(childBasisRules, ChildBasisRule{
						When:      bp.When,
						FlexBasis: basis,
					})
				}
			}
			if bp.Apply != nil {
				scratch := rawBase
				bp.Apply(&scratch)
				if err := ValidateStyleExceptFlexSchedule(scratch, parentSched, scaler); err != nil {
					return err
				}
			}
		}

		if err := ValidateChildFlexBasisSchedule(parentSched, rawBase.FlexBasis, childBasisRules, scaleFn, scaler); err != nil {
			return err
		}

		commits = append(commits, scaledNodeCommit{
			id:      id,
			rawBase: rawBase,
			setBase: !hasBase,
			scaled:  s,
		})

		if len(children) > 0 {
			mySched := NewParentFlexSchedule(rawBase.Display, rawBase.FlexDirection, myFlexRules, scaleFn)
			isFlex := s.Display == DisplayFlex
			childHoriz := s.FlexDirection.IsRow()
			for _, ch := range children {
				if err := walk(ch, &mySched, isFlex, childHoriz); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, nil, false, true); err != nil {
		return err
	}
	if rebuilder := tree.ResponsiveRebuilder(); rebuilder != nil {
		var newBaseIDs []NodeID
		for _, c := range commits {
			if c.setBase {
				tree.nodes[c.id].base = c.rawBase
				tree.nodes[c.id].hasBase = true
				newBaseIDs = append(newBaseIDs, c.id)
			}
		}
		prevScaler := tree.UnitScaler()
		tree.SetUnitScaler(scaler)
		if err := rebuilder(tree, root); err != nil {
			tree.SetUnitScaler(prevScaler)
			for _, id := range newBaseIDs {
				tree.nodes[id].hasBase = false
				tree.nodes[id].base = Style{}
			}
			return err
		}
		return nil
	}
	for _, c := range commits {
		if c.setBase {
			tree.SetBaseStyle(c.id, c.rawBase)
		}
		tree.SetStyle(c.id, c.scaled)
	}
	tree.SetUnitScaler(scaler)
	return nil
}

func scaleEdgeDims(e EdgeDims, scaler UnitScaler) (EdgeDims, error) {
	var err error
	if e.Top, err = scaler(e.Top, false); err != nil {
		return e, err
	}
	if e.Bottom, err = scaler(e.Bottom, false); err != nil {
		return e, err
	}
	if e.Left, err = scaler(e.Left, true); err != nil {
		return e, err
	}
	if e.Right, err = scaler(e.Right, true); err != nil {
		return e, err
	}
	return e, nil
}

func scaleGridTemplate(tpl GridTemplate, horiz bool, scaler UnitScaler) (GridTemplate, error) {
	if len(tpl.Tracks) == 0 {
		return tpl, nil
	}
	out := tpl
	out.Tracks = make([]TrackDef, len(tpl.Tracks))
	copy(out.Tracks, tpl.Tracks)
	for i := range out.Tracks {
		var err error
		if out.Tracks[i].Repeat == RepeatNone {
			if out.Tracks[i].Single, err = scaleTrackSize(out.Tracks[i].Single, horiz, scaler); err != nil {
				return tpl, err
			}
		} else {
			if out.Tracks[i].Tracks, err = scaleTrackList(out.Tracks[i].Tracks, horiz, scaler); err != nil {
				return tpl, err
			}
		}
	}
	return out, nil
}

func scaleTrackList(tracks []TrackSize, horiz bool, scaler UnitScaler) ([]TrackSize, error) {
	if len(tracks) == 0 {
		return nil, nil
	}
	out := make([]TrackSize, len(tracks))
	for i, ts := range tracks {
		var err error
		if out[i], err = scaleTrackSize(ts, horiz, scaler); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scaleTrackSize(ts TrackSize, horiz bool, scaler UnitScaler) (TrackSize, error) {
	var err error
	if ts.Min, err = scaleTrackBreadth(ts.Min, horiz, scaler); err != nil {
		return ts, err
	}
	if ts.Max, err = scaleTrackBreadth(ts.Max, horiz, scaler); err != nil {
		return ts, err
	}
	if ts.Syntax == TrackSyntaxFitContent {
		if ts.Limit, err = scaler(ts.Limit, horiz); err != nil {
			return ts, err
		}
	}
	return ts, nil
}

func scaleTrackBreadth(tb TrackBreadth, horiz bool, scaler UnitScaler) (TrackBreadth, error) {
	if tb.Kind != BreadthLength && !(tb.Kind == BreadthFitContent && tb.Value >= 0) {
		return tb, nil
	}
	d, err := scaler(Dimension{Kind: DimLength, Value: tb.Value, Unit: tb.Unit}, horiz)
	if err != nil {
		return tb, err
	}
	tb.Value = d.Value
	tb.Unit = d.Unit
	return tb, nil
}

// ArenaTree is ntlayout's default contiguous, slice-backed [Tree] and [ParentTree].
type ArenaTree struct {
	docID               string
	nodes               []arenaNode
	vars                map[string]string
	unitScaler          UnitScaler
	responsiveRebuilder ResponsiveRebuilder
}

var _ ParentTree = (*ArenaTree)(nil)

// NewTree constructs an empty [ArenaTree].
func NewTree() *ArenaTree {
	return &ArenaTree{}
}

// DocID returns the optional document identifier used when serializing to a spec.
func (t *ArenaTree) DocID() string { return t.docID }

// SetDocID sets the optional document identifier.
func (t *ArenaTree) SetDocID(id string) { t.docID = id }

// UnitScaler returns the optional surface unit conversion callback registered on t.
func (t *ArenaTree) UnitScaler() UnitScaler { return t.unitScaler }

// SetUnitScaler registers (or clears when nil) the surface unit conversion
// callback applied during responsive `$var` rebinding and breakpoint evaluation.
func (t *ArenaTree) SetUnitScaler(fn UnitScaler) { t.unitScaler = fn }

// ResponsiveRebuilder returns the optional callback used to re-apply live `$vars`
// and active viewport breakpoints when the tree is re-scaled.
func (t *ArenaTree) ResponsiveRebuilder() ResponsiveRebuilder { return t.responsiveRebuilder }

// SetResponsiveRebuilder registers (or clears when nil) the callback invoked by
// [ValidateAndScaleSubtree] to preserve active responsive state across re-scaling.
func (t *ArenaTree) SetResponsiveRebuilder(fn ResponsiveRebuilder) { t.responsiveRebuilder = fn }

// SetVar defines or updates a "$name" track/length variable on the tree.
func (t *ArenaTree) SetVar(name, value string) {
	if t.vars == nil {
		t.vars = make(map[string]string)
	}
	t.vars[name] = value
}

// DeleteVar removes a "$name" variable from the tree if present.
func (t *ArenaTree) DeleteVar(name string) {
	if t.vars != nil {
		delete(t.vars, name)
	}
}

// Var looks up a "$name" variable on the tree.
func (t *ArenaTree) Var(name string) (string, bool) {
	v, ok := t.vars[name]
	return v, ok
}

// VarNames returns all variable names in deterministic lexicographic order.
func (t *ArenaTree) VarNames() []string {
	if len(t.vars) == 0 {
		return nil
	}
	names := make([]string, 0, len(t.vars))
	for k := range t.vars {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// Len returns the total number of nodes allocated in the arena.
func (t *ArenaTree) Len() int { return len(t.nodes) }

// Valid reports whether id refers to an allocated node in t.
func (t *ArenaTree) Valid(id NodeID) bool { return int(id) < len(t.nodes) }

// NewNode allocates a node with style and optional initial children.
func (t *ArenaTree) NewNode(style Style, children ...NodeID) NodeID {
	id := NodeID(len(t.nodes))
	t.nodes = append(t.nodes, arenaNode{
		style:  style,
		parent: NoNode,
		state: NodeState{
			Cache: Cache{Empty: true},
			Dirty: true,
		},
	})
	for _, child := range children {
		t.AppendChild(id, child)
	}
	return id
}

// NewLeaf allocates a leaf node with style and intrinsic measure callback.
func (t *ArenaTree) NewLeaf(style Style, measure MeasureFunc) NodeID {
	id := t.NewNode(style)
	t.nodes[id].measure = measure
	return id
}

// AppendChild attaches child to the end of parent's children list, detaching it
// from any previous parent first. Panics if parent or child is out of range or
// if attaching child would create a cycle.
func (t *ArenaTree) AppendChild(parent, child NodeID) {
	t.InsertChild(parent, len(t.nodes[parent].children), child)
}

// InsertChild inserts child at index in parent's children list.
func (t *ArenaTree) InsertChild(parent NodeID, index int, child NodeID) {
	t.mustValid(parent)
	t.mustValid(child)
	if parent == child {
		panic("ntlayout: cannot attach node as child of itself")
	}
	for anc := parent; anc != NoNode; anc = t.nodes[anc].parent {
		if anc == child {
			panic("ntlayout: cycle detected in ArenaTree")
		}
	}
	if prev := t.nodes[child].parent; prev != NoNode {
		t.RemoveChild(prev, child)
	}
	kids := t.nodes[parent].children
	if index < 0 || index > len(kids) {
		panic(fmt.Sprintf("ntlayout: child index %d out of range [0..%d]", index, len(kids)))
	}
	t.nodes[parent].children = slices.Insert(kids, index, child)
	t.nodes[child].parent = parent
	t.MarkDirty(parent)
}

// RemoveChild detaches child from parent if present and marks parent dirty.
func (t *ArenaTree) RemoveChild(parent, child NodeID) bool {
	t.mustValid(parent)
	t.mustValid(child)
	idx := slices.Index(t.nodes[parent].children, child)
	if idx < 0 {
		return false
	}
	t.nodes[parent].children = slices.Delete(t.nodes[parent].children, idx, idx+1)
	t.nodes[child].parent = NoNode
	t.MarkDirty(parent)
	return true
}

// SetChildren replaces parent's child list atomically.
func (t *ArenaTree) SetChildren(parent NodeID, children ...NodeID) {
	t.mustValid(parent)
	for _, old := range t.nodes[parent].children {
		t.nodes[old].parent = NoNode
	}
	t.nodes[parent].children = t.nodes[parent].children[:0]
	for _, child := range children {
		t.AppendChild(parent, child)
	}
	t.MarkDirty(parent)
}

// Children implements [Tree].
func (t *ArenaTree) Children(id NodeID) []NodeID {
	t.mustValid(id)
	return t.nodes[id].children
}

// Parent implements [ParentTree].
func (t *ArenaTree) Parent(id NodeID) (NodeID, bool) {
	t.mustValid(id)
	p := t.nodes[id].parent
	return p, p != NoNode
}

// Style implements [Tree]. If mutating the returned Style directly, call
// [ArenaTree.MarkDirty] afterwards (or use [ArenaTree.SetStyle]).
func (t *ArenaTree) Style(id NodeID) *Style {
	t.mustValid(id)
	return &t.nodes[id].style
}

// SetStyle replaces id's style and marks id and its ancestors dirty.
func (t *ArenaTree) SetStyle(id NodeID, style Style) {
	t.mustValid(id)
	t.nodes[id].style = style
	t.MarkDirty(id)
}

// SetBaseStyle records id's declarative base style (prior to viewport breakpoint
// overrides) and sets its active style to base.
func (t *ArenaTree) SetBaseStyle(id NodeID, base Style) {
	t.mustValid(id)
	t.nodes[id].base = base
	t.nodes[id].hasBase = true
	t.nodes[id].style = base
	t.MarkDirty(id)
}

// HasBaseStyle reports whether id has an explicit declarative base style
// recorded via [ArenaTree.SetBaseStyle].
func (t *ArenaTree) HasBaseStyle(id NodeID) bool {
	t.mustValid(id)
	return t.nodes[id].hasBase
}

// BaseStyle returns id's declarative base style if set via [ArenaTree.SetBaseStyle],
// or its active style otherwise.
func (t *ArenaTree) BaseStyle(id NodeID) Style {
	t.mustValid(id)
	if t.nodes[id].hasBase {
		return t.nodes[id].base
	}
	return t.nodes[id].style
}

// Measure implements [Tree].
func (t *ArenaTree) Measure(id NodeID) MeasureFunc {
	t.mustValid(id)
	return t.nodes[id].measure
}

// SetMeasure updates id's intrinsic MeasureFunc and marks id dirty.
func (t *ArenaTree) SetMeasure(id NodeID, fn MeasureFunc) {
	t.mustValid(id)
	t.nodes[id].measure = fn
	t.MarkDirty(id)
}

// Baseline implements [Tree].
func (t *ArenaTree) Baseline(id NodeID) BaselineFunc {
	t.mustValid(id)
	return t.nodes[id].baseline
}

// SetBaseline updates id's optional BaselineFunc and marks id dirty.
func (t *ArenaTree) SetBaseline(id NodeID, fn BaselineFunc) {
	t.mustValid(id)
	t.nodes[id].baseline = fn
	t.MarkDirty(id)
}

// NodeState implements [Tree].
func (t *ArenaTree) NodeState(id NodeID) *NodeState {
	t.mustValid(id)
	return &t.nodes[id].state
}

// Meta returns a pointer to id's declarative spec metadata.
func (t *ArenaTree) Meta(id NodeID) *NodeMeta {
	t.mustValid(id)
	return &t.nodes[id].meta
}

// Layout returns id's final solved [Layout] (rounded if round.ToGrid was run).
func (t *ArenaTree) Layout(id NodeID) Layout {
	t.mustValid(id)
	return t.nodes[id].state.Final
}

// UnroundedLayout returns id's exact float32 [Layout] prior to grid rounding.
func (t *ArenaTree) UnroundedLayout(id NodeID) Layout {
	t.mustValid(id)
	return t.nodes[id].state.Unrounded
}

// AbsoluteLayout returns id's solved [Layout] with Location accumulated to root
// coordinates.
func (t *ArenaTree) AbsoluteLayout(id NodeID) Layout {
	return AbsoluteLayout(t, id)
}

// MarkDirty invalidates id's layout cache and propagates Dirty up to the root.
func (t *ArenaTree) MarkDirty(id NodeID) {
	t.mustValid(id)
	MarkDirty(t, id)
}

// IsDirty reports whether id is currently marked dirty.
func (t *ArenaTree) IsDirty(id NodeID) bool {
	t.mustValid(id)
	return t.nodes[id].state.Dirty
}

func (t *ArenaTree) mustValid(id NodeID) {
	if int(id) >= len(t.nodes) {
		panic(fmt.Sprintf("ntlayout: invalid NodeID %d (len=%d)", id, len(t.nodes)))
	}
}
