// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package px adapts ntlayout to logical CSS pixel and HiDPI raster surfaces
// backed by nimbleterminal.dev/nttypeset and embedded nimbleterminal.dev/ntfonts.
//
// px sits above nttypeset: ntlayout solves 2D CSS Grid, Flexbox, and Block box
// geometry in logical pixels and snaps cumulatively to the device-pixel grid via
// round.ToGrid(tree, root, 1/dpr), while nttypeset shapes, wraps, and rasterizes
// rich styled paragraphs, code blocks, and tables inside leaf content boxes.
//
// Portability: px builds and tests under standard Go (native, GOOS=js
// GOARCH=wasm, GOOS=wasip1 GOARCH=wasm) and TinyGo -target=wasip1. TinyGo's
// browser target (-target=wasm, GOOS=js) is currently unsupported because
// nttypeset's transitive ntconfine dependency references os.SameFile, which
// TinyGo 0.45.0 omits on GOOS=js.
package px

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"nimbleterminal.dev/ntfonts"
	"nimbleterminal.dev/nttypeset"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

// NewDefaultEngine creates an [nttypeset.Engine] preloaded with [ntfonts.Embedded]
// OFL font families so pixel layout slots work out of the box in native Go and WASM.
func NewDefaultEngine(opts ...nttypeset.Option) (*nttypeset.Engine, error) {
	all := make([]nttypeset.Option, 0, len(opts)+1)
	all = append(all, nttypeset.WithFonts(ntfonts.Embedded))
	all = append(all, opts...)
	return nttypeset.NewEngine(all...)
}

// ParagraphDocument is a convenience helper constructing a single-paragraph
// [nttypeset.Document] at fontSize layout pixels (0 uses nttypeset's default 25).
func ParagraphDocument(text string, fontSize int, ink color.RGBA) *nttypeset.Document {
	return &nttypeset.Document{
		Blocks: []nttypeset.Block{
			{
				Kind: nttypeset.KindParagraph,
				Size: fontSize,
				Spans: []nttypeset.Span{
					{Text: text, Ink: ink},
				},
			},
		},
	}
}

// UnitPolicy governs how unit hints on [ntlayout.Dimension] values map into
// logical CSS pixels.
//
// By default (`UnitPolicy{}`), unitless lengths and `px` map 1:1 to logical
// pixels, while `ch`, `row`, and `m` fail closed with [*ntlayout.UnitError]
// unless explicit scale factors are provided.
type UnitPolicy struct {
	PxPerCh    float32
	PxPerRow   float32
	PxPerMeter float32
}

// DefaultUnitPolicy returns the default pixel unit policy (`1px == 1` unit).
func DefaultUnitPolicy() UnitPolicy { return UnitPolicy{} }

// ValidateAndScaleTree validates all unit hints in the subtree rooted at root
// against policy and scales any configured `ch`, `row`, or `m` lengths into `px`.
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
	if s.Size.Width, err = scaleDim(s.Size.Width, policy); err != nil {
		return s, err
	}
	if s.Size.Height, err = scaleDim(s.Size.Height, policy); err != nil {
		return s, err
	}
	if s.MinSize.Width, err = scaleDim(s.MinSize.Width, policy); err != nil {
		return s, err
	}
	if s.MinSize.Height, err = scaleDim(s.MinSize.Height, policy); err != nil {
		return s, err
	}
	if s.MaxSize.Width, err = scaleDim(s.MaxSize.Width, policy); err != nil {
		return s, err
	}
	if s.MaxSize.Height, err = scaleDim(s.MaxSize.Height, policy); err != nil {
		return s, err
	}
	if s.FlexBasis, err = scaleDim(s.FlexBasis, policy); err != nil {
		return s, err
	}
	if s.Gap.Width, err = scaleDim(s.Gap.Width, policy); err != nil {
		return s, err
	}
	if s.Gap.Height, err = scaleDim(s.Gap.Height, policy); err != nil {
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
	if s.GridTemplateColumns, err = scaleTemplate(s.GridTemplateColumns, policy); err != nil {
		return s, err
	}
	if s.GridTemplateRows, err = scaleTemplate(s.GridTemplateRows, policy); err != nil {
		return s, err
	}
	if s.GridAutoColumns, err = scaleTracks(s.GridAutoColumns, policy); err != nil {
		return s, err
	}
	if s.GridAutoRows, err = scaleTracks(s.GridAutoRows, policy); err != nil {
		return s, err
	}
	return s, nil
}

