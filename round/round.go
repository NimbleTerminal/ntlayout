// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package round snaps solved float32 layout trees onto discrete coordinate
// grids (such as 1-cell terminal grids or 1/DPR device-pixel grids) without
// introducing sub-unit gaps or overlaps between adjacent siblings.
package round

import (
	"math"

	"nimbleterminal.dev/ntlayout"
)

// ToGrid snaps the solved subtree rooted at root onto multiples of step in
// cumulative root coordinates, reading each node's [ntlayout.NodeState].Unrounded
// geometry and writing [ntlayout.NodeState].Final.
//
// Because ToGrid always reads Unrounded, calling ToGrid multiple times with
// different step values (e.g. DPR=1 vs DPR=2) is idempotent and drift-free.
// If step <= 0 or non-finite, Final is reset to Unrounded.
func ToGrid(tree ntlayout.Tree, root ntlayout.NodeID, step float32) {
	if step <= 0 || math.IsNaN(float64(step)) || math.IsInf(float64(step), 0) {
		resetToUnrounded(tree, root)
		return
	}
	roundSubtree(tree, root, float64(step), 0, 0, 0, 0)
}

func resetToUnrounded(tree ntlayout.Tree, id ntlayout.NodeID) {
	if st := tree.NodeState(id); st != nil {
		st.Final = st.Unrounded
	}
	for _, ch := range tree.Children(id) {
		resetToUnrounded(tree, ch)
	}
}

func roundSubtree(
	tree ntlayout.Tree,
	id ntlayout.NodeID,
	step float64,
	parentAbsX, parentAbsY float64,
	parentSnapX, parentSnapY float32,
) {
	st := tree.NodeState(id)
	if st == nil {
		return
	}
	u := st.Unrounded
	if s := tree.Style(id); s != nil && s.Display == ntlayout.DisplayNone {
		st.Final = ntlayout.Layout{}
		for _, ch := range tree.Children(id) {
			resetToUnrounded(tree, ch)
		}
		return
	}

	// Compute parent-local outer and interior box edges in float32 first so
	// adjacent siblings whose solver cursors stepped in float32 (next.Location =
	// prev.Location + prev.Size) map to bit-identical cumulative coordinates.
	localRight := u.Location.X + u.Size.Width
	localBottom := u.Location.Y + u.Size.Height

	absLeft := parentAbsX + float64(u.Location.X)
	absTop := parentAbsY + float64(u.Location.Y)
	absRight := parentAbsX + float64(localRight)
	absBottom := parentAbsY + float64(localBottom)

	snapLeft := snapScalar(absLeft, step)
	snapTop := snapScalar(absTop, step)
	snapRight := snapScalar(absRight, step)
	snapBottom := snapScalar(absBottom, step)
	if snapRight < snapLeft {
		snapRight = snapLeft
	}
	if snapBottom < snapTop {
		snapBottom = snapTop
	}

	// Snap border, padding, and scrollbar via cumulative interior edges so
	// Final.ContentBox() aligns identically with snapped child edges.
	padBoxLeft := snapScalar(parentAbsX+float64(u.Location.X+u.Border.Left), step)
	padBoxTop := snapScalar(parentAbsY+float64(u.Location.Y+u.Border.Top), step)
	padBoxRight := snapScalar(parentAbsX+float64(localRight-u.Border.Right), step)
	padBoxBottom := snapScalar(parentAbsY+float64(localBottom-u.Border.Bottom), step)

	cntBoxLeft := snapScalar(parentAbsX+float64(u.Location.X+u.Border.Left+u.Padding.Left), step)
	cntBoxTop := snapScalar(parentAbsY+float64(u.Location.Y+u.Border.Top+u.Padding.Top), step)
	cntBoxRight := snapScalar(parentAbsX+float64(localRight-(u.Border.Right+u.Padding.Right+u.Scrollbar.Width)), step)
	cntBoxBottom := snapScalar(parentAbsY+float64(localBottom-(u.Border.Bottom+u.Padding.Bottom+u.Scrollbar.Height)), step)
	noSbRight := snapScalar(parentAbsX+float64(localRight-(u.Border.Right+u.Padding.Right)), step)
	noSbBottom := snapScalar(parentAbsY+float64(localBottom-(u.Border.Bottom+u.Padding.Bottom)), step)

	bdr := ntlayout.Edges{
		Left:   max0(padBoxLeft - snapLeft),
		Top:    max0(padBoxTop - snapTop),
		Right:  max0(snapRight - padBoxRight),
		Bottom: max0(snapBottom - padBoxBottom),
	}
	pad := ntlayout.Edges{
		Left:   max0(cntBoxLeft - padBoxLeft),
		Top:    max0(cntBoxTop - padBoxTop),
		Right:  max0(padBoxRight - noSbRight),
		Bottom: max0(padBoxBottom - noSbBottom),
	}
	sb := ntlayout.Size[float32]{
		Width:  max0(noSbRight - cntBoxRight),
		Height: max0(noSbBottom - cntBoxBottom),
	}

	mgn := ntlayout.Edges{
		Top:    snapSigned(float64(u.Margin.Top), step),
		Right:  snapSigned(float64(u.Margin.Right), step),
		Bottom: snapSigned(float64(u.Margin.Bottom), step),
		Left:   snapSigned(float64(u.Margin.Left), step),
	}

	contentExtent := ntlayout.Size[float32]{
		Width:  max0(snapScalar(absLeft+float64(u.Border.Left+u.Padding.Left+u.Content.Width), step) - cntBoxLeft),
		Height: max0(snapScalar(absTop+float64(u.Border.Top+u.Padding.Top+u.Content.Height), step) - cntBoxTop),
	}

	var baseOpt ntlayout.Option[float32]
	if b, ok := u.Baseline.Unwrap(); ok {
		baseOpt = ntlayout.Some(snapScalar(absTop+float64(b), step) - snapTop)
	}

	st.Final = ntlayout.Layout{
		Order: u.Order,
		Location: ntlayout.Point{
			X: snapLeft - parentSnapX,
			Y: snapTop - parentSnapY,
		},
		Size: ntlayout.Size[float32]{
			Width:  max0(snapRight - snapLeft),
			Height: max0(snapBottom - snapTop),
		},
		Content:   contentExtent,
		Scrollbar: sb,
		Padding:   pad,
		Border:    bdr,
		Margin:    mgn,
		Baseline:  baseOpt,
	}

	for _, ch := range tree.Children(id) {
		roundSubtree(tree, ch, step, absLeft, absTop, snapLeft, snapTop)
	}
}

func snapScalar(v, step float64) float32 {
	r := math.Round(v/step) * step
	if r == 0 {
		return 0
	}
	return float32(r)
}

func snapSigned(v, step float64) float32 {
	r := math.Round(v/step) * step
	if r == 0 {
		return 0
	}
	return float32(r)
}

func max0(v float32) float32 {
	if v <= 0 {
		return 0
	}
	return v
}
