// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"fmt"
	"math"
	"strings"
)

// Layout holds the solved geometry for a single node in abstract float32 units.
//
// Layout is a plain, pointer-free value struct so callers can copy it cheaply,
// compare it directly, or interpolate between two solved layouts for animations.
type Layout struct {
	// Order is the resolved visual/placement index within the parent container.
	Order uint32
	// Location is the top-left corner of this node's border box relative to its
	// parent's border-box origin (or absolute origin when returned by AbsoluteLayout).
	Location Point
	// Size is the outer border-box width and height.
	Size Size[float32]
	// Content is the scrollable content extent (for overflow / scroll containers).
	Content Size[float32]
	// Scrollbar is the reserved scrollbar gutter (Width on right, Height on bottom).
	Scrollbar Size[float32]
	// Padding, Border, and Margin are the resolved float32 edge thicknesses.
	Padding Edges
	Border  Edges
	Margin  Edges
	// Baseline is the first-line baseline offset from the top of the border box,
	// populated when baseline alignment or BaselineFunc is active.
	Baseline Option[float32]
}

// PaddingBox returns the padding-box rectangle in the same coordinate space as
// Location (inset from the border box by Border).
func (l Layout) PaddingBox() Rect {
	w := maxFloat(0, l.Size.Width-l.Border.Horizontal())
	h := maxFloat(0, l.Size.Height-l.Border.Vertical())
	return Rect{
		Origin: Point{X: l.Location.X + l.Border.Left, Y: l.Location.Y + l.Border.Top},
		Size:   Size[float32]{Width: w, Height: h},
	}
}

// ContentBox returns the inner content-box rectangle in the same coordinate
// space as Location (inset by Border, Padding, and reserved Scrollbar gutters).
func (l Layout) ContentBox() Rect {
	insetX := l.Border.Horizontal() + l.Padding.Horizontal() + l.Scrollbar.Width
	insetY := l.Border.Vertical() + l.Padding.Vertical() + l.Scrollbar.Height
	return Rect{
		Origin: Point{
			X: l.Location.X + l.Border.Left + l.Padding.Left,
			Y: l.Location.Y + l.Border.Top + l.Padding.Top,
		},
		Size: Size[float32]{
			Width:  maxFloat(0, l.Size.Width-insetX),
			Height: maxFloat(0, l.Size.Height-insetY),
		},
	}
}

// InnerSize returns the inner content-box size (ContentBox().Size).
func (l Layout) InnerSize() Size[float32] { return l.ContentBox().Size }

// Options configures optional diagnostics during [ComputeLayoutWithOptions].
type Options struct {
	// CheckDeterminism invokes uncached MeasureFunc and BaselineFunc callbacks
	// twice with identical inputs and returns a *DeterminismError if outputs
	// differ or contain NaN / Inf.
	CheckDeterminism bool
}

// DeterminismError is returned by [ComputeLayoutWithOptions] when
// [Options.CheckDeterminism] detects an impure or non-finite [MeasureFunc] or
// [BaselineFunc] result.
type DeterminismError struct {
	Node   NodeID
	Known  Size[Option[float32]]
	Avail  Size[AvailableSpace]
	First  Size[float32]
	Second Size[float32]
	Reason string
}

func (e *DeterminismError) Error() string {
	return fmt.Sprintf("ntlayout: node %d MeasureFunc %s for known=%v avail=%v: first=%v second=%v",
		e.Node, e.Reason, e.Known, e.Avail, e.First, e.Second)
}

// SanitizeAvailableSpace clamps negative, NaN, or +Inf definite constraints so
// MeasureFunc implementations never observe invalid available space.
func SanitizeAvailableSpace(avail AvailableSpace) AvailableSpace {
	if avail.Kind != AvailDefinite {
		return AvailableSpace{Kind: avail.Kind}
	}
	v := float64(avail.Value)
	if math.IsNaN(v) {
		return Definite(0)
	}
	if math.IsInf(v, 1) {
		return AvailMax()
	}
	if v < 0 || math.IsInf(v, -1) {
		return Definite(0)
	}
	return Definite(avail.Value)
}

// ComputeLayout solves the layout tree rooted at root under available space,
// storing both Unrounded and Final float32 geometry on each visited node's
// [NodeState].
func ComputeLayout(tree Tree, root NodeID, available Size[AvailableSpace]) {
	_ = ComputeLayoutWithOptions(tree, root, available, Options{})
}

// ComputeLayoutWithOptions solves the layout tree with explicit diagnostic [Options].
func ComputeLayoutWithOptions(tree Tree, root NodeID, available Size[AvailableSpace], opts Options) error {
	available.Width = SanitizeAvailableSpace(available.Width)
	available.Height = SanitizeAvailableSpace(available.Height)
	return solveRoot(tree, root, available, opts)
}

// MarkDirty invalidates id's cache and marks id dirty. When tree implements
// [ParentTree], all ancestors up to the root also have their caches cleared and
// Dirty flags set in O(depth).
func MarkDirty(tree Tree, id NodeID) {
	if pt, ok := tree.(ParentTree); ok {
		for cur := id; ; {
			st := pt.NodeState(cur)
			if st != nil {
				st.Cache.Clear()
				st.Dirty = true
			}
			parent, hasParent := pt.Parent(cur)
			if !hasParent {
				break
			}
			cur = parent
		}
		return
	}
	if st := tree.NodeState(id); st != nil {
		st.Cache.Clear()
		st.Dirty = true
	}
}