func scaleEdges(e ntlayout.EdgeDims, policy UnitPolicy) (ntlayout.EdgeDims, error) {
	var err error
	if e.Top, err = scaleDim(e.Top, policy); err != nil {
		return e, err
	}
	if e.Right, err = scaleDim(e.Right, policy); err != nil {
		return e, err
	}
	if e.Bottom, err = scaleDim(e.Bottom, policy); err != nil {
		return e, err
	}
	if e.Left, err = scaleDim(e.Left, policy); err != nil {
		return e, err
	}
	return e, nil
}

func scaleTemplate(tpl ntlayout.GridTemplate, policy UnitPolicy) (ntlayout.GridTemplate, error) {
	if len(tpl.Tracks) == 0 {
		return tpl, nil
	}
	out := tpl
	out.Tracks = make([]ntlayout.TrackDef, len(tpl.Tracks))
	copy(out.Tracks, tpl.Tracks)
	for i := range out.Tracks {
		var err error
		if out.Tracks[i].Repeat == ntlayout.RepeatNone {
			if out.Tracks[i].Single, err = scaleTrackSize(out.Tracks[i].Single, policy); err != nil {
				return tpl, err
			}
		} else {
			if out.Tracks[i].Tracks, err = scaleTracks(out.Tracks[i].Tracks, policy); err != nil {
				return tpl, err
			}
		}
	}
	return out, nil
}

func scaleTracks(tracks []ntlayout.TrackSize, policy UnitPolicy) ([]ntlayout.TrackSize, error) {
	if len(tracks) == 0 {
		return nil, nil
	}
	out := make([]ntlayout.TrackSize, len(tracks))
	for i, ts := range tracks {
		var err error
		if out[i], err = scaleTrackSize(ts, policy); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scaleTrackSize(ts ntlayout.TrackSize, policy UnitPolicy) (ntlayout.TrackSize, error) {
	var err error
	if ts.Min, err = scaleBreadth(ts.Min, policy); err != nil {
		return ts, err
	}
	if ts.Max, err = scaleBreadth(ts.Max, policy); err != nil {
		return ts, err
	}
	if ts.Syntax == ntlayout.TrackSyntaxFitContent {
		if ts.Limit, err = scaleDim(ts.Limit, policy); err != nil {
			return ts, err
		}
	}
	return ts, nil
}

func scaleBreadth(tb ntlayout.TrackBreadth, policy UnitPolicy) (ntlayout.TrackBreadth, error) {
	if tb.Kind != ntlayout.BreadthLength && !(tb.Kind == ntlayout.BreadthFitContent && tb.Value >= 0) {
		return tb, nil
	}
	d, err := scaleDim(ntlayout.Dimension{Kind: ntlayout.DimLength, Value: tb.Value, Unit: tb.Unit}, policy)
	if err != nil {
		return tb, err
	}
	tb.Value = d.Value
	tb.Unit = d.Unit
	return tb, nil
}

func scaleDim(d ntlayout.Dimension, policy UnitPolicy) (ntlayout.Dimension, error) {
	if d.Kind != ntlayout.DimLength {
		return d, nil
	}
	switch d.Unit {
	case ntlayout.UnitNone, ntlayout.UnitPx:
		return d, nil
	case ntlayout.UnitCh:
		if policy.PxPerCh <= 0 {
			return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: "ch"}
		}
		return ntlayout.Dimension{Kind: ntlayout.DimLength, Value: d.Value * policy.PxPerCh, Unit: ntlayout.UnitPx}, nil
	case ntlayout.UnitRow:
		if policy.PxPerRow <= 0 {
			return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: "row"}
		}
		return ntlayout.Dimension{Kind: ntlayout.DimLength, Value: d.Value * policy.PxPerRow, Unit: ntlayout.UnitPx}, nil
	case ntlayout.UnitM:
		if policy.PxPerMeter <= 0 {
			return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: "m"}
		}
		return ntlayout.Dimension{Kind: ntlayout.DimLength, Value: d.Value * policy.PxPerMeter, Unit: ntlayout.UnitPx}, nil
	default:
		return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: d.Unit.String()}
	}
}

