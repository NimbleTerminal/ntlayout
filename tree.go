// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"fmt"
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
	ID          string
	Slot        string
	Breakpoints []Breakpoint
	VarRefs     map[string]string // property -> "$var" token for lossless spec round-trip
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

// ArenaTree is ntlayout's default contiguous, slice-backed [Tree] and [ParentTree].
type ArenaTree struct {
	docID string
	nodes []arenaNode
	vars  map[string]string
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

// SetVar defines or updates a "$name" track/length variable on the tree.
func (t *ArenaTree) SetVar(name, value string) {
	if t.vars == nil {
		t.vars = make(map[string]string)
	}
	t.vars[name] = value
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