// MarkDirtyFrom invalidates target and every ancestor along the path from root
// to target on trees that do not implement [ParentTree].
func MarkDirtyFrom(tree Tree, root, target NodeID) bool {
	if root == target {
		if st := tree.NodeState(root); st != nil {
			st.Cache.Clear()
			st.Dirty = true
		}
		return true
	}
	for _, child := range tree.Children(root) {
		if MarkDirtyFrom(tree, child, target) {
			if st := tree.NodeState(root); st != nil {
				st.Cache.Clear()
				st.Dirty = true
			}
			return true
		}
	}
	return false
}

// AbsoluteLayout returns id's solved [Layout] with Location translated into
// root border-box coordinates. Requires tree to implement [ParentTree] (such as
// [ArenaTree]); for parentless custom trees, use [AbsoluteLayoutFrom].
func AbsoluteLayout(tree ParentTree, id NodeID) Layout {
	st := tree.NodeState(id)
	if st == nil {
		return Layout{}
	}
	out := st.Final
	for cur := id; ; {
		parent, ok := tree.Parent(cur)
		if !ok {
			break
		}
		if pst := tree.NodeState(parent); pst != nil {
			out.Location = out.Location.Add(pst.Final.Location)
		}
		cur = parent
	}
	return out
}

// AbsoluteLayoutFrom resolves target's [Layout] in root coordinates on any [Tree]
// by walking downward from root.
func AbsoluteLayoutFrom(tree Tree, root, target NodeID) (Layout, bool) {
	return absWalk(tree, root, target, Point{})
}

func absWalk(tree Tree, cur, target NodeID, origin Point) (Layout, bool) {
	st := tree.NodeState(cur)
	var loc Layout
	if st != nil {
		loc = st.Final
	}
	absOrigin := origin.Add(loc.Location)
	if cur == target {
		loc.Location = absOrigin
		return loc, true
	}
	for _, child := range tree.Children(cur) {
		if found, ok := absWalk(tree, child, target, absOrigin); ok {
			return found, true
		}
	}
	return Layout{}, false
}

// Debug formats the solved subtree rooted at root into a deterministic,
// human-readable multi-line string used as ntlayout's golden test format.
func Debug(tree Tree, root NodeID) string {
	var b strings.Builder
	writeDebugNode(&b, tree, root, 0)
	return b.String()
}

func writeDebugNode(b *strings.Builder, tree Tree, id NodeID, depth int) {
	for range depth {
		b.WriteString("  ")
	}
	label := "BLOCK"
	if s := tree.Style(id); s != nil {
		label = strings.ToUpper(s.Display.String())
		if s.Position == PositionAbsolute && s.Display != DisplayNone {
			label += "(ABS)"
		}
	}
	if tree.Measure(id) != nil && len(tree.Children(id)) == 0 && label == "BLOCK" {
		label = "LEAF"
	}
	var l Layout
	if st := tree.NodeState(id); st != nil {
		l = st.Final
	}
	metaSuffix := ""
	if at, ok := tree.(*ArenaTree); ok && at.Valid(id) {
		m := at.Meta(id)
		switch {
		case m.ID != "" && m.Slot != "":
			metaSuffix = fmt.Sprintf(" #%s slot=%q", m.ID, m.Slot)
		case m.ID != "":
			metaSuffix = fmt.Sprintf(" #%s", m.ID)
		case m.Slot != "":
			metaSuffix = fmt.Sprintf(" slot=%q", m.Slot)
		}
	}
	fmt.Fprintf(b, "%s#%d%s [x:%s y:%s w:%s h:%s content:%sx%s",
		label,
		uint32(id),
		metaSuffix,
		fmtFloat(l.Location.X),
		fmtFloat(l.Location.Y),
		fmtFloat(l.Size.Width),
		fmtFloat(l.Size.Height),
		fmtFloat(l.Content.Width),
		fmtFloat(l.Content.Height),
	)
	if l.Padding != (Edges{}) {
		fmt.Fprintf(b, " pad:%s,%s,%s,%s",
			fmtFloat(l.Padding.Top), fmtFloat(l.Padding.Right),
			fmtFloat(l.Padding.Bottom), fmtFloat(l.Padding.Left))
	}
	if l.Border != (Edges{}) {
		fmt.Fprintf(b, " bdr:%s,%s,%s,%s",
			fmtFloat(l.Border.Top), fmtFloat(l.Border.Right),
			fmtFloat(l.Border.Bottom), fmtFloat(l.Border.Left))
	}
	if l.Margin != (Edges{}) {
		fmt.Fprintf(b, " mgn:%s,%s,%s,%s",
			fmtFloat(l.Margin.Top), fmtFloat(l.Margin.Right),
			fmtFloat(l.Margin.Bottom), fmtFloat(l.Margin.Left))
	}
	if base, ok := l.Baseline.Unwrap(); ok {
		fmt.Fprintf(b, " base:%s", fmtFloat(base))
	}
	b.WriteString("]\n")

	for _, child := range tree.Children(id) {
		writeDebugNode(b, tree, child, depth+1)
	}
}

func fmtFloat(v float32) string {
	if v == 0 {
		return "0" // normalize -0 to 0
	}
	return fmt.Sprintf("%.4g", v)
}

func maxFloat(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