// TypesetSlot binds an [nttypeset.Document] and [nttypeset.Engine] to a leaf
// node in an ntlayout tree, providing cached intrinsic/extrinsic measurement and
// DPR-scaled RGBA glyph rasterization.
//
// Like [nttypeset.Engine], a TypesetSlot is not safe for concurrent use across
// goroutines without external synchronization.
type TypesetSlot struct {
	Engine  *nttypeset.Engine
	Doc     *nttypeset.Document
	Palette nttypeset.Palette
	Options nttypeset.LayoutOptions

	byWidth    map[int]*nttypeset.Layout
	minWordDoc *nttypeset.Document
}

// NewTypesetSlot constructs a [TypesetSlot] using [nttypeset.DarkPalette] by default.
func NewTypesetSlot(engine *nttypeset.Engine, doc *nttypeset.Document) *TypesetSlot {
	return &TypesetSlot{
		Engine:  engine,
		Doc:     doc,
		Palette: nttypeset.DarkPalette(),
		byWidth: make(map[int]*nttypeset.Layout, 4),
	}
}

// Invalidate clears cached width layouts (call after mutating Doc or Engine fonts).
func (ts *TypesetSlot) Invalidate() {
	clear(ts.byWidth)
	ts.minWordDoc = nil
}

func (ts *TypesetSlot) layoutAtContentWidth(ctx context.Context, contentW int) (*nttypeset.Layout, image.Rectangle, error) {
	contentW = max(1, contentW)
	pageW := contentW + 2*nttypeset.Margin
	lay, ok := ts.byWidth[pageW]
	if !ok {
		var err error
		lay, err = ts.Engine.Layout(ts.Doc, pageW, ts.Options)
		if err != nil {
			return nil, image.Rectangle{}, err
		}
		if err := lay.Complete(ctx); err != nil {
			return nil, image.Rectangle{}, err
		}
		if len(ts.byWidth) >= 8 {
			clear(ts.byWidth)
		}
		ts.byWidth[pageW] = lay
	}
	return lay, contentBounds(lay), nil
}

func contentBounds(lay *nttypeset.Layout) image.Rectangle {
	var union image.Rectangle
	for _, r := range lay.Bounds() {
		if r.Empty() {
			continue
		}
		if union.Empty() {
			union = r
		} else {
			union = union.Union(r)
		}
	}
	if union.Empty() {
		return image.Rectangle{}
	}
	// Translate out of nttypeset's Margin-padded page coordinate frame so (0,0)
	// aligns tightly with the CSS content box top-left.
	w := max(0, union.Max.X-nttypeset.Margin)
	h := max(0, union.Max.Y-nttypeset.Margin)
	return image.Rect(0, 0, w, h)
}

func (ts *TypesetSlot) minContentWidth(ctx context.Context) int {
	if ts.Doc == nil || ts.Engine == nil {
		return 0
	}
	// Measure longest whitespace-delimited token by laying out a narrow probe.
	if ts.minWordDoc == nil {
		var words []string
		for _, blk := range ts.Doc.Blocks {
			for _, sp := range blk.Spans {
				words = append(words, strings.Fields(sp.Text)...)
			}
		}
		if len(words) == 0 {
			return 1
		}
		blocks := make([]nttypeset.Block, 0, len(words))
		fontSize := 25
		if len(ts.Doc.Blocks) > 0 && ts.Doc.Blocks[0].Size > 0 {
			fontSize = ts.Doc.Blocks[0].Size
		}
		for _, w := range words {
			blocks = append(blocks, nttypeset.Block{
				Kind:  nttypeset.KindParagraph,
				Size:  fontSize,
				Spans: []nttypeset.Span{{Text: w}},
			})
		}
		ts.minWordDoc = &nttypeset.Document{Blocks: blocks}
	}
	lay, err := ts.Engine.Layout(ts.minWordDoc, 8192+2*nttypeset.Margin, nttypeset.LayoutOptions{})
	if err != nil {
		return 1
	}
	if err := lay.Complete(ctx); err != nil {
		return 1
	}
	b := contentBounds(lay)
	return max(1, b.Dx())
}

