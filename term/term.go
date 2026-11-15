// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package term adapts ntlayout to character-cell terminal user interfaces built
// on Lip Gloss v2, Bubble Tea v2, and charmbracelet/x/ansi.
//
// It provides terminal unit validation/scaling, ANSI- and grapheme-cluster-aware
// text measurement, cumulative 1-cell grid snapping via [round.ToGrid], box-drawing
// border rendering with optional junction collapsing, Kitty graphics APC
// preservation, and cell hit-testing.
package term

import (
	"image"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

// CellRect is an integer rectangle in 0-based terminal character cells.
type CellRect struct {
	X      int
	Y      int
	Width  int
	Height int
}

// Empty reports whether r has zero or negative area.
func (r CellRect) Empty() bool {
	return r.Width <= 0 || r.Height <= 0
}

// Contains reports whether cell (col, row) lies inside r.
func (r CellRect) Contains(col, row int) bool {
	return !r.Empty() &&
		col >= r.X && col < r.X+r.Width &&
		row >= r.Y && row < r.Y+r.Height
}

// Intersect returns the intersection of r and o, or an empty CellRect if disjoint.
func (r CellRect) Intersect(o CellRect) CellRect {
	x0 := max(r.X, o.X)
	y0 := max(r.Y, o.Y)
	x1 := min(r.X+r.Width, o.X+o.Width)
	y1 := min(r.Y+r.Height, o.Y+o.Height)
	if x1 <= x0 || y1 <= y0 {
		return CellRect{}
	}
	return CellRect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// UnitPolicy governs how unit hints on [ntlayout.Dimension] values map into
// terminal character columns and rows.
//
// By default (`UnitPolicy{}`), unitless lengths, `ch`, and `row` all map 1:1 to
// terminal cells, while `px` and `m` are rejected with [*ntlayout.UnitError]
// unless explicit scale factors (`PxPerCol`/`PxPerRow` or `MetersPerCol`/`MetersPerRow`)
// are supplied.
type UnitPolicy struct {
	// CellAspect is the visual width:height ratio of one character cell (defaults to 0.5).
	CellAspect float32
	// PxPerCol and PxPerRow convert `px` dimensions to columns and rows when > 0.
	PxPerCol float32
	PxPerRow float32
	// MetersPerCol and MetersPerRow convert `m` dimensions to columns and rows when > 0.
	MetersPerCol float32
	MetersPerRow float32
}

// DefaultUnitPolicy returns the standard terminal unit policy (`CellAspect: 0.5`).
func DefaultUnitPolicy() UnitPolicy {
	return UnitPolicy{CellAspect: 0.5}
}

// ValidateAndScaleTree validates all unit hints in the subtree rooted at root
// against policy and scales any configured `px` or `m` lengths into cell units.
func ValidateAndScaleTree(tree *ntlayout.ArenaTree, root ntlayout.NodeID, policy UnitPolicy) error {
	if tree == nil || !tree.Valid(root) {
		return nil
	}
	var walk func(id ntlayout.NodeID) error
	walk = func(id ntlayout.NodeID) error {
		bs, err := scaleStyle(tree.BaseStyle(id), policy)
		if err != nil {
			return err
		}
		tree.SetBaseStyle(id, bs)
		s, err := scaleStyle(*tree.Style(id), policy)
		if err != nil {
			return err
		}
		tree.SetStyle(id, s)
		for _, ch := range tree.Children(id) {
			if err := walk(ch); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

func scaleStyle(s ntlayout.Style, policy UnitPolicy) (ntlayout.Style, error) {
	var err error
	if s.Size.Width, err = scaleDim(s.Size.Width, true, policy); err != nil {
		return s, err
	}
	if s.Size.Height, err = scaleDim(s.Size.Height, false, policy); err != nil {
		return s, err
	}
	if s.MinSize.Width, err = scaleDim(s.MinSize.Width, true, policy); err != nil {
		return s, err
	}
	if s.MinSize.Height, err = scaleDim(s.MinSize.Height, false, policy); err != nil {
		return s, err
	}
	if s.MaxSize.Width, err = scaleDim(s.MaxSize.Width, true, policy); err != nil {
		return s, err
	}
	if s.MaxSize.Height, err = scaleDim(s.MaxSize.Height, false, policy); err != nil {
		return s, err
	}
	if s.FlexBasis, err = scaleDim(s.FlexBasis, s.FlexDirection.IsRow(), policy); err != nil {
		return s, err
	}
	if s.Gap.Width, err = scaleDim(s.Gap.Width, true, policy); err != nil {
		return s, err
	}
	if s.Gap.Height, err = scaleDim(s.Gap.Height, false, policy); err != nil {
		return s, err
	}
	if s.Padding, err = scaleEdges(s.Padding, policy); err != nil {
		return s, err
	}
	if s.Border, err = scaleEdges(s.Border, policy); err != nil {
		return s, err
	}
	if s.Margin, err = scaleEdges(s.Margin, policy); err != nil {
		return s, err
	}
	if s.Inset, err = scaleEdges(s.Inset, policy); err != nil {
		return s, err
	}
	if s.GridTemplateColumns, err = scaleTemplate(s.GridTemplateColumns, true, policy); err != nil {
		return s, err
	}
	if s.GridTemplateRows, err = scaleTemplate(s.GridTemplateRows, false, policy); err != nil {
		return s, err
	}
	if s.GridAutoColumns, err = scaleTracks(s.GridAutoColumns, true, policy); err != nil {
		return s, err
	}
	if s.GridAutoRows, err = scaleTracks(s.GridAutoRows, false, policy); err != nil {
		return s, err
	}
	return s, nil
}

func scaleEdges(e ntlayout.EdgeDims, policy UnitPolicy) (ntlayout.EdgeDims, error) {
	var err error
	if e.Top, err = scaleDim(e.Top, false, policy); err != nil {
		return e, err
	}
	if e.Bottom, err = scaleDim(e.Bottom, false, policy); err != nil {
		return e, err
	}
	if e.Left, err = scaleDim(e.Left, true, policy); err != nil {
		return e, err
	}
	if e.Right, err = scaleDim(e.Right, true, policy); err != nil {
		return e, err
	}
	return e, nil
}

func scaleTemplate(tpl ntlayout.GridTemplate, horiz bool, policy UnitPolicy) (ntlayout.GridTemplate, error) {
	if len(tpl.Tracks) == 0 {
		return tpl, nil
	}
	out := tpl
	out.Tracks = make([]ntlayout.TrackDef, len(tpl.Tracks))
	copy(out.Tracks, tpl.Tracks)
	for i := range out.Tracks {
		var err error
		if out.Tracks[i].Repeat == ntlayout.RepeatNone {
			if out.Tracks[i].Single, err = scaleTrackSize(out.Tracks[i].Single, horiz, policy); err != nil {
				return tpl, err
			}
		} else {
			if out.Tracks[i].Tracks, err = scaleTracks(out.Tracks[i].Tracks, horiz, policy); err != nil {
				return tpl, err
			}
		}
	}
	return out, nil
}

func scaleTracks(tracks []ntlayout.TrackSize, horiz bool, policy UnitPolicy) ([]ntlayout.TrackSize, error) {
	if len(tracks) == 0 {
		return nil, nil
	}
	out := make([]ntlayout.TrackSize, len(tracks))
	for i, ts := range tracks {
		var err error
		if out[i], err = scaleTrackSize(ts, horiz, policy); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scaleTrackSize(ts ntlayout.TrackSize, horiz bool, policy UnitPolicy) (ntlayout.TrackSize, error) {
	var err error
	if ts.Min, err = scaleBreadth(ts.Min, horiz, policy); err != nil {
		return ts, err
	}
	if ts.Max, err = scaleBreadth(ts.Max, horiz, policy); err != nil {
		return ts, err
	}
	if ts.Syntax == ntlayout.TrackSyntaxFitContent {
		if ts.Limit, err = scaleDim(ts.Limit, horiz, policy); err != nil {
			return ts, err
		}
	}
	return ts, nil
}

func scaleBreadth(tb ntlayout.TrackBreadth, horiz bool, policy UnitPolicy) (ntlayout.TrackBreadth, error) {
	if tb.Kind != ntlayout.BreadthLength && !(tb.Kind == ntlayout.BreadthFitContent && tb.Value >= 0) {
		return tb, nil
	}
	d, err := scaleDim(ntlayout.Dimension{Kind: ntlayout.DimLength, Value: tb.Value, Unit: tb.Unit}, horiz, policy)
	if err != nil {
		return tb, err
	}
	tb.Value = d.Value
	tb.Unit = d.Unit
	return tb, nil
}

func scaleDim(d ntlayout.Dimension, horiz bool, policy UnitPolicy) (ntlayout.Dimension, error) {
	if d.Kind != ntlayout.DimLength {
		return d, nil
	}
	switch d.Unit {
	case ntlayout.UnitNone, ntlayout.UnitCh, ntlayout.UnitRow:
		return d, nil
	case ntlayout.UnitPx:
		scale := policy.PxPerRow
		if horiz {
			scale = policy.PxPerCol
		}
		if scale <= 0 {
			return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: "px"}
		}
		return ntlayout.Dimension{
			Kind:  ntlayout.DimLength,
			Value: d.Value / scale,
			Unit:  axisUnit(horiz),
		}, nil
	case ntlayout.UnitM:
		scale := policy.MetersPerRow
		if horiz {
			scale = policy.MetersPerCol
		}
		if scale <= 0 {
			return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: "m"}
		}
		return ntlayout.Dimension{
			Kind:  ntlayout.DimLength,
			Value: d.Value / scale,
			Unit:  axisUnit(horiz),
		}, nil
	default:
		return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: d.Unit.String()}
	}
}

func axisUnit(horiz bool) ntlayout.Unit {
	if horiz {
		return ntlayout.UnitCh
	}
	return ntlayout.UnitRow
}

// MeasureText returns an ANSI- and grapheme-cluster-aware [ntlayout.MeasureFunc]
// for styled terminal text. SGR/OSC/APC escape sequences contribute zero width,
// while wide CJK/emoji graphemes count as 2 columns via [ansi.StringWidth].
func MeasureText(text string, wrap bool) ntlayout.MeasureFunc {
	clean, _ := extractKittyAPC(text)
	clean = sanitizeCellText(clean)
	rawLines := strings.Split(clean, "\n")

	maxLineW := 0
	minWordW := 0
	for _, line := range rawLines {
		lw := ansi.StringWidth(line)
		if lw > maxLineW {
			maxLineW = lw
		}
		if wrap {
			for _, word := range strings.Fields(ansi.Strip(line)) {
				ww := ansi.StringWidth(word)
				if ww > minWordW {
					minWordW = ww
				}
			}
		}
	}
	if !wrap {
		minWordW = maxLineW
	}

	return func(known ntlayout.Size[ntlayout.Option[float32]], avail ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
		if text == "" {
			w, _ := known.Width.Unwrap()
			h, _ := known.Height.Unwrap()
			return ntlayout.NewSize(w, h)
		}

		var targetW int
		hasLimit := false
		if kw, ok := known.Width.Unwrap(); ok {
			targetW = max(1, int(math.Floor(float64(kw))))
			hasLimit = true
		} else {
			switch avail.Width.Kind {
			case ntlayout.AvailMinContent:
				targetW = max(1, minWordW)
				hasLimit = wrap
			case ntlayout.AvailMaxContent:
				targetW = maxLineW
			case ntlayout.AvailDefinite:
				lim := int(math.Floor(float64(avail.Width.Value)))
				if wrap && lim < maxLineW {
					targetW = max(1, lim)
					hasLimit = true
				} else {
					targetW = maxLineW
				}
			}
		}

		lines := len(rawLines)
		outW := maxLineW
		if wrap && hasLimit && targetW > 0 {
			wrapped := ansi.Wordwrap(clean, targetW, " ")
			wLines := strings.Split(wrapped, "\n")
			lines = len(wLines)
			outW = 0
			for _, wl := range wLines {
				if lw := ansi.StringWidth(wl); lw > outW {
					outW = lw
				}
			}
			if kw, ok := known.Width.Unwrap(); ok {
				outW = int(math.Floor(float64(kw)))
			}
		} else if kw, ok := known.Width.Unwrap(); ok {
			outW = int(math.Floor(float64(kw)))
		}

		outH := float32(lines)
		if kh, ok := known.Height.Unwrap(); ok {
			outH = kh
		}
		return ntlayout.NewSize(float32(outW), outH)
	}
}

// FirstLineBaseline returns a [ntlayout.BaselineFunc] anchored at row 0 of a
// terminal slot's content box.
func FirstLineBaseline() ntlayout.BaselineFunc {
	return func(_ ntlayout.Size[float32]) float32 {
		return 0
	}
}

// NodeBox holds the integer cell geometry of a single solved node.
type NodeBox struct {
	ID       ntlayout.NodeID
	Outer    CellRect
	Content  CellRect
	Clip     CellRect
	Border   ntlayout.Edges
	Overflow ntlayout.Point
	Absolute bool
}

// Solved holds the rounded cell geometry of a solved terminal layout tree.
type Solved struct {
	Cols  int
	Rows  int
	Order []NodeBox
	byID  map[ntlayout.NodeID]int
}

// Solve computes layout at (cols, rows) and snaps all coordinates cumulatively
// onto the 1-cell terminal grid via [round.ToGrid].
func Solve(tree ntlayout.Tree, root ntlayout.NodeID, cols, rows int) Solved {
	cols = max(0, cols)
	rows = max(0, rows)
	if tree == nil || root == ntlayout.NoNode {
		return Solved{Cols: cols, Rows: rows}
	}

	ntlayout.ComputeLayout(
		tree,
		root,
		ntlayout.NewSize(ntlayout.Definite(float32(cols)), ntlayout.Definite(float32(rows))),
	)
	round.ToGrid(tree, root, 1)

	res := Solved{
		Cols: cols,
		Rows: rows,
		byID: make(map[ntlayout.NodeID]int),
	}
	viewportClip := CellRect{X: 0, Y: 0, Width: cols, Height: rows}

	var normalPass, absPass []NodeBox
	var walk func(id ntlayout.NodeID, parentX, parentY float32, ancestorClip CellRect, inAbsSubtree bool)
	walk = func(id ntlayout.NodeID, parentX, parentY float32, ancestorClip CellRect, inAbsSubtree bool) {
		style := tree.Style(id)
		if style == nil || style.Display == ntlayout.DisplayNone {
			return
		}
		lay := tree.NodeState(id).Final
		absX := parentX + lay.Location.X
		absY := parentY + lay.Location.Y

		outer := CellRect{
			X:      int(math.Round(float64(absX))),
			Y:      int(math.Round(float64(absY))),
			Width:  int(math.Round(float64(lay.Size.Width))),
			Height: int(math.Round(float64(lay.Size.Height))),
		}
		cb := lay.ContentBox()
		content := CellRect{
			X:      int(math.Round(float64(parentX + cb.Origin.X))),
			Y:      int(math.Round(float64(parentY + cb.Origin.Y))),
			Width:  int(math.Round(float64(cb.Size.Width))),
			Height: int(math.Round(float64(cb.Size.Height))),
		}

		isAbs := inAbsSubtree || style.Position == ntlayout.PositionAbsolute
		box := NodeBox{
			ID:       id,
			Outer:    outer,
			Content:  content,
			Clip:     ancestorClip,
			Border:   lay.Border,
			Absolute: isAbs,
		}
		if isAbs {
			absPass = append(absPass, box)
		} else {
			normalPass = append(normalPass, box)
		}

		childClip := ancestorClip
		if style.Overflow.Width == ntlayout.OverflowClip || style.Overflow.Width == ntlayout.OverflowScroll ||
			style.Overflow.Height == ntlayout.OverflowClip || style.Overflow.Height == ntlayout.OverflowScroll {
			// Clip children to the padding box (inside borders).
			pb := lay.PaddingBox()
			padRect := CellRect{
				X:      int(math.Round(float64(parentX + pb.Origin.X))),
				Y:      int(math.Round(float64(parentY + pb.Origin.Y))),
				Width:  int(math.Round(float64(pb.Size.Width))),
				Height: int(math.Round(float64(pb.Size.Height))),
			}
			childClip = childClip.Intersect(padRect)
		}

		for _, ch := range tree.Children(id) {
			walk(ch, absX, absY, childClip, isAbs)
		}
	}

	rootLay := tree.NodeState(root).Final
	walk(root, -rootLay.Location.X, -rootLay.Location.Y, viewportClip, false)

	res.Order = make([]NodeBox, 0, len(normalPass)+len(absPass))
	res.Order = append(res.Order, normalPass...)
	res.Order = append(res.Order, absPass...)
	for i, b := range res.Order {
		res.byID[b.ID] = i
	}
	return res
}

// Box returns the solved [NodeBox] for id.
func (s Solved) Box(id ntlayout.NodeID) (NodeBox, bool) {
	idx, ok := s.byID[id]
	if !ok {
		return NodeBox{}, false
	}
	return s.Order[idx], true
}

// OuterRect returns id's rounded border-box [CellRect].
func (s Solved) OuterRect(id ntlayout.NodeID) (CellRect, bool) {
	b, ok := s.Box(id)
	return b.Outer, ok
}

// ContentRect returns id's rounded inner content-box [CellRect].
func (s Solved) ContentRect(id ntlayout.NodeID) (CellRect, bool) {
	b, ok := s.Box(id)
	return b.Content, ok
}

// HitTest returns all visible nodes whose clipped border-box contains (col, row),
// ordered from topmost/innermost painted node to outermost root.
func (s Solved) HitTest(col, row int) []ntlayout.NodeID {
	if col < 0 || row < 0 || col >= s.Cols || row >= s.Rows {
		return nil
	}
	var hits []ntlayout.NodeID
	for i := len(s.Order) - 1; i >= 0; i-- {
		b := s.Order[i]
		vis := b.Outer.Intersect(b.Clip)
		if vis.Contains(col, row) {
			hits = append(hits, b.ID)
		}
	}
	return hits
}

// BorderGlyphs defines the box-drawing characters used to stroke 1-cell borders
// and collapsed border junctions.
type BorderGlyphs struct {
	Horizontal  string
	Vertical    string
	TopLeft     string
	TopRight    string
	BottomLeft  string
	BottomRight string
	TeeDown     string // ┬
	TeeUp       string // ┴
	TeeRight    string // ├
	TeeLeft     string // ┤
	Cross       string // ┼
}

var (
	// BorderLight draws sharp single-line Unicode box borders (`┌─┬─┐`).
	BorderLight = BorderGlyphs{
		Horizontal: "─", Vertical: "│",
		TopLeft: "┌", TopRight: "┐", BottomLeft: "└", BottomRight: "┘",
		TeeDown: "┬", TeeUp: "┴", TeeRight: "├", TeeLeft: "┤", Cross: "┼",
	}
	// BorderRounded draws rounded corners (`╭─╮`) with standard single-line junctions (`┬┼┴`).
	BorderRounded = BorderGlyphs{
		Horizontal: "─", Vertical: "│",
		TopLeft: "╭", TopRight: "╮", BottomLeft: "╰", BottomRight: "╯",
		TeeDown: "┬", TeeUp: "┴", TeeRight: "├", TeeLeft: "┤", Cross: "┼",
	}
	// BorderHeavy draws heavy Unicode box borders (`┏━┳━┓`).
	BorderHeavy = BorderGlyphs{
		Horizontal: "━", Vertical: "┃",
		TopLeft: "┏", TopRight: "┓", BottomLeft: "┗", BottomRight: "┛",
		TeeDown: "┳", TeeUp: "┻", TeeRight: "┣", TeeLeft: "┫", Cross: "╋",
	}
)

// RenderOptions configures terminal composition over a [Solved] layout.
type RenderOptions struct {
	// Views maps node IDs to styled ANSI strings rendered inside each node's Content box.
	Views map[ntlayout.NodeID]string
	// Scroll maps node IDs to (scrollX, scrollY) cell offsets for scrollable/clipped slots.
	Scroll map[ntlayout.NodeID]image.Point
	// BorderGlyphs selects the box-drawing glyph set (defaults to BorderLight).
	BorderGlyphs BorderGlyphs
	// BorderStyle optionally styles drawn border glyphs (e.g. foreground color).
	BorderStyle lipgloss.Style
	// MergeBorders collapses touching or overlapping 1-cell box borders into
	// clean Unicode junctions (`┬`, `┴`, `├`, `┤`, `┼`).
	MergeBorders bool
}

const (
	dirNorth uint8 = 1 << iota
	dirEast
	dirSouth
	dirWest
)

// Render composites slot views and 1-cell box borders onto a Lip Gloss v2
// [lipgloss.Canvas] of size (solved.Cols, solved.Rows).
func Render(solved Solved, opts RenderOptions) string {
	if solved.Cols <= 0 || solved.Rows <= 0 {
		return ""
	}
	glyphs := opts.BorderGlyphs
	if glyphs.Horizontal == "" {
		glyphs = BorderLight
	}

	canvas := lipgloss.NewCanvas(solved.Cols, solved.Rows)
	var layers []*lipgloss.Layer
	var apcPrefix strings.Builder

	var mergedMask []uint8
	if opts.MergeBorders {
		mergedMask = make([]uint8, solved.Cols*solved.Rows)
	}

	z := 1
	for _, box := range solved.Order {
		// 1. Record or draw node borders.
		if hasAnyBorder(box.Border) && !box.Outer.Empty() {
			if opts.MergeBorders {
				stampBorderMask(mergedMask, solved.Cols, solved.Rows, box)
			} else {
				layers = appendSingleBoxBorder(layers, solved.Cols, solved.Rows, box, glyphs, opts.BorderStyle, &z)
			}
		}

		// 2. Clip and compose slot view inside Content ∩ Clip.
		rawView, hasView := opts.Views[box.ID]
		if !hasView || rawView == "" {
			continue
		}
		vis := box.Content.Intersect(box.Clip)
		if vis.Empty() {
			continue
		}

		cleanView, apc := extractKittyAPC(rawView)
		if apc != "" {
			apcPrefix.WriteString(apc)
		}
		cleanView = sanitizeCellText(cleanView)

		scroll := opts.Scroll[box.ID]
		cropLeft := max(0, scroll.X+(vis.X-box.Content.X))
		cropTop := max(0, scroll.Y+(vis.Y-box.Content.Y))
		clipped := clipANSIBlock(cleanView, cropLeft, cropTop, vis.Width, vis.Height)
		if clipped != "" {
			layers = append(layers, lipgloss.NewLayer(clipped).X(vis.X).Y(vis.Y).Z(z))
			z++
		}
	}

	if opts.MergeBorders {
		layers = appendMergedBorders(layers, solved.Cols, solved.Rows, mergedMask, glyphs, opts.BorderStyle, &z)
	}

	if len(layers) > 0 {
		canvas.Compose(lipgloss.NewCompositor(layers...))
	}

	rendered := canvas.Render()
	if apcPrefix.Len() == 0 {
		return rendered
	}
	return apcPrefix.String() + rendered
}

func hasAnyBorder(b ntlayout.Edges) bool {
	return b.Top >= 1 || b.Right >= 1 || b.Bottom >= 1 || b.Left >= 1
}

func stampBorderMask(mask []uint8, cols, rows int, box NodeBox) {
	r := box.Outer
	clip := box.Clip
	setBit := func(x, y int, bits uint8) {
		if x >= 0 && x < cols && y >= 0 && y < rows && clip.Contains(x, y) {
			mask[y*cols+x] |= bits
		}
	}

	hasT := box.Border.Top >= 1
	hasB := box.Border.Bottom >= 1
	hasL := box.Border.Left >= 1
	hasR := box.Border.Right >= 1

	if hasT && r.Height >= 1 {
		y := r.Y
		for x := r.X; x < r.X+r.Width; x++ {
			var b uint8
			if x > r.X {
				b |= dirWest
			}
			if x < r.X+r.Width-1 {
				b |= dirEast
			}
			if b == 0 {
				b = dirEast | dirWest
			}
			setBit(x, y, b)
		}
	}
	if hasB && r.Height >= 1 {
		y := r.Y + r.Height - 1
		for x := r.X; x < r.X+r.Width; x++ {
			var b uint8
			if x > r.X {
				b |= dirWest
			}
			if x < r.X+r.Width-1 {
				b |= dirEast
			}
			if b == 0 {
				b = dirEast | dirWest
			}
			setBit(x, y, b)
		}
	}
	if hasL && r.Width >= 1 {
		x := r.X
		for y := r.Y; y < r.Y+r.Height; y++ {
			var b uint8
			if y > r.Y {
				b |= dirNorth
			}
			if y < r.Y+r.Height-1 {
				b |= dirSouth
			}
			if b == 0 {
				b = dirNorth | dirSouth
			}
			setBit(x, y, b)
		}
	}
	if hasR && r.Width >= 1 {
		x := r.X + r.Width - 1
		for y := r.Y; y < r.Y+r.Height; y++ {
			var b uint8
			if y > r.Y {
				b |= dirNorth
			}
			if y < r.Y+r.Height-1 {
				b |= dirSouth
			}
			if b == 0 {
				b = dirNorth | dirSouth
			}
			setBit(x, y, b)
		}
	}
}

func appendSingleBoxBorder(layers []*lipgloss.Layer, cols, rows int, box NodeBox, glyphs BorderGlyphs, style lipgloss.Style, z *int) []*lipgloss.Layer {
	localMask := make([]uint8, cols*rows)
	stampBorderMask(localMask, cols, rows, box)
	return appendMergedBorders(layers, cols, rows, localMask, glyphs, style, z)
}

func appendMergedBorders(layers []*lipgloss.Layer, cols, rows int, mask []uint8, glyphs BorderGlyphs, style lipgloss.Style, z *int) []*lipgloss.Layer {
	for y := range rows {
		for x := range cols {
			m := mask[y*cols+x]
			if m == 0 {
				continue
			}
			ch := maskToGlyph(m, glyphs)
			if ch == "" {
				continue
			}
			rendered := style.Render(ch)
			layers = append(layers, lipgloss.NewLayer(rendered).X(x).Y(y).Z(*z))
			*z++
		}
	}
	return layers
}

func maskToGlyph(m uint8, g BorderGlyphs) string {
	switch m {
	case dirNorth | dirEast | dirSouth | dirWest:
		return g.Cross
	case dirEast | dirSouth | dirWest:
		return g.TeeDown
	case dirNorth | dirEast | dirWest:
		return g.TeeUp
	case dirNorth | dirEast | dirSouth:
		return g.TeeRight
	case dirNorth | dirSouth | dirWest:
		return g.TeeLeft
	case dirEast | dirSouth:
		return g.TopLeft
	case dirSouth | dirWest:
		return g.TopRight
	case dirNorth | dirEast:
		return g.BottomLeft
	case dirNorth | dirWest:
		return g.BottomRight
	case dirNorth | dirSouth, dirNorth, dirSouth:
		return g.Vertical
	case dirEast | dirWest, dirEast, dirWest:
		return g.Horizontal
	default:
		return ""
	}
}

func clipANSIBlock(s string, cropLeft, cropTop, width, height int) string {
	if width <= 0 || height <= 0 || s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if cropTop >= len(lines) {
		return ""
	}
	endRow := min(len(lines), cropTop+height)
	var b strings.Builder
	for i := cropTop; i < endRow; i++ {
		if i > cropTop {
			b.WriteByte('\n')
		}
		cut := ansi.Cut(lines[i], cropLeft, cropLeft+width)
		b.WriteString(cut)
	}
	return b.String()
}

// sanitizeCellText normalizes invalid UTF-8, CRLF, tabs, and non-ANSI C0/C1
// control runes so terminal cell buffers and width calculations agree on every
// grapheme cluster boundary.
func sanitizeCellText(s string) string {
	if s == "" {
		return ""
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\r' {
			if i+1 < len(s) && s[i+1] == '\n' {
				b.WriteByte('\n')
				i += 2
				continue
			}
			i++
			continue
		}
		if c == '\t' {
			b.WriteString("    ")
			i++
			continue
		}
		if c < 0x20 && c != '\n' && c != '\x1b' && c != '\x07' {
			i++
			continue
		}
		if c == 0x7f {
			i++
			continue
		}
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		// Decode multi-byte UTF-8 rune (guaranteed valid after ToValidUTF8).
		// Strip C1 control runes (U+0080..U+009F, encoded as 0xC2 0x80..0x9F)
		// and zero-width lone variation/surrogate artifacts if any.
		if c == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f {
			i += 2
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// extractKittyAPC strips zero-width Kitty graphics APC transmissions (`ESC _ G ... ST/BEL`)
// from s so terminal cell buffers only see displayable graphemes and SGR codes,
// returning both the cleaned cell text and sanitized canonical APC sequences.
func extractKittyAPC(s string) (clean string, apc string) {
	const escG = "\x1b_G"
	idx := strings.Index(s, escG)
	if idx < 0 {
		return s, ""
	}
	var textBuf, apcBuf strings.Builder
	rest := s
	for {
		i := strings.Index(rest, escG)
		if i < 0 {
			textBuf.WriteString(rest)
			break
		}
		textBuf.WriteString(rest[:i])
		after := rest[i:]
		endST := strings.Index(after, "\x1b\\")
		endBEL := strings.IndexByte(after, '\x07')
		end := -1
		endLen := 0
		if endST >= 0 && (endBEL < 0 || endST < endBEL) {
			end = endST
			endLen = 2
		} else if endBEL >= 0 {
			end = endBEL
			endLen = 1
		}
		if end < 0 {
			// Drop unterminated APC sequence so malformed input cannot leave the
			// host terminal wedged inside an open APC state.
			break
		}
		body := after[len(escG):end]
		if isPrintableASCII(body) {
			apcBuf.WriteString(escG)
			apcBuf.WriteString(body)
			apcBuf.WriteString("\x1b\\")
		} else {
			apcBuf.WriteString(escG)
			for j := 0; j < len(body); j++ {
				if body[j] >= 0x20 && body[j] <= 0x7e {
					apcBuf.WriteByte(body[j])
				}
			}
			apcBuf.WriteString("\x1b\\")
		}
		rest = after[end+endLen:]
	}
	return textBuf.String(), apcBuf.String()
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}