// Measure returns an [ntlayout.MeasureFunc] measuring the typeset document in
// logical CSS pixels under MinContent, MaxContent, and Definite constraints.
func (ts *TypesetSlot) Measure() ntlayout.MeasureFunc {
	return func(known ntlayout.Size[ntlayout.Option[float32]], avail ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
		if ts == nil || ts.Engine == nil || ts.Doc == nil || len(ts.Doc.Blocks) == 0 {
			w, _ := known.Width.Unwrap()
			h, _ := known.Height.Unwrap()
			return ntlayout.NewSize(w, h)
		}
		ctx := context.Background()

		var probeW int
		shrinkWrap := false
		if kw, ok := known.Width.Unwrap(); ok {
			probeW = max(1, int(math.Ceil(float64(kw))))
		} else {
			switch avail.Width.Kind {
			case ntlayout.AvailMinContent:
				probeW = ts.minContentWidth(ctx)
				shrinkWrap = true
			case ntlayout.AvailMaxContent:
				probeW = 16384
				shrinkWrap = true
			case ntlayout.AvailDefinite:
				// Check unwrapped max-content width first so CSS shrink-to-fit never
				// over-expands short single-line labels to the full available width.
				_, maxB, err := ts.layoutAtContentWidth(ctx, 16384)
				lim := max(1, int(math.Floor(float64(avail.Width.Value))))
				if err == nil && maxB.Dx() <= lim {
					outW := float32(maxB.Dx())
					outH := float32(maxB.Dy())
					if kh, ok := known.Height.Unwrap(); ok {
						outH = kh
					}
					return ntlayout.NewSize(outW, outH)
				}
				probeW = lim
			}
		}

		_, bounds, err := ts.layoutAtContentWidth(ctx, probeW)
		if err != nil {
			w, _ := known.Width.Unwrap()
			h, _ := known.Height.Unwrap()
			return ntlayout.NewSize(w, h)
		}

		outW := float32(probeW)
		if kw, ok := known.Width.Unwrap(); ok {
			outW = kw
		} else if shrinkWrap {
			outW = float32(bounds.Dx())
		}
		outH := float32(bounds.Dy())
		if kh, ok := known.Height.Unwrap(); ok {
			outH = kh
		}
		return ntlayout.NewSize(outW, outH)
	}
}

// Baseline returns an [ntlayout.BaselineFunc] approximating the first line's
// typographic ascent inside the content box (`0.8 * fontSize`).
func (ts *TypesetSlot) Baseline() ntlayout.BaselineFunc {
	return func(size ntlayout.Size[float32]) float32 {
		fontSize := float32(25)
		if ts != nil && ts.Doc != nil && len(ts.Doc.Blocks) > 0 && ts.Doc.Blocks[0].Size > 0 {
			fontSize = float32(ts.Doc.Blocks[0].Size)
		}
		base := fontSize * 0.8
		if size.Height > 0 && base > size.Height {
			return size.Height
		}
		return base
	}
}

// Raster renders the typeset document at logical content width logicalW into a
// physical device-pixel RGBA buffer of size devPixels.
func (ts *TypesetSlot) Raster(
	ctx context.Context,
	logicalW, logicalH int,
	devPixels image.Point,
	scroll image.Point,
) (*image.RGBA, error) {
	if devPixels.X <= 0 || devPixels.Y <= 0 || logicalW <= 0 || logicalH <= 0 {
		return image.NewRGBA(image.Rectangle{}), nil
	}
	lay, _, err := ts.layoutAtContentWidth(ctx, logicalW)
	if err != nil {
		return nil, err
	}
	view := nttypeset.View{
		Left:   nttypeset.Margin + max(0, scroll.X),
		Top:    nttypeset.Margin + max(0, scroll.Y),
		Width:  logicalW,
		Height: logicalH,
		Scale:  float64(devPixels.X) / float64(logicalW),
		Pixels: devPixels,
	}
	return lay.Raster(ctx, view, nttypeset.RasterOptions{Palette: ts.Palette})
}

// NodeBox holds both logical CSS pixel geometry and physical device-pixel
// rectangles for a solved node.
type NodeBox struct {
	ID           ntlayout.NodeID
	LogicalOuter ntlayout.Rect
	LogicalInner ntlayout.Rect
	LogicalClip  ntlayout.Rect
	OuterPx      image.Rectangle
	PaddingPx    image.Rectangle
	ContentPx    image.Rectangle
	ClipPx       image.Rectangle
	BorderPx     image.Rectangle // border widths: Min.X=Left, Min.Y=Top, Max.X=Right, Max.Y=Bottom in device px
	Absolute     bool
}

// Solved holds the DPR-snapped geometry of a pixel layout tree.
type Solved struct {
	LogicalSize ntlayout.Size[float32]
	DeviceSize  image.Point
	DPR         float32
	Order       []NodeBox
	byID        map[ntlayout.NodeID]int
}

// Solve computes layout in logical CSS pixels `(logicalWidth, logicalHeight)` and
// snaps cumulatively onto the physical device-pixel grid (`step = 1 / dpr`).
func Solve(tree ntlayout.Tree, root ntlayout.NodeID, logicalWidth, logicalHeight, dpr float32) Solved {
	logicalWidth = max(0, logicalWidth)
	logicalHeight = max(0, logicalHeight)
	if dpr <= 0 || math.IsNaN(float64(dpr)) || math.IsInf(float64(dpr), 0) {
		dpr = 1
	}
	devSize := image.Point{
		X: int(math.Round(float64(logicalWidth * dpr))),
		Y: int(math.Round(float64(logicalHeight * dpr))),
	}
	if tree == nil || root == ntlayout.NoNode {
		return Solved{
			LogicalSize: ntlayout.NewSize(logicalWidth, logicalHeight),
			DeviceSize:  devSize,
			DPR:         dpr,
		}
	}

	ntlayout.ComputeLayout(
		tree,
		root,
		ntlayout.NewSize(ntlayout.Definite(logicalWidth), ntlayout.Definite(logicalHeight)),
	)
	round.ToGrid(tree, root, 1.0/dpr)

	toDev := func(v float32) int {
		return int(math.Round(float64(v * dpr)))
	}
	rectToDev := func(r ntlayout.Rect) image.Rectangle {
		x0 := toDev(r.Origin.X)
		y0 := toDev(r.Origin.Y)
		x1 := toDev(r.Origin.X + r.Size.Width)
		y1 := toDev(r.Origin.Y + r.Size.Height)
		return image.Rect(x0, y0, x1, y1)
	}

	viewportLogical := ntlayout.Rect{
		Origin: ntlayout.Point{X: 0, Y: 0},
		Size:   ntlayout.NewSize(logicalWidth, logicalHeight),
	}
	viewportDev := image.Rect(0, 0, devSize.X, devSize.Y)

	var normalPass, absPass []NodeBox
	var walk func(id ntlayout.NodeID, parentX, parentY float32, logClip ntlayout.Rect, devClip image.Rectangle, inAbs bool)
	walk = func(id ntlayout.NodeID, parentX, parentY float32, logClip ntlayout.Rect, devClip image.Rectangle, inAbs bool) {
		style := tree.Style(id)
		if style == nil || style.Display == ntlayout.DisplayNone {
			return
		}
		lay := tree.NodeState(id).Final
		absX := parentX + lay.Location.X
		absY := parentY + lay.Location.Y

		logOuter := ntlayout.Rect{
			Origin: ntlayout.Point{X: absX, Y: absY},
			Size:   lay.Size,
		}
		pb := lay.PaddingBox()
		logPad := ntlayout.Rect{
			Origin: ntlayout.Point{X: parentX + pb.Origin.X, Y: parentY + pb.Origin.Y},
			Size:   pb.Size,
		}
		cb := lay.ContentBox()
		logInner := ntlayout.Rect{
			Origin: ntlayout.Point{X: parentX + cb.Origin.X, Y: parentY + cb.Origin.Y},
			Size:   cb.Size,
		}

		outerPx := rectToDev(logOuter)
		padPx := rectToDev(logPad)
		contentPx := rectToDev(logInner)

		isAbs := inAbs || style.Position == ntlayout.PositionAbsolute
		box := NodeBox{
			ID:           id,
			LogicalOuter: logOuter,
			LogicalInner: logInner,
			LogicalClip:  logClip,
			OuterPx:      outerPx,
			PaddingPx:    padPx,
			ContentPx:    contentPx,
			ClipPx:       devClip,
			BorderPx: image.Rectangle{
				Min: image.Point{X: max(0, padPx.Min.X-outerPx.Min.X), Y: max(0, padPx.Min.Y-outerPx.Min.Y)},
				Max: image.Point{X: max(0, outerPx.Max.X-padPx.Max.X), Y: max(0, outerPx.Max.Y-padPx.Max.Y)},
			},
			Absolute: isAbs,
		}
		if isAbs {
			absPass = append(absPass, box)
		} else {
			normalPass = append(normalPass, box)
		}

		nextLogClip := logClip
		nextDevClip := devClip
		if style.Overflow.Width == ntlayout.OverflowClip || style.Overflow.Width == ntlayout.OverflowScroll ||
			style.Overflow.Height == ntlayout.OverflowClip || style.Overflow.Height == ntlayout.OverflowScroll {
			nextLogClip = intersectLogical(logClip, logPad)
			nextDevClip = devClip.Intersect(padPx)
		}
		for _, ch := range tree.Children(id) {
			walk(ch, absX, absY, nextLogClip, nextDevClip, isAbs)
		}
	}

	rootLay := tree.NodeState(root).Final
	walk(root, -rootLay.Location.X, -rootLay.Location.Y, viewportLogical, viewportDev, false)

	res := Solved{
		LogicalSize: ntlayout.NewSize(logicalWidth, logicalHeight),
		DeviceSize:  devSize,
		DPR:         dpr,
		Order:       make([]NodeBox, 0, len(normalPass)+len(absPass)),
		byID:        make(map[ntlayout.NodeID]int, len(normalPass)+len(absPass)),
	}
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

// HitTest returns all visible nodes whose clipped logical border-box contains
// (logicalX, logicalY), ordered from topmost/innermost painted node to root.
func (s Solved) HitTest(logicalX, logicalY float32) []ntlayout.NodeID {
	if logicalX < 0 || logicalY < 0 || logicalX >= s.LogicalSize.Width || logicalY >= s.LogicalSize.Height {
		return nil
	}
	var hits []ntlayout.NodeID
	for i := len(s.Order) - 1; i >= 0; i-- {
		b := s.Order[i]
		vis := intersectLogical(b.LogicalOuter, b.LogicalClip)
		if containsLogical(vis, logicalX, logicalY) {
			hits = append(hits, b.ID)
		}
	}
	return hits
}

// SlotPainter paints custom raster content into dst within contentPx, clipped to clipPx.
type SlotPainter func(dst *image.RGBA, contentPx, clipPx image.Rectangle)

// RenderOptions configures RGBA rasterization over a [Solved] pixel layout.
type RenderOptions struct {
	Background   color.Color
	Backgrounds  map[ntlayout.NodeID]color.Color
	BorderColors map[ntlayout.NodeID]color.Color
	TypesetSlots map[ntlayout.NodeID]*TypesetSlot
	Painters     map[ntlayout.NodeID]SlotPainter
	Scroll       map[ntlayout.NodeID]image.Point // logical pixel scroll offsets
}

// Render composites node backgrounds, borders, [TypesetSlot] text, and custom
// [SlotPainter]s into a physical device-pixel [*image.RGBA].
func Render(ctx context.Context, solved Solved, opts RenderOptions) (*image.RGBA, error) {
	dst := image.NewRGBA(image.Rect(0, 0, solved.DeviceSize.X, solved.DeviceSize.Y))
	if solved.DeviceSize.X <= 0 || solved.DeviceSize.Y <= 0 {
		return dst, nil
	}
	if opts.Background != nil {
		draw.Draw(dst, dst.Bounds(), &image.Uniform{C: opts.Background}, image.Point{}, draw.Src)
	}

	for _, box := range solved.Order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		visOuter := box.OuterPx.Intersect(box.ClipPx)
		if visOuter.Empty() {
			continue
		}

		// 1. Background fill.
		if bg, ok := opts.Backgrounds[box.ID]; ok && bg != nil {
			draw.Draw(dst, visOuter, &image.Uniform{C: bg}, image.Point{}, draw.Over)
		}

		// 2. Border strokes.
		if bc, ok := opts.BorderColors[box.ID]; ok && bc != nil {
			drawBordersPx(dst, box, bc)
		}

		visContent := box.ContentPx.Intersect(box.ClipPx)
		if visContent.Empty() {
			continue
		}

		// 3. Typeset slot glyph rasterization.
		if ts, ok := opts.TypesetSlots[box.ID]; ok && ts != nil {
			logW := max(1, int(math.Round(float64(box.LogicalInner.Size.Width))))
			logH := max(1, int(math.Round(float64(box.LogicalInner.Size.Height))))
			devPts := image.Point{X: box.ContentPx.Dx(), Y: box.ContentPx.Dy()}
			if devPts.X > 0 && devPts.Y > 0 {
				tile, err := ts.Raster(ctx, logW, logH, devPts, opts.Scroll[box.ID])
				if err != nil {
					return nil, err
				}
				srcPt := tile.Bounds().Min.Add(visContent.Min.Sub(box.ContentPx.Min))
				draw.Draw(dst, visContent, tile, srcPt, draw.Over)
			}
		}

		// 4. Custom raster painter.
		if painter, ok := opts.Painters[box.ID]; ok && painter != nil {
			painter(dst, box.ContentPx, visContent)
		}
	}
	return dst, nil
}

func drawBordersPx(dst *image.RGBA, box NodeBox, col color.Color) {
	u := &image.Uniform{C: col}
	o := box.OuterPx
	clip := box.ClipPx
	if t := box.BorderPx.Min.Y; t > 0 {
		draw.Draw(dst, image.Rect(o.Min.X, o.Min.Y, o.Max.X, o.Min.Y+t).Intersect(clip), u, image.Point{}, draw.Over)
	}
	if b := box.BorderPx.Max.Y; b > 0 {
		draw.Draw(dst, image.Rect(o.Min.X, o.Max.Y-b, o.Max.X, o.Max.Y).Intersect(clip), u, image.Point{}, draw.Over)
	}
	if l := box.BorderPx.Min.X; l > 0 {
		draw.Draw(dst, image.Rect(o.Min.X, o.Min.Y, o.Min.X+l, o.Max.Y).Intersect(clip), u, image.Point{}, draw.Over)
	}
	if r := box.BorderPx.Max.X; r > 0 {
		draw.Draw(dst, image.Rect(o.Max.X-r, o.Min.Y, o.Max.X, o.Max.Y).Intersect(clip), u, image.Point{}, draw.Over)
	}
}

func intersectLogical(a, b ntlayout.Rect) ntlayout.Rect {
	x0 := max(a.Origin.X, b.Origin.X)
	y0 := max(a.Origin.Y, b.Origin.Y)
	x1 := min(a.Origin.X+a.Size.Width, b.Origin.X+b.Size.Width)
	y1 := min(a.Origin.Y+a.Size.Height, b.Origin.Y+b.Size.Height)
	if x1 <= x0 || y1 <= y0 {
		return ntlayout.Rect{}
	}
	return ntlayout.Rect{
		Origin: ntlayout.Point{X: x0, Y: y0},
		Size:   ntlayout.NewSize(x1-x0, y1-y0),
	}
}

func containsLogical(r ntlayout.Rect, x, y float32) bool {
	return r.Size.Width > 0 && r.Size.Height > 0 &&
		x >= r.Origin.X && x < r.Origin.X+r.Size.Width &&
		y >= r.Origin.Y && y < r.Origin.Y+r.Size.Height
}
