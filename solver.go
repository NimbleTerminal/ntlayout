// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"math"

	"nimbleterminal.dev/ntlayout/internal/block"
	"nimbleterminal.dev/ntlayout/internal/cache"
	"nimbleterminal.dev/ntlayout/internal/flex"
	"nimbleterminal.dev/ntlayout/internal/grid"
)

type runMode uint8

const (
	runComputeSize runMode = iota
	runPerformLayout
)

type solveCtx struct {
	tree         Tree
	opts         Options
	err          error
	ignoreStyleW NodeID
	ignoreStyleH NodeID
}

type nodeOutput struct {
	size        Size[float32]
	contentSize Size[float32]
	baseline    Option[float32] // offset from border-box top
	topMgn      block.MarginSet // collapsed out-of-box top margin (block BFC non-collapsing = zero)
	botMgn      block.MarginSet // collapsed out-of-box bottom margin
	collapsed   bool            // empty collapsible block element whose top & bottom margins adjoin
}

func solveRoot(tree Tree, root NodeID, available Size[AvailableSpace], opts Options) error {
	s := styleOrDefault(tree, root)
	st := tree.NodeState(root)
	if s.Display == DisplayNone {
		zeroSubtree(tree, root)
		return nil
	}

	ctx := &solveCtx{tree: tree, opts: opts, ignoreStyleW: NoNode, ignoreStyleH: NoNode}

	parentBasis := Size[Option[float32]]{
		Width:  available.Width.ToOption(),
		Height: available.Height.ToOption(),
	}
	margin := resolveEdgesFixed(s.Margin, parentBasis.Width)
	padding := resolveEdgesNonNeg(s.Padding, parentBasis.Width)
	border := resolveEdgesNonNeg(s.Border, parentBasis.Width)
	pb := Edges{
		Top:    padding.Top + border.Top,
		Right:  padding.Right + border.Right,
		Bottom: padding.Bottom + border.Bottom,
		Left:   padding.Left + border.Left,
	}

	known := resolveKnownStyleSizes(s, parentBasis, pb)
	// For root block containers with width: auto and definite available width, stretch to available width - margins.
	if known.Width.IsNone() && s.Display == DisplayBlock && available.Width.IsDefinite() {
		stretched := max32(0, available.Width.Value-margin.Horizontal())
		known.Width = Some(clampBorderDim(stretched, s, true, parentBasis, pb))
	} else if known.Width.IsNone() && (s.Display == DisplayGrid || s.Display == DisplayFlex) && available.Width.IsDefinite() {
		// Block-level grid/flex root stretches to available inline space; conformance tests pass AvailMax() for inline-grid/inline-flex roots.
		stretched := max32(0, available.Width.Value-margin.Horizontal())
		known.Width = Some(clampBorderDim(stretched, s, true, parentBasis, pb))
	}
	known = applyAspectRatio(known, s, parentBasis, pb)

	childAvail := Size[AvailableSpace]{
		Width:  subAvail(available.Width, margin.Horizontal()),
		Height: subAvail(available.Height, margin.Vertical()),
	}

	out := ctx.computeNode(root, known, parentBasis, childAvail, runPerformLayout, true)
	if ctx.err != nil {
		return ctx.err
	}
	if st != nil {
		loc := Point{X: margin.Left, Y: margin.Top}
		sb := scrollbarGutter(s)
		lay := Layout{
			Order:     0,
			Location:  loc,
			Size:      out.size,
			Content:   out.contentSize,
			Scrollbar: sb,
			Padding:   padding,
			Border:    border,
			Margin:    margin,
			Baseline:  out.baseline,
		}
		st.Unrounded = lay
		st.Final = lay
		st.Dirty = false
	}
	return nil
}

func zeroSubtree(tree Tree, id NodeID) {
	if st := tree.NodeState(id); st != nil {
		st.Unrounded = Layout{}
		st.Final = Layout{}
		st.Dirty = false
		st.Cache.Clear()
	}
	for _, ch := range tree.Children(id) {
		zeroSubtree(tree, ch)
	}
}

func styleOrDefault(tree Tree, id NodeID) Style {
	if p := tree.Style(id); p != nil {
		return *p
	}
	return DefaultStyle()
}

func (ctx *solveCtx) computeNode(
	id NodeID,
	known Size[Option[float32]],
	parentSize Size[Option[float32]],
	avail Size[AvailableSpace],
	mode runMode,
	isBFC bool,
) nodeOutput {
	if ctx.err != nil {
		return nodeOutput{}
	}
	avail.Width = SanitizeAvailableSpace(avail.Width)
	avail.Height = SanitizeAvailableSpace(avail.Height)
	known = sanitizeKnown(known)

	s := styleOrDefault(ctx.tree, id)
	if s.Display == DisplayNone {
		if mode == runPerformLayout {
			zeroSubtree(ctx.tree, id)
		}
		return nodeOutput{}
	}

	ignoringOwnStyle := id == ctx.ignoreStyleW || id == ctx.ignoreStyleH
	st := ctx.tree.NodeState(id)
	if st != nil && !st.Dirty && !st.Cache.Empty && !isCollapsibleBlock(s, isBFC) && !ignoringOwnStyle {
		if mode == runPerformLayout {
			if cacheMatchesLayout(st.Cache.Final, known, parentSize, avail) {
				l := st.Unrounded
				return nodeOutput{
					size:        l.Size,
					contentSize: l.Content,
					baseline:    l.Baseline,
				}
			}
		} else {
			slot := CacheSlotIndex(known, avail)
			if e := st.Cache.Sizes[slot]; e.Valid &&
				optFloatEq(e.Known.Width, known.Width) &&
				optFloatEq(e.Known.Height, known.Height) &&
				optFloatEq(e.Parent.Width, parentSize.Width) &&
				optFloatEq(e.Parent.Height, parentSize.Height) &&
				availEq(e.Available.Width, avail.Width) &&
				availEq(e.Available.Height, avail.Height) {
				return nodeOutput{size: e.Output, baseline: e.Baseline}
			}
			if cacheMatchesLayout(st.Cache.Final, known, parentSize, avail) {
				l := st.Unrounded
				return nodeOutput{
					size:        l.Size,
					contentSize: l.Content,
					baseline:    l.Baseline,
				}
			}
		}
	}

	padding := resolveEdgesNonNeg(s.Padding, parentSize.Width)
	border := resolveEdgesNonNeg(s.Border, parentSize.Width)
	sb := scrollbarGutter(s)
	pb := Edges{
		Top:    padding.Top + border.Top,
		Right:  padding.Right + border.Right,
		Bottom: padding.Bottom + border.Bottom,
		Left:   padding.Left + border.Left,
	}
	insetW := pb.Horizontal() + sb.Width
	insetH := pb.Vertical() + sb.Height

	// Merge caller known dimensions with own explicit style dimensions & aspect-ratio.
	styleKnown := resolveKnownStyleSizes(s, parentSize, pb)
	if id == ctx.ignoreStyleW {
		styleKnown.Width = None[float32]()
		ctx.ignoreStyleW = NoNode
	}
	if id == ctx.ignoreStyleH {
		styleKnown.Height = None[float32]()
		ctx.ignoreStyleH = NoNode
	}
	effKnown := Size[Option[float32]]{
		Width:  orOpt(known.Width, styleKnown.Width),
		Height: orOpt(known.Height, styleKnown.Height),
	}
	effKnown = applyAspectRatio(effKnown, s, parentSize, pb)
	if w, ok := effKnown.Width.Unwrap(); ok {
		effKnown.Width = Some(clampBorderDim(w, s, true, parentSize, pb))
	}
	if h, ok := effKnown.Height.Unwrap(); ok {
		effKnown.Height = Some(clampBorderDim(h, s, false, parentSize, pb))
	}
	// Re-transfer aspect ratio if only one axis was originally known and got clamped.
	if known.Width.IsNone() && styleKnown.Width.IsNone() && effKnown.Height.IsSome() && s.AspectRatio.IsSome() {
		effKnown.Width = None[float32]()
		effKnown = applyAspectRatio(effKnown, s, parentSize, pb)
	} else if known.Height.IsNone() && styleKnown.Height.IsNone() && effKnown.Width.IsSome() && s.AspectRatio.IsSome() {
		effKnown.Height = None[float32]()
		effKnown = applyAspectRatio(effKnown, s, parentSize, pb)
	}

	children := ctx.tree.Children(id)
	measure := ctx.tree.Measure(id)

	var out nodeOutput
	switch {
	case len(children) == 0 && measure != nil:
		out = ctx.solveLeaf(id, s, effKnown, parentSize, avail, pb, sb, measure)
	case s.Display == DisplayFlex:
		out = ctx.solveFlex(id, s, children, effKnown, parentSize, avail, padding, border, sb, mode)
	case s.Display == DisplayGrid:
		out = ctx.solveGrid(id, s, children, effKnown, parentSize, avail, padding, border, sb, mode)
	default: // DisplayBlock (and reserved DisplayVolumetric fallback)
		out = ctx.solveBlock(id, s, children, effKnown, parentSize, avail, padding, border, sb, mode, isBFC)
	}

	// Ensure border-box size is at least padding + border (CSS box model invariant).
	if out.size.Width < pb.Horizontal() {
		out.size.Width = pb.Horizontal()
	}
	if out.size.Height < pb.Vertical() {
		out.size.Height = pb.Vertical()
	}
	innerW := max32(0, out.size.Width-insetW)
	innerH := max32(0, out.size.Height-insetH)
	if out.contentSize.Width < innerW {
		out.contentSize.Width = innerW
	}
	if out.contentSize.Height < innerH {
		out.contentSize.Height = innerH
	}

	if st != nil && ctx.err == nil {
		if !isCollapsibleBlock(s, isBFC) && !ignoringOwnStyle {
			st.Cache.Empty = false
			slot := CacheSlotIndex(known, avail)
			st.Cache.Sizes[slot] = SizeCacheEntry{
				Known:     known,
				Parent:    parentSize,
				Available: avail,
				Output:    out.size,
				Baseline:  out.baseline,
				Valid:     true,
			}
		}
		if mode == runPerformLayout {
			st.Unrounded.Size = out.size
			st.Unrounded.Content = out.contentSize
			st.Unrounded.Scrollbar = sb
			st.Unrounded.Padding = padding
			st.Unrounded.Border = border
			st.Unrounded.Baseline = out.baseline
			st.Final = st.Unrounded
			st.Dirty = false
			if !isCollapsibleBlock(s, isBFC) && !ignoringOwnStyle {
				st.Cache.Final = LayoutCacheEntry{
					Known:     known,
					Parent:    parentSize,
					Available: avail,
					Valid:     true,
				}
			}
		}
	}
	return out
}

func isCollapsibleBlock(s Style, isBFC bool) bool {
	if isBFC || s.Display != DisplayBlock || s.Overflow.Width != OverflowVisible || s.Overflow.Height != OverflowVisible {
		return false
	}
	return true
}

func (ctx *solveCtx) solveLeaf(
	id NodeID,
	s Style,
	known Size[Option[float32]],
	parentSize Size[Option[float32]],
	avail Size[AvailableSpace],
	pb Edges,
	sb Size[float32],
	measure MeasureFunc,
) nodeOutput {
	insetW := pb.Horizontal() + sb.Width
	insetH := pb.Vertical() + sb.Height

	var contentKnown Size[Option[float32]]
	if w, ok := known.Width.Unwrap(); ok {
		contentKnown.Width = Some(max32(0, w-insetW))
	}
	if h, ok := known.Height.Unwrap(); ok {
		contentKnown.Height = Some(max32(0, h-insetH))
	}

	contentAvail := Size[AvailableSpace]{
		Width:  subAvail(avail.Width, insetW),
		Height: subAvail(avail.Height, insetH),
	}
	if cw, ok := contentKnown.Width.Unwrap(); ok {
		contentAvail.Width = Definite(cw)
	}
	if ch, ok := contentKnown.Height.Unwrap(); ok {
		contentAvail.Height = Definite(ch)
	}
	contentAvail.Width = SanitizeAvailableSpace(contentAvail.Width)
	contentAvail.Height = SanitizeAvailableSpace(contentAvail.Height)

	var measured Size[float32]
	if contentKnown.Width.IsSome() && contentKnown.Height.IsSome() {
		measured = Size[float32]{
			Width:  contentKnown.Width.UnwrapOr(0),
			Height: contentKnown.Height.UnwrapOr(0),
		}
	} else {
		measured = ctx.callMeasure(id, measure, contentKnown, contentAvail)
		if ctx.err != nil {
			return nodeOutput{}
		}
	}

	contentW := contentKnown.Width.UnwrapOr(max32(0, measured.Width))
	contentH := contentKnown.Height.UnwrapOr(max32(0, measured.Height))

	borderW := contentW + insetW
	borderH := contentH + insetH
	if known.Width.IsNone() && known.Height.IsNone() {
		if ar, ok := s.AspectRatio.Unwrap(); ok && ar > 0 {
			// Apply aspect-ratio if style has no explicit dimension.
			_ = ar
		}
	}
	borderW = clampBorderDim(borderW, s, true, parentSize, pb)
	borderH = clampBorderDim(borderH, s, false, parentSize, pb)

	finalContentSize := Size[float32]{
		Width:  max32(0, borderW-insetW),
		Height: max32(0, borderH-insetH),
	}

	var baseOpt Option[float32]
	if baseFn := ctx.tree.Baseline(id); baseFn != nil {
		b := ctx.callBaseline(id, baseFn, finalContentSize)
		if ctx.err != nil {
			return nodeOutput{}
		}
		baseOpt = Some(pb.Top + b)
	}

	return nodeOutput{
		size: Size[float32]{Width: borderW, Height: borderH},
		contentSize: Size[float32]{
			Width:  max32(contentW, finalContentSize.Width),
			Height: max32(contentH, finalContentSize.Height),
		},
		baseline: baseOpt,
	}
}

func (ctx *solveCtx) callMeasure(id NodeID, fn MeasureFunc, known Size[Option[float32]], avail Size[AvailableSpace]) Size[float32] {
	first := fn(known, avail)
	if !isFiniteSize(first) {
		if ctx.opts.CheckDeterminism {
			ctx.err = &DeterminismError{
				Node:   id,
				Known:  known,
				Avail:  avail,
				First:  first,
				Reason: "returned NaN or Inf",
			}
			return Size[float32]{}
		}
		return sanitizeSize(first)
	}
	if ctx.opts.CheckDeterminism {
		second := fn(known, avail)
		if !isFiniteSize(second) || !cache.FloatEqual(first.Width, second.Width) || !cache.FloatEqual(first.Height, second.Height) {
			ctx.err = &DeterminismError{
				Node:   id,
				Known:  known,
				Avail:  avail,
				First:  first,
				Second: second,
				Reason: "returned non-deterministic or non-finite output",
			}
			return Size[float32]{}
		}
	}
	return Size[float32]{Width: max32(0, first.Width), Height: max32(0, first.Height)}
}

func (ctx *solveCtx) callBaseline(id NodeID, fn BaselineFunc, contentSize Size[float32]) float32 {
	b1 := fn(contentSize)
	if math.IsNaN(float64(b1)) || math.IsInf(float64(b1), 0) {
		if ctx.opts.CheckDeterminism {
			ctx.err = &DeterminismError{
				Node:   id,
				First:  Size[float32]{Height: b1},
				Reason: "BaselineFunc returned NaN or Inf",
			}
		}
		return contentSize.Height
	}
	if ctx.opts.CheckDeterminism {
		b2 := fn(contentSize)
		if !cache.FloatEqual(b1, b2) {
			ctx.err = &DeterminismError{
				Node:   id,
				First:  Size[float32]{Height: b1},
				Second: Size[float32]{Height: b2},
				Reason: "BaselineFunc returned non-deterministic output",
			}
			return 0
		}
	}
	return b1
}

// ---------------------------------------------------------------------------
// Block Layout (CSS 2.1 §9.4.1 & §8.3.1 vertical margin collapsing)
// ---------------------------------------------------------------------------

func (ctx *solveCtx) solveBlock(
	id NodeID,
	s Style,
	children []NodeID,
	known Size[Option[float32]],
	parentSize Size[Option[float32]],
	avail Size[AvailableSpace],
	padding, border Edges,
	sb Size[float32],
	mode runMode,
	isBFC bool,
) nodeOutput {
	pb := Edges{
		Top:    padding.Top + border.Top,
		Right:  padding.Right + border.Right,
		Bottom: padding.Bottom + border.Bottom,
		Left:   padding.Left + border.Left,
	}
	insetW := pb.Horizontal() + sb.Width
	insetH := pb.Vertical() + sb.Height

	establishesBFC := isBFC || s.Overflow.Width != OverflowVisible || s.Overflow.Height != OverflowVisible
	canCollapseTop := !establishesBFC && pb.Top == 0
	canCollapseBottom := !establishesBFC && pb.Bottom == 0 && s.Size.Height.IsAuto() && s.MinSize.Height.Resolve(parentSize.Height).UnwrapOr(0) == 0

	// Determine container inner width: if known.Width is definite, use it; otherwise
	// measure in-flow children to find intrinsic width.
	var innerW float32
	hasDefiniteInnerW := false
	if bw, ok := known.Width.Unwrap(); ok {
		innerW = max32(0, bw-insetW)
		hasDefiniteInnerW = true
	} else {
		// Intrinsic width of a block container: max outer inline contribution of in-flow children.
		probeAvailW := subAvail(avail.Width, insetW)
		var maxChildW float32
		for _, ch := range children {
			cs := styleOrDefault(ctx.tree, ch)
			if cs.Display == DisplayNone || cs.Position == PositionAbsolute {
				continue
			}
			cm := resolveEdgesFixed(cs.Margin, None[float32]())
			cpb := edgesPB(cs, None[float32]())
			ck := resolveKnownStyleSizes(cs, Size[Option[float32]]{}, cpb)
			ck = applyAspectRatio(ck, cs, Size[Option[float32]]{}, cpb)
			cout := ctx.computeNode(ch, ck, Size[Option[float32]]{}, Size[AvailableSpace]{
				Width:  subAvail(probeAvailW, cm.Horizontal()),
				Height: AvailMax(),
			}, runComputeSize, true)
			if w := cout.size.Width + cm.Horizontal(); w > maxChildW {
				maxChildW = w
			}
		}
		if m := ctx.tree.Measure(id); m != nil && len(children) == 0 {
			ms := ctx.callMeasure(id, m, Size[Option[float32]]{}, Size[AvailableSpace]{Width: probeAvailW, Height: AvailMax()})
			if ms.Width > maxChildW {
				maxChildW = ms.Width
			}
		}
		borderW := clampBorderDim(maxChildW+insetW, s, true, parentSize, pb)
		innerW = max32(0, borderW-insetW)
		hasDefiniteInnerW = true
	}

	var innerHOpt Option[float32]
	if bh, ok := known.Height.Unwrap(); ok {
		innerHOpt = Some(max32(0, bh-insetH))
	}
	childParentBasis := Size[Option[float32]]{
		Width:  Some(innerW),
		Height: innerHOpt,
	}

	type blockChildRec struct {
		id     NodeID
		style  Style
		margin Edges
		size   Size[float32]
		base   Option[float32]
		x, y   float32
		order  uint32
	}

	var (
		inFlow       []blockChildRec
		absChildren  []NodeID
		cursorY      float32
		pendingMgn   block.MarginSet
		outTopMgn    block.MarginSet
		seenNonEmpty bool
		maxContentX  float32
		maxContentY  float32
		firstBase    Option[float32]
	)

	for idx, ch := range children {
		cs := styleOrDefault(ctx.tree, ch)
		if cs.Display == DisplayNone {
			if mode == runPerformLayout {
				zeroSubtree(ctx.tree, ch)
			}
			continue
		}
		if cs.Position == PositionAbsolute {
			absChildren = append(absChildren, ch)
			continue
		}

		fixedMgn := resolveEdgesFixed(cs.Margin, Some(innerW))
		cpb := edgesPB(cs, Some(innerW))
		ck := resolveKnownStyleSizes(cs, childParentBasis, cpb)

		// Block-level normal-flow box with auto width stretches to container innerW - horizontal margins.
		if ck.Width.IsNone() && cs.AspectRatio.IsNone() {
			stretched := max32(0, innerW-fixedMgn.Horizontal())
			ck.Width = Some(clampBorderDim(stretched, cs, true, childParentBasis, cpb))
		} else if ck.Width.IsNone() && cs.AspectRatio.IsSome() && ck.Height.IsNone() {
			stretched := max32(0, innerW-fixedMgn.Horizontal())
			ck.Width = Some(clampBorderDim(stretched, cs, true, childParentBasis, cpb))
		}
		ck = applyAspectRatio(ck, cs, childParentBasis, cpb)

		childAvail := Size[AvailableSpace]{
			Width:  Definite(max32(0, innerW-fixedMgn.Horizontal())),
			Height: AvailMax(),
		}
		if ih, ok := innerHOpt.Unwrap(); ok {
			childAvail.Height = Definite(max32(0, ih-fixedMgn.Vertical()))
		}

		childMode := mode
		childIsBFC := cs.Display != DisplayBlock || cs.Overflow.Width != OverflowVisible || cs.Overflow.Height != OverflowVisible
		cout := ctx.computeNode(ch, ck, childParentBasis, childAvail, childMode, childIsBFC)
		if ctx.err != nil {
			return nodeOutput{}
		}

		// Fold child's top margin (plus any collapsed top margin from inside child) into pendingMgn.
		topSet := cout.topMgn
		topSet.Include(fixedMgn.Top)
		pendingMgn.Merge(topSet)

		// Empty self-collapsing block check (CSS 2.1 §8.3.1).
		selfCollapses := cout.collapsed || (cout.size.Height == 0 && cpb.Vertical() == 0 &&
			cs.Size.Height.IsAuto() && cs.MinSize.Height.Resolve(innerHOpt).UnwrapOr(0) == 0 && !childIsBFC)

		mLeft, mRight := block.ResolveInlineMargins(
			innerW, cout.size.Width,
			cs.Margin.Left.IsAuto(), cs.Margin.Right.IsAuto(),
			fixedMgn.Left, fixedMgn.Right,
		)
		resolvedMargin := Edges{Top: fixedMgn.Top, Right: mRight, Bottom: fixedMgn.Bottom, Left: mLeft}

		var childY float32
		if selfCollapses {
			botSet := cout.botMgn
			botSet.Include(fixedMgn.Bottom)
			pendingMgn.Merge(botSet)
			if !seenNonEmpty && canCollapseTop {
				childY = 0
			} else {
				childY = cursorY + pendingMgn.Resolve()
			}
		} else {
			if !seenNonEmpty && canCollapseTop {
				outTopMgn = pendingMgn
				childY = 0
			} else {
				childY = cursorY + pendingMgn.Resolve()
			}
			seenNonEmpty = true
			cursorY = childY + cout.size.Height
			pendingMgn = cout.botMgn
			pendingMgn.Include(fixedMgn.Bottom)
		}

		childX := mLeft
		if rx := childX + cout.size.Width; rx > maxContentX {
			maxContentX = rx
		}
		if by := childY + cout.size.Height; by > maxContentY {
			maxContentY = by
		}
		if firstBase.IsNone() {
			if b, ok := cout.baseline.Unwrap(); ok {
				firstBase = Some(pb.Top + childY + b)
			}
		}

		inFlow = append(inFlow, blockChildRec{
			id:     ch,
			style:  cs,
			margin: resolvedMargin,
			size:   cout.size,
			base:   cout.baseline,
			x:      childX,
			y:      childY,
			order:  uint32(idx),
		})
	}

	var outBotMgn block.MarginSet
	allCollapsed := false
	var autoInnerH float32
	if !seenNonEmpty {
		if canCollapseTop && canCollapseBottom && known.Height.IsNone() {
			outTopMgn = pendingMgn
			outBotMgn = pendingMgn
			allCollapsed = pb.Vertical() == 0
			autoInnerH = 0
		} else if canCollapseTop {
			outTopMgn = pendingMgn
			autoInnerH = 0
		} else if canCollapseBottom {
			outBotMgn = pendingMgn
			autoInnerH = 0
		} else {
			autoInnerH = max32(0, pendingMgn.Resolve())
		}
	} else {
		if canCollapseBottom {
			outBotMgn = pendingMgn
			autoInnerH = cursorY
		} else {
			autoInnerH = cursorY + pendingMgn.Resolve()
			if autoInnerH > maxContentY {
				maxContentY = autoInnerH
			}
		}
	}

	_ = hasDefiniteInnerW
	borderW := innerW + insetW
	if bw, ok := known.Width.Unwrap(); ok {
		borderW = bw
	}
	borderW = clampBorderDim(borderW, s, true, parentSize, pb)

	var borderH float32
	if bh, ok := known.Height.Unwrap(); ok {
		borderH = bh
	} else if ar, ok := s.AspectRatio.Unwrap(); ok && ar > 0 && (s.Size.Width.Kind != DimAuto || known.Width.IsSome()) {
		borderH = heightFromAspectRatio(borderW, ar, s.BoxSizing, pb)
	} else {
		borderH = autoInnerH + insetH
	}
	borderH = clampBorderDim(borderH, s, false, parentSize, pb)

	if mode == runPerformLayout {
		originX := pb.Left
		originY := pb.Top
		for _, rec := range inFlow {
			if cst := ctx.tree.NodeState(rec.id); cst != nil {
				cst.Unrounded.Order = rec.order
				cst.Unrounded.Location = Point{X: originX + rec.x, Y: originY + rec.y}
				cst.Unrounded.Margin = rec.margin
				cst.Final = cst.Unrounded
			}
		}

		cbRect := Rect{
			Origin: Point{X: border.Left, Y: border.Top},
			Size: Size[float32]{
				Width:  max32(0, borderW-border.Horizontal()-sb.Width),
				Height: max32(0, borderH-border.Vertical()-sb.Height),
			},
		}
		for ord, ach := range absChildren {
			maxX, maxY := ctx.layoutAbsoluteChild(ach, uint32(len(inFlow)+ord), cbRect, Point{X: pb.Left, Y: pb.Top}, s.JustifyItems, s.AlignItems)
			if maxX > maxContentX {
				maxContentX = maxX
			}
			if maxY > maxContentY {
				maxContentY = maxY
			}
		}
	}

	return nodeOutput{
		size:        Size[float32]{Width: borderW, Height: borderH},
		contentSize: Size[float32]{Width: maxContentX, Height: maxContentY},
		baseline:    firstBase,
		topMgn:      outTopMgn,
		botMgn:      outBotMgn,
		collapsed:   allCollapsed,
	}
}

// ---------------------------------------------------------------------------
// Flexbox Layout (W3C CSS Flexible Box Layout Module Level 1)
// ---------------------------------------------------------------------------

func (ctx *solveCtx) solveFlex(
	id NodeID,
	s Style,
	children []NodeID,
	known Size[Option[float32]],
	parentSize Size[Option[float32]],
	avail Size[AvailableSpace],
	padding, border Edges,
	sb Size[float32],
	mode runMode,
) nodeOutput {
	pb := Edges{
		Top:    padding.Top + border.Top,
		Right:  padding.Right + border.Right,
		Bottom: padding.Bottom + border.Bottom,
		Left:   padding.Left + border.Left,
	}
	insetW := pb.Horizontal() + sb.Width
	insetH := pb.Vertical() + sb.Height

	isRow := s.FlexDirection.IsRow()
	isReverse := s.FlexDirection.IsReverse()
	isWrap := s.FlexWrap != FlexNoWrap
	isWrapReverse := s.FlexWrap == FlexWrapReverse

	var innerWOpt, innerHOpt Option[float32]
	if w, ok := known.Width.Unwrap(); ok {
		innerWOpt = Some(max32(0, w-insetW))
	}
	if h, ok := known.Height.Unwrap(); ok {
		innerHOpt = Some(max32(0, h-insetH))
	}

	innerMainOpt := innerWOpt
	innerCrossOpt := innerHOpt
	if !isRow {
		innerMainOpt = innerHOpt
		innerCrossOpt = innerWOpt
	}

	// Resolve gaps against definite axis sizes (CSS Box Alignment §8.2: % against indefinite -> 0).
	colGap := max32(0, s.Gap.Width.Resolve(innerWOpt).UnwrapOr(0))
	rowGap := max32(0, s.Gap.Height.Resolve(innerHOpt).UnwrapOr(0))
	mainGap, crossGap := colGap, rowGap
	if !isRow {
		mainGap, crossGap = rowGap, colGap
	}

	childParentBasis := Size[Option[float32]]{
		Width:  innerWOpt,
		Height: innerHOpt,
	}

	type flexChildMeta struct {
		nodeID NodeID
		style  Style
		pb     Edges
	}

	var metas []flexChildMeta
	var items []*flex.Item
	var absChildren []NodeID

	for idx, ch := range children {
		cs := styleOrDefault(ctx.tree, ch)
		if cs.Display == DisplayNone {
			if mode == runPerformLayout {
				zeroSubtree(ctx.tree, ch)
			}
			continue
		}
		if cs.Position == PositionAbsolute {
			absChildren = append(absChildren, ch)
			continue
		}
		cpb := edgesPB(cs, innerWOpt)
		fixedMgn := resolveEdgesFixed(cs.Margin, innerWOpt)

		// Compute §9.2 flex base size (border-box along main axis) & §4.5 min/max main bounds.
		flexBase, minMain, maxMain := ctx.computeFlexItemMainMetrics(ch, cs, cpb, isRow, childParentBasis, avail, insetW, insetH)

		it := &flex.Item{
			Index:        len(metas),
			Order:        cs.Order,
			FlexGrow:     max32(0, cs.FlexGrow),
			FlexShrink:   max32(0, cs.FlexShrink),
			FlexBaseSize: flexBase,
			MinMain:      minMain,
			MaxMain:      maxMain,
			HypoMainSize: clampInf(flexBase, minMain, maxMain),
		}
		if isRow {
			it.MarginMainStart = fixedMgn.Left
			it.MarginMainEnd = fixedMgn.Right
			it.AutoMarginMainStart = cs.Margin.Left.IsAuto()
			it.AutoMarginMainEnd = cs.Margin.Right.IsAuto()
			it.MarginCrossStart = fixedMgn.Top
			it.MarginCrossEnd = fixedMgn.Bottom
			it.AutoMarginCrossStart = cs.Margin.Top.IsAuto()
			it.AutoMarginCrossEnd = cs.Margin.Bottom.IsAuto()
		} else {
			it.MarginMainStart = fixedMgn.Top
			it.MarginMainEnd = fixedMgn.Bottom
			it.AutoMarginMainStart = cs.Margin.Top.IsAuto()
			it.AutoMarginMainEnd = cs.Margin.Bottom.IsAuto()
			it.MarginCrossStart = fixedMgn.Left
			it.MarginCrossEnd = fixedMgn.Right
			it.AutoMarginCrossStart = cs.Margin.Left.IsAuto()
			it.AutoMarginCrossEnd = cs.Margin.Right.IsAuto()
		}

		// Effective align-self on cross axis:
		alignSelf := cs.AlignSelf
		if alignSelf == AlignItemAuto {
			alignSelf = s.AlignItems
		}
		if alignSelf == AlignItemAuto {
			alignSelf = AlignItemStretch
		}
		it.AlignSelf = uint8(alignSelf)

		metas = append(metas, flexChildMeta{nodeID: ch, style: cs, pb: cpb})
		items = append(items, it)
		_ = idx
	}

	flex.SortByOrder(items)

	// Available main space for line breaking (§9.3):
	lineBreakMain := float32(math.Inf(1))
	if m, ok := innerMainOpt.Unwrap(); ok {
		lineBreakMain = m
	} else {
		mainAvail := avail.Width
		mainInset := insetW
		if !isRow {
			mainAvail = avail.Height
			mainInset = insetH
		}
		switch mainAvail.Kind {
		case AvailMinContent:
			lineBreakMain = 0
		case AvailDefinite:
			if isWrap {
				lineBreakMain = max32(0, mainAvail.Value-mainInset)
				if maxM, ok := resolveMaxBorderDim(s, isRow, parentSize, pb); ok {
					if maxInner := max32(0, maxM-mainInset); maxInner < lineBreakMain {
						lineBreakMain = maxInner
					}
				}
			}
		case AvailMaxContent:
			if maxM, ok := resolveMaxBorderDim(s, isRow, parentSize, pb); ok {
				lineBreakMain = max32(0, maxM-mainInset)
			}
		}
	}

	lines := flex.CollectLines(items, lineBreakMain, mainGap, isWrap)

	// Determine container main size if indefinite: max outer hypothetical line length, clamped to min/max.
	var containerMain float32
	hasDefiniteMain := innerMainOpt.IsSome()
	if m, ok := innerMainOpt.Unwrap(); ok {
		containerMain = m
	} else {
		var maxLine float32
		for i := range lines {
			var sum float32
			for k, it := range lines[i].Items {
				if k > 0 {
					sum += mainGap
				}
				sum += it.OuterHypoMain()
			}
			if sum > maxLine {
				maxLine = sum
			}
		}
		mainInset := insetW
		if !isRow {
			mainInset = insetH
		}
		clampedBorder := clampBorderDim(maxLine+mainInset, s, isRow, parentSize, pb)
		containerMain = max32(0, clampedBorder-mainInset)
		// Note: if min/max clamped an indefinite container to a smaller/larger size,
		// §9.7 runs against containerMain if style min/max forced it!
		if !cache.FloatEqual(containerMain, maxLine) {
			hasDefiniteMain = true
		}
	}

	// §9.7 Resolve Flexible Lengths on each line.
	for i := range lines {
		flex.ResolveFlexibleLengths(&lines[i], containerMain, hasDefiniteMain, mainGap)
	}

	// §9.4 Cross Size Determination: measure hypothetical cross size of each item at TargetMainSize.
	singleLineDefiniteCross := len(lines) == 1 && innerCrossOpt.IsSome()
	for i := range lines {
		var maxNonBaseCross float32
		var maxAscent, maxDescent float32
		hasBaseItem := false

		for _, it := range lines[i].Items {
			meta := metas[it.Index]
			cs := meta.style
			cpb := meta.pb

			minCross, maxCross := resolveMinMaxBorderAxis(cs, !isRow, childParentBasis, cpb)
			it.MinCross = minCross
			it.MaxCross = maxCross

			var hypoCross float32
			var baseFromBorder Option[float32]

			// Explicit cross dimension or aspect-ratio transfer from TargetMainSize:
			styleKnown := resolveKnownStyleSizes(cs, childParentBasis, cpb)
			explicitCross := styleKnown.Height
			if !isRow {
				explicitCross = styleKnown.Width
			}
			if ec, ok := explicitCross.Unwrap(); ok {
				hypoCross = clampInf(ec, minCross, maxCross)
				if isRow && ItemAlignment(it.AlignSelf) == AlignItemBaseline && !it.AutoMarginCrossStart && !it.AutoMarginCrossEnd {
					probe := ctx.computeNode(meta.nodeID, Size[Option[float32]]{
						Width:  Some(it.TargetMainSize),
						Height: Some(hypoCross),
					}, childParentBasis, Size[AvailableSpace]{
						Width:  Definite(it.TargetMainSize),
						Height: Definite(hypoCross),
					}, runComputeSize, true)
					baseFromBorder = probe.baseline
				}
			} else if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 {
				if isRow {
					hypoCross = heightFromAspectRatio(it.TargetMainSize, ar, cs.BoxSizing, cpb)
				} else {
					hypoCross = widthFromAspectRatio(it.TargetMainSize, ar, cs.BoxSizing, cpb)
				}
				hypoCross = clampInf(hypoCross, minCross, maxCross)
			} else {
				var probeKnown Size[Option[float32]]
				var probeAvail Size[AvailableSpace]
				if isRow {
					probeKnown.Width = Some(it.TargetMainSize)
					probeAvail.Width = Definite(it.TargetMainSize)
					probeAvail.Height = subAvail(avail.Height, insetH+it.MarginCrossStart+it.MarginCrossEnd)
					if ic, ok := innerCrossOpt.Unwrap(); ok {
						probeAvail.Height = Definite(max32(0, ic-it.MarginCrossStart-it.MarginCrossEnd))
					}
				} else {
					probeKnown.Height = Some(it.TargetMainSize)
					probeAvail.Height = Definite(it.TargetMainSize)
					probeAvail.Width = subAvail(avail.Width, insetW+it.MarginCrossStart+it.MarginCrossEnd)
					if ic, ok := innerCrossOpt.Unwrap(); ok {
						probeAvail.Width = Definite(max32(0, ic-it.MarginCrossStart-it.MarginCrossEnd))
					}
				}
				probe := ctx.computeNode(meta.nodeID, probeKnown, childParentBasis, probeAvail, runComputeSize, true)
				if isRow {
					hypoCross = clampInf(probe.size.Height, minCross, maxCross)
					baseFromBorder = probe.baseline
				} else {
					hypoCross = clampInf(probe.size.Width, minCross, maxCross)
				}
			}
			it.HypoCrossSize = hypoCross

			isBaseAligned := isRow && ItemAlignment(it.AlignSelf) == AlignItemBaseline &&
				!it.AutoMarginCrossStart && !it.AutoMarginCrossEnd
			if isBaseAligned {
				hasBaseItem = true
				b := baseFromBorder.UnwrapOr(hypoCross)
				ascent := it.MarginCrossStart + b
				descent := (hypoCross - b) + it.MarginCrossEnd
				it.Baseline = ascent
				it.HasBaseline = true
				if ascent > maxAscent {
					maxAscent = ascent
				}
				if descent > maxDescent {
					maxDescent = descent
				}
			} else {
				outerCross := hypoCross + it.MarginCrossStart + it.MarginCrossEnd
				if outerCross > maxNonBaseCross {
					maxNonBaseCross = outerCross
				}
			}
		}

		lineCross := maxNonBaseCross
		if hasBaseItem {
			lines[i].MaxAscent = maxAscent
			if maxAscent+maxDescent > lineCross {
				lineCross = maxAscent + maxDescent
			}
		}
		if singleLineDefiniteCross {
			lineCross = innerCrossOpt.UnwrapOr(lineCross)
		}
		lines[i].CrossSize = lineCross
	}

	// Determine container cross size and §9.4 Step 9 align-content: stretch on multi-line containers.
	var sumLineCross float32
	for i := range lines {
		if i > 0 {
			sumLineCross += crossGap
		}
		sumLineCross += lines[i].CrossSize
	}

	var containerCross float32
	if ic, ok := innerCrossOpt.Unwrap(); ok {
		containerCross = ic
	} else {
		crossInset := insetH
		if !isRow {
			crossInset = insetW
		}
		clampedBorder := clampBorderDim(sumLineCross+crossInset, s, !isRow, parentSize, pb)
		containerCross = max32(0, clampedBorder-crossInset)
	}

	alignContent := s.AlignContent
	if alignContent == AlignContentNormal {
		alignContent = AlignContentStretch
	}
	if len(lines) > 1 && alignContent == AlignContentStretch && containerCross > sumLineCross {
		extra := (containerCross - sumLineCross) / float32(len(lines))
		for i := range lines {
			lines[i].CrossSize += extra
		}
		sumLineCross = containerCross
	}

	// Compute final UsedCrossSize of each item (§9.4 Step 11: stretch vs hypothetical).
	for i := range lines {
		lineCross := lines[i].CrossSize
		for _, it := range lines[i].Items {
			cs := metas[it.Index].style
			crossStyleDim := cs.Size.Height
			if !isRow {
				crossStyleDim = cs.Size.Width
			}
			canStretch := ItemAlignment(it.AlignSelf) == AlignItemStretch &&
				crossStyleDim.IsAuto() &&
				!it.AutoMarginCrossStart && !it.AutoMarginCrossEnd &&
				!(cs.AspectRatio.IsSome() && crossStyleDim.IsAuto())
			if canStretch {
				target := max32(0, lineCross-it.MarginCrossStart-it.MarginCrossEnd)
				it.UsedCrossSize = clampInf(target, it.MinCross, it.MaxCross)
			} else {
				it.UsedCrossSize = it.HypoCrossSize
			}
		}
	}

	// If indefinite main size had not yet grown to fit wrapped lines' actual post-flex sizes:
	if !innerMainOpt.IsSome() {
		var maxSolvedMain float32
		for i := range lines {
			var sMain float32
			for k, it := range lines[i].Items {
				if k > 0 {
					sMain += mainGap
				}
				sMain += it.OuterTargetMain()
			}
			if sMain > maxSolvedMain {
				maxSolvedMain = sMain
			}
		}
		if maxSolvedMain > containerMain && !hasDefiniteMain {
			containerMain = maxSolvedMain
		}
	}

	borderW, borderH := containerMain+insetW, containerCross+insetH
	if !isRow {
		borderW, borderH = containerCross+insetW, containerMain+insetH
	}
	if kw, ok := known.Width.Unwrap(); ok {
		borderW = kw
	}
	if kh, ok := known.Height.Unwrap(); ok {
		borderH = kh
	}
	borderW = clampBorderDim(borderW, s, true, parentSize, pb)
	borderH = clampBorderDim(borderH, s, false, parentSize, pb)

	finalInnerW := max32(0, borderW-insetW)
	finalInnerH := max32(0, borderH-insetH)
	if isRow {
		containerMain = finalInnerW
		containerCross = finalInnerH
	} else {
		containerMain = finalInnerH
		containerCross = finalInnerW
	}
	if len(lines) == 1 && innerCrossOpt.IsNone() {
		lines[0].CrossSize = containerCross
	}
	if innerCrossOpt.IsNone() && !isRow {
		// Now that inline cross width of an inline-flex column container is resolved,
		// re-resolve percentage inline cross widths on items (CSS Sizing §5.2).
		for i := range lines {
			for _, it := range lines[i].Items {
				meta := metas[it.Index]
				cs := meta.style
				if cs.Size.Width.Kind == DimPercent {
					if v, ok := cs.Size.Width.Resolve(Some(containerCross)).Unwrap(); ok {
						minC, maxC := resolveMinMaxBorderAxis(cs, true, Size[Option[float32]]{Width: Some(containerCross), Height: Some(containerMain)}, meta.pb)
						it.UsedCrossSize = clampInf(toBorderBox(v, cs.BoxSizing, true, meta.pb), minC, maxC)
					}
				}
			}
		}
	}

	// Position lines along cross axis (§9.6) and items along main & cross axes (§9.5–9.6).
	crossDistCode := contentAlignCode(alignContent, isWrapReverse, true)
	leadCross, betweenCross := flex.DistributeSpace(crossDistCode, len(lines), containerCross-sumLineCross, isWrapReverse)
	curCross := leadCross
	for i := range lines {
		idx := i
		if isWrapReverse {
			idx = len(lines) - 1 - i
		}
		lines[idx].CrossPos = curCross
		curCross += lines[idx].CrossSize + crossGap + betweenCross
	}

	var maxContentX, maxContentY float32
	var firstBaseline Option[float32]

	justCode := contentAlignCode(s.JustifyContent, isReverse, false)

	for lIdx := range lines {
		line := &lines[lIdx]
		var usedMain float32
		autoMainCount := 0
		for k, it := range line.Items {
			if k > 0 {
				usedMain += mainGap
			}
			usedMain += it.TargetMainSize
			if !it.AutoMarginMainStart {
				usedMain += it.MarginMainStart
			} else {
				autoMainCount++
			}
			if !it.AutoMarginMainEnd {
				usedMain += it.MarginMainEnd
			} else {
				autoMainCount++
			}
		}
		freeMain := containerMain - usedMain
		var leadMain, betweenMain float32
		if freeMain > 0 && autoMainCount > 0 {
			perAuto := freeMain / float32(autoMainCount)
			for _, it := range line.Items {
				if it.AutoMarginMainStart {
					it.MarginMainStart = perAuto
				}
				if it.AutoMarginMainEnd {
					it.MarginMainEnd = perAuto
				}
			}
		} else {
			for _, it := range line.Items {
				if it.AutoMarginMainStart {
					it.MarginMainStart = 0
				}
				if it.AutoMarginMainEnd {
					it.MarginMainEnd = 0
				}
			}
			leadMain, betweenMain = flex.DistributeSpace(justCode, len(line.Items), freeMain, isReverse)
		}

		posMain := leadMain
		for k := range line.Items {
			itemIdx := k
			if isReverse {
				itemIdx = len(line.Items) - 1 - k
			}
			it := line.Items[itemIdx]
			posMain += it.MarginMainStart
			it.OffsetMain = posMain
			posMain += it.TargetMainSize + it.MarginMainEnd
			if k+1 < len(line.Items) {
				posMain += mainGap + betweenMain
			}
		}

		// Cross-axis alignment within line:
		for _, it := range line.Items {
			freeCross := line.CrossSize - it.UsedCrossSize
			switch {
			case it.AutoMarginCrossStart && it.AutoMarginCrossEnd:
				if freeCross > 0 {
					it.MarginCrossStart = freeCross * 0.5
					it.MarginCrossEnd = freeCross - it.MarginCrossStart
				} else {
					it.MarginCrossStart = 0
					it.MarginCrossEnd = 0
				}
				it.OffsetCross = line.CrossPos + it.MarginCrossStart
			case it.AutoMarginCrossStart:
				m := max32(0, freeCross-it.MarginCrossEnd)
				it.MarginCrossStart = m
				it.OffsetCross = line.CrossPos + m
			case it.AutoMarginCrossEnd:
				it.MarginCrossEnd = max32(0, freeCross-it.MarginCrossStart)
				it.OffsetCross = line.CrossPos + it.MarginCrossStart
			case it.HasBaseline:
				it.OffsetCross = line.CrossPos + (line.MaxAscent - (it.Baseline - it.MarginCrossStart))
			default:
				rem := freeCross - it.MarginCrossStart - it.MarginCrossEnd
				align := ItemAlignment(it.AlignSelf)
				switch align {
				case AlignItemCenter:
					it.OffsetCross = line.CrossPos + it.MarginCrossStart + rem*0.5
				case AlignItemEnd:
					it.OffsetCross = line.CrossPos + it.MarginCrossStart + rem
				case AlignItemFlexEnd:
					if isWrapReverse {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart
					} else {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart + rem
					}
				case AlignItemFlexStart:
					if isWrapReverse {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart + rem
					} else {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart
					}
				default: // Start, Stretch
					if isWrapReverse && align == AlignItemStretch {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart + rem
					} else {
						it.OffsetCross = line.CrossPos + it.MarginCrossStart
					}
				}
			}

			// Perform final layout on child at solved (w, h):
			meta := metas[it.Index]
			var cw, ch float32
			var cx, cy float32
			var resolvedMgn Edges
			if isRow {
				cw, ch = it.TargetMainSize, it.UsedCrossSize
				cx, cy = it.OffsetMain, it.OffsetCross
				resolvedMgn = Edges{
					Top:    it.MarginCrossStart,
					Right:  it.MarginMainEnd,
					Bottom: it.MarginCrossEnd,
					Left:   it.MarginMainStart,
				}
			} else {
				cw, ch = it.UsedCrossSize, it.TargetMainSize
				cx, cy = it.OffsetCross, it.OffsetMain
				resolvedMgn = Edges{
					Top:    it.MarginMainStart,
					Right:  it.MarginCrossEnd,
					Bottom: it.MarginMainEnd,
					Left:   it.MarginCrossStart,
				}
			}

			if rx := cx + cw; rx > maxContentX {
				maxContentX = rx
			}
			if by := cy + ch; by > maxContentY {
				maxContentY = by
			}

			if mode == runPerformLayout || firstBaseline.IsNone() {
				childMode := mode
				cout := ctx.computeNode(
					meta.nodeID,
					Size[Option[float32]]{Width: Some(cw), Height: Some(ch)},
					Size[Option[float32]]{Width: Some(finalInnerW), Height: Some(finalInnerH)},
					Size[AvailableSpace]{Width: Definite(cw), Height: Definite(ch)},
					childMode,
					true,
				)
				if firstBaseline.IsNone() {
					b := cout.baseline.UnwrapOr(ch)
					firstBaseline = Some(pb.Top + cy + b)
				}
				if mode == runPerformLayout {
					if cst := ctx.tree.NodeState(meta.nodeID); cst != nil {
						cst.Unrounded.Order = uint32(it.Index)
						cst.Unrounded.Location = Point{X: pb.Left + cx, Y: pb.Top + cy}
						cst.Unrounded.Margin = resolvedMgn
						cst.Final = cst.Unrounded
					}
				}
			}
		}
	}

	if mode == runPerformLayout && len(absChildren) > 0 {
		cbRect := Rect{
			Origin: Point{X: border.Left, Y: border.Top},
			Size: Size[float32]{
				Width:  max32(0, borderW-border.Horizontal()-sb.Width),
				Height: max32(0, borderH-border.Vertical()-sb.Height),
			},
		}
		for ord, ach := range absChildren {
			maxX, maxY := ctx.layoutAbsoluteChild(ach, uint32(len(items)+ord), cbRect, Point{X: pb.Left, Y: pb.Top}, s.JustifyItems, s.AlignItems)
			if maxX > maxContentX {
				maxContentX = maxX
			}
			if maxY > maxContentY {
				maxContentY = maxY
			}
		}
	}

	return nodeOutput{
		size:        Size[float32]{Width: borderW, Height: borderH},
		contentSize: Size[float32]{Width: maxContentX, Height: maxContentY},
		baseline:    firstBaseline,
	}
}

func (ctx *solveCtx) computeFlexItemMainMetrics(
	ch NodeID,
	cs Style,
	cpb Edges,
	isRow bool,
	parentBasis Size[Option[float32]],
	containerAvail Size[AvailableSpace],
	containerInsetW, containerInsetH float32,
) (flexBase, minMain, maxMain float32) {
	minStyle, maxStyle := resolveMinMaxBorderAxis(cs, isRow, parentBasis, cpb)
	maxMain = maxStyle

	mainStyleDim := cs.Size.Width
	crossStyleDim := cs.Size.Height
	mainParentBasis := parentBasis.Width
	crossParentBasis := parentBasis.Height
	if !isRow {
		mainStyleDim = cs.Size.Height
		crossStyleDim = cs.Size.Width
		mainParentBasis = parentBasis.Height
		crossParentBasis = parentBasis.Width
	}

	// Cross size if definite on item:
	var definiteCross Option[float32]
	if cv, ok := crossStyleDim.Resolve(crossParentBasis).Unwrap(); ok {
		cb := toBorderBox(cv, cs.BoxSizing, !isRow, cpb)
		minC, maxC := resolveMinMaxBorderAxis(cs, !isRow, parentBasis, cpb)
		definiteCross = Some(clampInf(cb, minC, maxC))
	}

	// §9.2 Step 3: Determine flex base size (in border-box units).
	basisDim := cs.FlexBasis
	hasDefiniteBasis := false
	var resolvedBasis float32

	switch basisDim.Kind {
	case DimContent:
		hasDefiniteBasis = false
	case DimAuto:
		if mv, ok := mainStyleDim.Resolve(mainParentBasis).Unwrap(); ok {
			resolvedBasis = toBorderBox(mv, cs.BoxSizing, isRow, cpb)
			hasDefiniteBasis = true
		}
	default:
		if bv, ok := basisDim.Resolve(mainParentBasis).Unwrap(); ok {
			resolvedBasis = toBorderBox(bv, cs.BoxSizing, isRow, cpb)
			hasDefiniteBasis = true
		}
	}

	if hasDefiniteBasis {
		flexBase = max32(cpbAxis(cpb, isRow), resolvedBasis)
	} else if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 && definiteCross.IsSome() && basisDim.Kind != DimContent {
		dc := definiteCross.UnwrapOr(0)
		if isRow {
			flexBase = widthFromAspectRatio(dc, ar, cs.BoxSizing, cpb)
		} else {
			flexBase = heightFromAspectRatio(dc, ar, cs.BoxSizing, cpb)
		}
	} else {
		// Measure max-content along main axis (§9.2 Step E).
		var pk Size[Option[float32]]
		var pa Size[AvailableSpace]
		if isRow {
			pk.Height = definiteCross
			pa.Width = AvailMax()
			if dc, ok := definiteCross.Unwrap(); ok {
				pa.Height = Definite(dc)
			} else {
				pa.Height = subAvail(containerAvail.Height, containerInsetH)
			}
		} else {
			pk.Width = definiteCross
			pa.Height = AvailMax()
			if dc, ok := definiteCross.Unwrap(); ok {
				pa.Width = Definite(dc)
			} else {
				pa.Width = subAvail(containerAvail.Width, containerInsetW)
			}
		}
		if isRow {
			ctx.ignoreStyleW = ch
		} else {
			ctx.ignoreStyleH = ch
		}
		probe := ctx.computeNode(ch, pk, parentBasis, pa, runComputeSize, true)
		ctx.ignoreStyleW = NoNode
		ctx.ignoreStyleH = NoNode
		if isRow {
			flexBase = probe.size.Width
		} else {
			flexBase = probe.size.Height
		}
	}

	// §4.5 Automatic Minimum Size of Flex Items:
	minDim := cs.MinSize.Width
	mainOverflow := cs.Overflow.Width
	if !isRow {
		minDim = cs.MinSize.Height
		mainOverflow = cs.Overflow.Height
	}
	if !minDim.IsAuto() {
		minMain = minStyle
	} else if !mainOverflow.AllowsAutoMin() {
		minMain = cpbAxis(cpb, isRow)
	} else {
		// Content size suggestion = min-content size along main axis.
		var pk Size[Option[float32]]
		var pa Size[AvailableSpace]
		if isRow {
			pk.Height = definiteCross
			pa.Width = AvailMin()
			if dc, ok := definiteCross.Unwrap(); ok {
				pa.Height = Definite(dc)
			} else {
				pa.Height = AvailMax()
			}
		} else {
			pk.Width = definiteCross
			pa.Height = AvailMin()
			if dc, ok := definiteCross.Unwrap(); ok {
				pa.Width = Definite(dc)
			} else {
				pa.Width = AvailMax()
			}
		}
		if isRow {
			ctx.ignoreStyleW = ch
		} else {
			ctx.ignoreStyleH = ch
		}
		minProbe := ctx.computeNode(ch, pk, parentBasis, pa, runComputeSize, true)
		ctx.ignoreStyleW = NoNode
		ctx.ignoreStyleH = NoNode
		contentMin := minProbe.size.Width
		if !isRow {
			contentMin = minProbe.size.Height
		}
		capLimit := maxMain
		if mv, ok := mainStyleDim.Resolve(mainParentBasis).Unwrap(); ok {
			specSize := toBorderBox(mv, cs.BoxSizing, isRow, cpb)
			if specSize < capLimit {
				capLimit = specSize
			}
		} else if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 && definiteCross.IsSome() {
			var transferred float32
			if isRow {
				transferred = widthFromAspectRatio(definiteCross.UnwrapOr(0), ar, cs.BoxSizing, cpb)
			} else {
				transferred = heightFromAspectRatio(definiteCross.UnwrapOr(0), ar, cs.BoxSizing, cpb)
			}
			if transferred < capLimit {
				capLimit = transferred
			}
		}
		if contentMin > capLimit {
			contentMin = capLimit
		}
		minMain = max32(cpbAxis(cpb, isRow), contentMin)
	}
	return flexBase, minMain, maxMain
}

// ---------------------------------------------------------------------------
// CSS Grid Layout (W3C CSS Grid Layout Module Level 1)
// ---------------------------------------------------------------------------

func (ctx *solveCtx) solveGrid(
	id NodeID,
	s Style,
	children []NodeID,
	known Size[Option[float32]],
	parentSize Size[Option[float32]],
	avail Size[AvailableSpace],
	padding, border Edges,
	sb Size[float32],
	mode runMode,
) nodeOutput {
	pb := Edges{
		Top:    padding.Top + border.Top,
		Right:  padding.Right + border.Right,
		Bottom: padding.Bottom + border.Bottom,
		Left:   padding.Left + border.Left,
	}
	insetW := pb.Horizontal() + sb.Width
	insetH := pb.Vertical() + sb.Height

	var innerWOpt, innerHOpt Option[float32]
	if w, ok := known.Width.Unwrap(); ok {
		innerWOpt = Some(max32(0, w-insetW))
	}
	if h, ok := known.Height.Unwrap(); ok {
		innerHOpt = Some(max32(0, h-insetH))
	}

	colGap := max32(0, s.Gap.Width.Resolve(innerWOpt).UnwrapOr(0))
	rowGap := max32(0, s.Gap.Height.Resolve(innerHOpt).UnwrapOr(0))

	// 1. Parse template areas (§7.3).
	areas, areaRows, areaCols, _ := grid.ParseAreas(s.GridTemplateAreas)
	rowAreaLines := make(map[int][]string)
	colAreaLines := make(map[int][]string)
	for name, a := range areas {
		rowAreaLines[a.RowStart] = append(rowAreaLines[a.RowStart], name+"-start")
		rowAreaLines[a.RowEnd] = append(rowAreaLines[a.RowEnd], name+"-end")
		colAreaLines[a.ColStart] = append(colAreaLines[a.ColStart], name+"-start")
		colAreaLines[a.ColEnd] = append(colAreaLines[a.ColEnd], name+"-end")
	}

	// Limit for repeat(auto-fill / auto-fit) expansion (§7.2.3.2):
	colRepeatLim, hasColLim := autoRepeatAxisLimit(innerWOpt, avail.Width, s, true, parentSize, pb, insetW)
	rowRepeatLim, hasRowLim := autoRepeatAxisLimit(innerHOpt, avail.Height, s, false, parentSize, pb, insetH)

	autoCols := convertAutoTrackList(s.GridAutoColumns)
	autoRows := convertAutoTrackList(s.GridAutoRows)

	explicitCols, colLineNames := grid.ExpandAxis(
		convertTemplateSegments(s.GridTemplateColumns),
		s.GridTemplateColumns.LineNames,
		autoCols,
		areaCols,
		colAreaLines,
		colRepeatLim,
		hasColLim,
		colGap,
	)
	explicitRows, rowLineNames := grid.ExpandAxis(
		convertTemplateSegments(s.GridTemplateRows),
		s.GridTemplateRows.LineNames,
		autoRows,
		areaRows,
		rowAreaLines,
		rowRepeatLim,
		hasRowLim,
		rowGap,
	)

	type gridChildMeta struct {
		nodeID NodeID
		style  Style
		pb     Edges
	}
	var (
		metas       []gridChildMeta
		placeInputs []grid.PlacementItem
		absChildren []NodeID
	)

	for _, ch := range children {
		cs := styleOrDefault(ctx.tree, ch)
		if cs.Display == DisplayNone {
			if mode == runPerformLayout {
				zeroSubtree(ctx.tree, ch)
			}
			continue
		}
		if cs.Position == PositionAbsolute {
			absChildren = append(absChildren, ch)
			continue
		}
		rPlacement, cPlacement := resolveItemPlacementSpec(cs, areas)
		rSpan := grid.ResolveAxisLineRange(rPlacement, len(explicitRows), rowLineNames)
		cSpan := grid.ResolveAxisLineRange(cPlacement, len(explicitCols), colLineNames)

		idx := len(metas)
		metas = append(metas, gridChildMeta{
			nodeID: ch,
			style:  cs,
			pb:     edgesPB(cs, innerWOpt),
		})
		placeInputs = append(placeInputs, grid.PlacementItem{
			OriginalIndex: idx,
			Order:         cs.Order,
			Row:           rSpan,
			Col:           cSpan,
		})
	}

	// 2. Execute §8.5 Grid Item Placement.
	placed, rowDefs, colDefs, rowOrigin, colOrigin := grid.PlaceItems(
		placeInputs,
		explicitRows,
		explicitCols,
		autoRows,
		autoCols,
		s.GridAutoFlow.IsColumn(),
		s.GridAutoFlow.IsDense(),
	)

	// 3. Measure item inline contributions & size columns (§11).
	colSizingMode := availSizingMode(innerWOpt, avail.Width)
	colSizingItems := make([]grid.SizingItem, len(placed))
	colParentBasis := Size[Option[float32]]{Width: innerWOpt, Height: innerHOpt}
	for i, pl := range placed {
		meta := metas[pl.OriginalIndex]
		autoMin, minC, maxC := ctx.measureGridItemAxisContributions(
			meta.nodeID, meta.style, meta.pb,
			true, None[float32](), colParentBasis,
			colDefs, pl.Col.Start, pl.Col.End, innerWOpt.IsSome(),
		)
		colSizingItems[i] = grid.SizingItem{
			Start:                  pl.Col.Start,
			End:                    pl.Col.End,
			AutoMinContribution:    autoMin,
			MinContentContribution: minC,
			MaxContentContribution: maxC,
		}
	}

	justAlignCode := gridContentAlignCode(s.JustifyContent)
	stretchCols := s.JustifyContent == AlignContentNormal || s.JustifyContent == AlignContentStretch
	colTracks, usedColsW := grid.SizeTracks(
		colDefs,
		colSizingItems,
		innerWOpt.UnwrapOr(0),
		innerWOpt.IsSome(),
		colSizingMode,
		colGap,
		justAlignCode,
		stretchCols,
	)

	// Resolve container final inner width (re-running column track alignment/fr if indefinite container got clamped by min-width/max-width).
	var finalInnerW float32
	if iw, ok := innerWOpt.Unwrap(); ok {
		finalInnerW = iw
	} else {
		borderW := clampBorderDim(usedColsW+insetW, s, true, parentSize, pb)
		finalInnerW = max32(0, borderW-insetW)
		if !cache.FloatEqual(finalInnerW, usedColsW) || defsHavePercent(colDefs) || s.Gap.Width.Kind == DimPercent {
			colGap = max32(0, s.Gap.Width.Resolve(Some(finalInnerW)).UnwrapOr(0))
			colTracks, usedColsW = grid.SizeTracks(
				colDefs, colSizingItems, finalInnerW, true, 0, colGap, justAlignCode, stretchCols,
			)
		}
	}

	// 4. Measure item block contributions at their spanned column widths & size rows (§11),
	//    including CSS Grid §10.5 row baseline shims when align-self/align-items is baseline!
	type rowItemPre struct {
		autoMin   float32
		minC      float32
		maxC      float32
		usedColW  float32
		colOff    float32
		colAreaW  float32
		mgnFixed  Edges
		baseAlign bool
		ascent    float32 // from outer top margin edge
		descent   float32 // to outer bottom margin edge
	}
	preItems := make([]rowItemPre, len(placed))
	rowMaxAscent := make([]float32, len(rowDefs))
	rowMaxDescent := make([]float32, len(rowDefs))
	rowHasBaseline := make([]bool, len(rowDefs))

	rowParentBasis := Size[Option[float32]]{Width: Some(finalInnerW), Height: innerHOpt}

	for i, pl := range placed {
		meta := metas[pl.OriginalIndex]
		cs := meta.style
		cpb := edgesPB(cs, Some(finalInnerW))
		metas[pl.OriginalIndex].pb = cpb
		mgn := resolveEdgesFixed(cs.Margin, Some(finalInnerW))

		colOff, colAreaW := grid.SpanBounds(colTracks, pl.Col.Start, pl.Col.End)
		usedItemW := ctx.resolveGridItemAxisUsedSize(cs, cpb, mgn, true, colAreaW, s.JustifyItems)

		rowBasis := Size[Option[float32]]{Width: Some(colAreaW), Height: innerHOpt}
		autoMin, minC, maxC := ctx.measureGridItemAxisContributions(
			meta.nodeID, cs, cpb,
			false, Some(usedItemW), rowBasis,
			rowDefs, pl.Row.Start, pl.Row.End, innerHOpt.IsSome(),
		)

		effAlignY := cs.AlignSelf
		if effAlignY == AlignItemAuto {
			effAlignY = s.AlignItems
		}
		isBase := effAlignY == AlignItemBaseline && pl.Row.End-pl.Row.Start == 1 &&
			!cs.Margin.Top.IsAuto() && !cs.Margin.Bottom.IsAuto()

		var ascent, descent float32
		if isBase && pl.Row.Start >= 0 && pl.Row.Start < len(rowDefs) {
			// Measure item at usedItemW and natural height to extract baseline.
			ck := resolveKnownStyleSizes(cs, rowBasis, cpb)
			ck.Width = Some(usedItemW)
			ck = applyAspectRatio(ck, cs, rowBasis, cpb)
			probe := ctx.computeNode(
				meta.nodeID, ck, rowBasis,
				Size[AvailableSpace]{Width: Definite(usedItemW), Height: AvailMax()},
				runComputeSize, true,
			)
			h := probe.size.Height
			b := probe.baseline.UnwrapOr(h)
			ascent = mgn.Top + b
			descent = (h - b) + mgn.Bottom
			r := pl.Row.Start
			rowHasBaseline[r] = true
			if ascent > rowMaxAscent[r] {
				rowMaxAscent[r] = ascent
			}
			if descent > rowMaxDescent[r] {
				rowMaxDescent[r] = descent
			}
		}

		preItems[i] = rowItemPre{
			autoMin:   autoMin,
			minC:      minC,
			maxC:      maxC,
			usedColW:  usedItemW,
			colOff:    colOff,
			colAreaW:  colAreaW,
			mgnFixed:  mgn,
			baseAlign: isBase,
			ascent:    ascent,
			descent:   descent,
		}
		_ = rowParentBasis
	}

	rowSizingItems := make([]grid.SizingItem, len(placed))
	for i, pl := range placed {
		pre := preItems[i]
		aMin, minC, maxC := pre.autoMin, pre.minC, pre.maxC
		if pre.baseAlign && pl.Row.Start >= 0 && pl.Row.Start < len(rowDefs) && rowHasBaseline[pl.Row.Start] {
			baseTotal := rowMaxAscent[pl.Row.Start] + rowMaxDescent[pl.Row.Start]
			if baseTotal > aMin {
				aMin = baseTotal
			}
			if baseTotal > minC {
				minC = baseTotal
			}
			if baseTotal > maxC {
				maxC = baseTotal
			}
		}
		rowSizingItems[i] = grid.SizingItem{
			Start:                  pl.Row.Start,
			End:                    pl.Row.End,
			AutoMinContribution:    aMin,
			MinContentContribution: minC,
			MaxContentContribution: maxC,
		}
	}

	rowSizingMode := availSizingMode(innerHOpt, avail.Height)
	alignContentCode := gridContentAlignCode(s.AlignContent)
	stretchRows := s.AlignContent == AlignContentNormal || s.AlignContent == AlignContentStretch
	rowTracks, usedRowsH := grid.SizeTracks(
		rowDefs,
		rowSizingItems,
		innerHOpt.UnwrapOr(0),
		innerHOpt.IsSome(),
		rowSizingMode,
		rowGap,
		alignContentCode,
		stretchRows,
	)

	var finalInnerH float32
	if ih, ok := innerHOpt.Unwrap(); ok {
		finalInnerH = ih
	} else {
		borderH := clampBorderDim(usedRowsH+insetH, s, false, parentSize, pb)
		finalInnerH = max32(0, borderH-insetH)
		if !cache.FloatEqual(finalInnerH, usedRowsH) || defsHavePercent(rowDefs) || s.Gap.Height.Kind == DimPercent {
			rowGap = max32(0, s.Gap.Height.Resolve(Some(finalInnerH)).UnwrapOr(0))
			rowTracks, usedRowsH = grid.SizeTracks(
				rowDefs, rowSizingItems, finalInnerH, true, 0, rowGap, alignContentCode, stretchRows,
			)
		}
	}

	borderW := clampBorderDim(finalInnerW+insetW, s, true, parentSize, pb)
	borderH := clampBorderDim(finalInnerH+insetH, s, false, parentSize, pb)

	maxContentX := usedColsW
	maxContentY := usedRowsH
	var firstBaseline Option[float32]

	// 5. Align and lay out each grid item inside its resolved grid area (§10).
	for i, pl := range placed {
		meta := metas[pl.OriginalIndex]
		cs := meta.style
		cpb := meta.pb
		pre := preItems[i]

		rowOff, rowAreaH := grid.SpanBounds(rowTracks, pl.Row.Start, pl.Row.End)
		areaBasis := Size[Option[float32]]{Width: Some(pre.colAreaW), Height: Some(rowAreaH)}

		// Final width & height inside grid area:
		itemW, mLeft, mRight, dx := ctx.alignGridItemAxis(
			meta.nodeID, cs, cpb, true, pre.colAreaW, None[float32](), areaBasis, s.JustifyItems,
			false, 0, 0,
		)
		isBaseY := pre.baseAlign && pl.Row.Start >= 0 && pl.Row.Start < len(rowDefs) && rowHasBaseline[pl.Row.Start]
		var rowAscent float32
		if isBaseY {
			rowAscent = rowMaxAscent[pl.Row.Start]
		}
		itemH, mTop, mBot, dy := ctx.alignGridItemAxis(
			meta.nodeID, cs, cpb, false, rowAreaH, Some(itemW), areaBasis, s.AlignItems,
			isBaseY, rowAscent, pre.ascent,
		)

		cx := pre.colOff + dx
		cy := rowOff + dy
		if rx := cx + itemW; rx > maxContentX {
			maxContentX = rx
		}
		if by := cy + itemH; by > maxContentY {
			maxContentY = by
		}

		if mode == runPerformLayout || firstBaseline.IsNone() {
			cout := ctx.computeNode(
				meta.nodeID,
				Size[Option[float32]]{Width: Some(itemW), Height: Some(itemH)},
				areaBasis,
				Size[AvailableSpace]{Width: Definite(itemW), Height: Definite(itemH)},
				mode,
				true,
			)
			if firstBaseline.IsNone() && pl.Row.Start == 0 {
				b := cout.baseline.UnwrapOr(itemH)
				firstBaseline = Some(pb.Top + cy + b)
			}
			if mode == runPerformLayout {
				if cst := ctx.tree.NodeState(meta.nodeID); cst != nil {
					cst.Unrounded.Order = uint32(pl.OriginalIndex)
					cst.Unrounded.Location = Point{X: pb.Left + cx, Y: pb.Top + cy}
					cst.Unrounded.Margin = Edges{Top: mTop, Right: mRight, Bottom: mBot, Left: mLeft}
					cst.Final = cst.Unrounded
				}
			}
		}
	}

	// 6. Position absolute children (CSS Grid §9: grid-area containing block when lines are non-auto!).
	if mode == runPerformLayout && len(absChildren) > 0 {
		padRect := Rect{
			Origin: Point{X: border.Left, Y: border.Top},
			Size: Size[float32]{
				Width:  max32(0, borderW-border.Horizontal()-sb.Width),
				Height: max32(0, borderH-border.Vertical()-sb.Height),
			},
		}
		for ord, ach := range absChildren {
			acs := styleOrDefault(ctx.tree, ach)
			cb := padRect
			rSpec, cSpec := resolveItemPlacementSpec(acs, areas)
			if cSpec.Start.Kind != 0 || cSpec.End.Kind != 0 {
				x0, x1 := resolveAbsGridSpanBounds(cSpec, len(explicitCols), colLineNames, colTracks, colOrigin, pb.Left, padRect.Origin.X, padRect.Right())
				cb.Origin.X = x0
				cb.Size.Width = max32(0, x1-x0)
			}
			if rSpec.Start.Kind != 0 || rSpec.End.Kind != 0 {
				y0, y1 := resolveAbsGridSpanBounds(rSpec, len(explicitRows), rowLineNames, rowTracks, rowOrigin, pb.Top, padRect.Origin.Y, padRect.Bottom())
				cb.Origin.Y = y0
				cb.Size.Height = max32(0, y1-y0)
			}
			maxX, maxY := ctx.layoutAbsoluteChild(ach, uint32(len(placed)+ord), cb, Point{X: pb.Left, Y: pb.Top}, s.JustifyItems, s.AlignItems)
			if maxX > maxContentX {
				maxContentX = maxX
			}
			if maxY > maxContentY {
				maxContentY = maxY
			}
		}
	}

	return nodeOutput{
		size:        Size[float32]{Width: borderW, Height: borderH},
		contentSize: Size[float32]{Width: maxContentX, Height: maxContentY},
		baseline:    firstBaseline,
	}
}

func resolveAbsGridSpanBounds(
	spec grid.AxisPlacement,
	explicitCount int,
	lineNames [][]string,
	tracks []grid.Track,
	origin int,
	contentStart, padStart, padEnd float32,
) (startCoord, endCoord float32) {
	lineCoord := func(lineIdx int) float32 {
		tIdx := origin + lineIdx
		if len(tracks) == 0 {
			return contentStart
		}
		if tIdx <= 0 {
			return contentStart + tracks[0].Offset
		}
		if tIdx >= len(tracks) {
			last := tracks[len(tracks)-1]
			return contentStart + last.Offset + last.FinalSize
		}
		return contentStart + tracks[tIdx].Offset
	}
	// Notice: between track k-1 and track k, there is a gap!
	// Start of track k is tracks[k].Offset; end of track k-1 is tracks[k-1].Offset + tracks[k-1].FinalSize!
	startLineCoord := func(lineIdx int) float32 {
		tIdx := origin + lineIdx
		if tIdx < 0 {
			return padStart
		}
		if tIdx >= len(tracks) {
			return padEnd
		}
		return contentStart + tracks[tIdx].Offset
	}
	endLineCoord := func(lineIdx int) float32 {
		tIdx := origin + lineIdx
		if tIdx <= 0 {
			return padStart
		}
		if tIdx > len(tracks) {
			return padEnd
		}
		prev := tracks[tIdx-1]
		return contentStart + prev.Offset + prev.FinalSize
	}
	_ = lineCoord

	hasStart := spec.Start.Kind != 0
	hasEnd := spec.End.Kind != 0
	if hasStart && hasEnd {
		sp := grid.ResolveAxisLineRange(spec, explicitCount, lineNames)
		return startLineCoord(sp.Start), endLineCoord(sp.End)
	}
	if hasStart {
		if spec.Start.Kind == 3 { // span without definite end -> padding start..end
			return padStart, padEnd
		}
		sp := grid.ResolveAxisLineRange(grid.AxisPlacement{Start: spec.Start}, explicitCount, lineNames)
		return startLineCoord(sp.Start), padEnd
	}
	if spec.End.Kind == 3 {
		return padStart, padEnd
	}
	sp := grid.ResolveAxisLineRange(grid.AxisPlacement{End: spec.End}, explicitCount, lineNames)
	return padStart, endLineCoord(sp.End)
}

func (ctx *solveCtx) measureGridItemAxisContributions(
	ch NodeID,
	cs Style,
	cpb Edges,
	isInline bool,
	orthKnown Option[float32],
	parentBasis Size[Option[float32]],
	axisDefs []grid.TrackFunc,
	start, end int,
	containerDefinite bool,
) (autoMin, minContent, maxContent float32) {
	// Fast path: if none of the spanned tracks have an intrinsic min or max function,
	// contributions are never read by SizeTracks!
	if !spanHasIntrinsicTrack(axisDefs, start, end) && containerDefinite {
		return 0, 0, 0
	}

	mgn := resolveEdgesFixed(cs.Margin, parentBasis.Width)
	mgnSum := mgn.Horizontal()
	if !isInline {
		mgnSum = mgn.Vertical()
	}

	minStyle, maxStyle := resolveMinMaxBorderAxis(cs, isInline, parentBasis, cpb)
	axisDim := cs.Size.Width
	axisBasis := parentBasis.Width
	axisOverflow := cs.Overflow.Width
	minDim := cs.MinSize.Width
	if !isInline {
		axisDim = cs.Size.Height
		axisBasis = parentBasis.Height
		axisOverflow = cs.Overflow.Height
		minDim = cs.MinSize.Height
	}

	// Explicit preferred size on this axis (or transferred via aspect-ratio from orthKnown):
	var preferredOpt Option[float32]
	if v, ok := axisDim.Resolve(axisBasis).Unwrap(); ok {
		preferredOpt = Some(toBorderBox(v, cs.BoxSizing, isInline, cpb))
	} else if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 && orthKnown.IsSome() {
		if isInline {
			preferredOpt = Some(widthFromAspectRatio(orthKnown.UnwrapOr(0), ar, cs.BoxSizing, cpb))
		} else {
			preferredOpt = Some(heightFromAspectRatio(orthKnown.UnwrapOr(0), ar, cs.BoxSizing, cpb))
		}
	}

	var minCInner, maxCInner float32
	if p, ok := preferredOpt.Unwrap(); ok {
		clamped := clampInf(p, minStyle, maxStyle)
		minCInner = clamped
		maxCInner = clamped
	} else {
		var pk Size[Option[float32]]
		var paMin, paMax Size[AvailableSpace]
		if isInline {
			pk.Height = orthKnown
			paMin.Width = AvailMin()
			paMax.Width = AvailMax()
			if oh, ok := orthKnown.Unwrap(); ok {
				paMin.Height = Definite(oh)
				paMax.Height = Definite(oh)
			} else {
				paMin.Height = AvailMax()
				paMax.Height = AvailMax()
			}
		} else {
			pk.Width = orthKnown
			paMin.Height = AvailMin()
			paMax.Height = AvailMax()
			if ow, ok := orthKnown.Unwrap(); ok {
				paMin.Width = Definite(ow)
				paMax.Width = Definite(ow)
			} else {
				paMin.Width = AvailMax()
				paMax.Width = AvailMax()
			}
		}
		outMin := ctx.computeNode(ch, pk, parentBasis, paMin, runComputeSize, true)
		outMax := ctx.computeNode(ch, pk, parentBasis, paMax, runComputeSize, true)
		if isInline {
			minCInner = clampInf(outMin.size.Width, minStyle, maxStyle)
			maxCInner = clampInf(outMax.size.Width, minStyle, maxStyle)
		} else {
			minCInner = clampInf(outMin.size.Height, minStyle, maxStyle)
			maxCInner = clampInf(outMax.size.Height, minStyle, maxStyle)
		}
	}

	// Automatic minimum contribution (CSS Grid §6.6):
	// Look at spanned tracks: if the item spans at least one track whose max is NOT flexible,
	// wait: CSS Grid §6.6 clamps automatic minimum size by preferred/max size when overflow == visible,
	// and when overflow != visible automatic minimum size is 0 (outer = max(0, cpb + mgnSum)).
	var autoMinInner float32
	if !minDim.IsAuto() {
		autoMinInner = minStyle
	} else if !axisOverflow.AllowsAutoMin() {
		autoMinInner = cpbAxis(cpb, isInline)
	} else {
		// Content-based minimum size clamped by specified/transferred/max size:
		// If preferredOpt was set, minCInner already equals clamp(preferred, minStyle, maxStyle);
		//Wait: if preferredOpt is SMALLER than intrinsic min-content (e.g. width: 30px on a 90px word),
		// CSS Grid §6.6 says automatic min size = min(contentMin, preferredSize, maxSize)!
		// Whereas min-content contribution (§11.5) for a box with definite preferred width IS preferredSize!
		if p, ok := preferredOpt.Unwrap(); ok {
			// Measure raw min-content only if needed? No: min(contentMin, p) <= p, wait:
			// What if width: 200px on a 40px word in a 1fr column?
			// In CSS Grid §6.6: Specified Size Suggestion: if width is specified (200px), automatic minimum size is min(specified, max) = 200px?
			// NO! Wait: in CSS Grid §6.6: "If the item has a preferred size ... its automatic minimum size is the smaller of its content-based minimum size and its specified size suggestion" — NO, wait:
			// Let's check W3C CSS Grid §6.6 / Flexbox §4.5!
			// In Flexbox §4.5 & Grid §6.6:
			// automatic minimum size = min(content size suggestion, specified size suggestion) clamped by max size!
			// Wait: if an item has `width: 200px` and NO text (empty div -> content size suggestion = 0!), what is its `min-width: auto` in a `1fr` track inside a `100px` grid?!
			// Think! If `<div style="display:grid; width:100px; grid-template-columns:1fr"><div style="width:200px"></div></div>`:
			// Wait: for an empty div with `width: 200px`, in CSS Grid §6.6:
			// Does `1fr` become `200px` or `100px`?
			// Wait: in CSS Grid §6.6:
			// - For a track with an `auto` min sizing function and a **non-flexible** max sizing function, `auto` minimum contribution uses specified width (200px).
			// - For a track with a **flexible** (`fr`) max sizing function, CSS Grid §6.6 says: automatic minimum size = `min(content-suggestion, specified-suggestion)`!Wait: for a non-replaced element (div), content-suggestion is `min-content` size of its contents (ignoring `width: 200px`), so `min(0, 200) = 0`, OR in Chrome is `min-content` of `<div style="width:200px">` equal to `200px`?!
			// Let's check! In CSS Sizing Level 3 §5.1, the min-content contribution of a grid item with definite `width: 200px` IS `200px`, EXCEPT for the automatic minimum size of a grid/flex item (§4.5 / §6.6) where "content size suggestion" is the min-content size *clamped by max-size, computed as if width were auto*!
			var pk Size[Option[float32]]
			var pa Size[AvailableSpace]
			if isInline {
				pk.Height = orthKnown
				pa.Width = AvailMin()
				if oh, ok := orthKnown.Unwrap(); ok {
					pa.Height = Definite(oh)
				} else {
					pa.Height = AvailMax()
				}
			} else {
				pk.Width = orthKnown
				pa.Height = AvailMin()
				if ow, ok := orthKnown.Unwrap(); ok {
					pa.Width = Definite(ow)
				} else {
					pa.Width = AvailMax()
				}
			}
			if isInline {
				ctx.ignoreStyleW = ch
			} else {
				ctx.ignoreStyleH = ch
			}
			rawMin := ctx.computeNode(ch, pk, parentBasis, pa, runComputeSize, true)
			ctx.ignoreStyleW = NoNode
			ctx.ignoreStyleH = NoNode
			cSug := rawMin.size.Width
			if !isInline {
				cSug = rawMin.size.Height
			}
			// Wait: if the item does NOT span a flexible track, CSS Grid §11.5 says for `auto` min track sizing,
			// the minimum contribution of an item with a definite preferred size is its outer preferred size (`clamped`),
			// whereas when spanning a flexible (`fr`) track, §6.6 uses `min(cSug, p)`!
			spansFlexible := false
			for t := start; t < end && t < len(axisDefs); t++ {
				if axisDefs[t].Max.IsFlexible() {
					spansFlexible = true
					break
				}
			}
			if spansFlexible {
				autoMinInner = min32(cSug, p)
				autoMinInner = clampInf(autoMinInner, cpbAxis(cpb, isInline), maxStyle)
			} else {
				autoMinInner = clampInf(p, minStyle, maxStyle)
			}
		} else {
			autoMinInner = minCInner
		}
	}

	return max32(0, autoMinInner+mgnSum), max32(0, minCInner+mgnSum), max32(0, maxCInner+mgnSum)
}

func (ctx *solveCtx) resolveGridItemAxisUsedSize(
	cs Style,
	cpb, mgn Edges,
	isInline bool,
	areaSize float32,
	containerAlignItems ItemAlignment,
) float32 {
	basis := Size[Option[float32]]{Width: Some(areaSize), Height: Some(areaSize)}
	minB, maxB := resolveMinMaxBorderAxis(cs, isInline, basis, cpb)
	dim := cs.Size.Width
	selfAlign := cs.JustifySelf
	autoStart, autoEnd := cs.Margin.Left.IsAuto(), cs.Margin.Right.IsAuto()
	mgnFixed := mgn.Horizontal()
	if !isInline {
		dim = cs.Size.Height
		selfAlign = cs.AlignSelf
		autoStart, autoEnd = cs.Margin.Top.IsAuto(), cs.Margin.Bottom.IsAuto()
		mgnFixed = mgn.Vertical()
	}
	if selfAlign == AlignItemAuto {
		selfAlign = containerAlignItems
	}
	if selfAlign == AlignItemAuto {
		selfAlign = AlignItemStretch
	}
	if v, ok := dim.Resolve(Some(areaSize)).Unwrap(); ok {
		return clampInf(toBorderBox(v, cs.BoxSizing, isInline, cpb), minB, maxB)
	}
	if selfAlign == AlignItemStretch && !autoStart && !autoEnd && cs.AspectRatio.IsNone() {
		return clampInf(max32(0, areaSize-mgnFixed), minB, maxB)
	}
	return clampInf(max32(0, areaSize-mgnFixed), minB, maxB)
}

func (ctx *solveCtx) alignGridItemAxis(
	ch NodeID,
	cs Style,
	cpb Edges,
	isInline bool,
	areaSize float32,
	orthKnown Option[float32],
	areaBasis Size[Option[float32]],
	containerAlignItems ItemAlignment,
	isBaseline bool,
	rowAscent, itemAscent float32,
) (usedSize, mStart, mEnd, offset float32) {
	fixedMgn := resolveEdgesFixed(cs.Margin, areaBasis.Width)
	var autoStart, autoEnd bool
	var dim Dimension
	var selfAlign ItemAlignment
	if isInline {
		mStart, mEnd = fixedMgn.Left, fixedMgn.Right
		autoStart, autoEnd = cs.Margin.Left.IsAuto(), cs.Margin.Right.IsAuto()
		dim = cs.Size.Width
		selfAlign = cs.JustifySelf
	} else {
		mStart, mEnd = fixedMgn.Top, fixedMgn.Bottom
		autoStart, autoEnd = cs.Margin.Top.IsAuto(), cs.Margin.Bottom.IsAuto()
		dim = cs.Size.Height
		selfAlign = cs.AlignSelf
	}
	if selfAlign == AlignItemAuto {
		selfAlign = containerAlignItems
	}
	if selfAlign == AlignItemAuto {
		selfAlign = AlignItemStretch
	}

	minB, maxB := resolveMinMaxBorderAxis(cs, isInline, areaBasis, cpb)

	if v, ok := dim.Resolve(Some(areaSize)).Unwrap(); ok {
		usedSize = clampInf(toBorderBox(v, cs.BoxSizing, isInline, cpb), minB, maxB)
	} else if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 && orthKnown.IsSome() {
		if isInline {
			usedSize = clampInf(widthFromAspectRatio(orthKnown.UnwrapOr(0), ar, cs.BoxSizing, cpb), minB, maxB)
		} else {
			usedSize = clampInf(heightFromAspectRatio(orthKnown.UnwrapOr(0), ar, cs.BoxSizing, cpb), minB, maxB)
		}
	} else if selfAlign == AlignItemStretch && !autoStart && !autoEnd && cs.AspectRatio.IsNone() {
		usedSize = clampInf(max32(0, areaSize-mStart-mEnd), minB, maxB)
	} else {
		// Fit-content / natural size inside areaSize:
		var pk Size[Option[float32]]
		var pa Size[AvailableSpace]
		availInArea := max32(0, areaSize-mStart-mEnd)
		if isInline {
			pk.Height = orthKnown
			pa.Width = Definite(availInArea)
			if oh, ok := orthKnown.Unwrap(); ok {
				pa.Height = Definite(oh)
			} else {
				pa.Height = AvailMax()
			}
			// Fit-content inline width = min(max-content, max(min-content, availInArea)).
			maxOut := ctx.computeNode(ch, pk, areaBasis, Size[AvailableSpace]{Width: AvailMax(), Height: pa.Height}, runComputeSize, true)
			minOut := ctx.computeNode(ch, pk, areaBasis, Size[AvailableSpace]{Width: AvailMin(), Height: pa.Height}, runComputeSize, true)
			fit := min32(maxOut.size.Width, max32(minOut.size.Width, availInArea))
			if ar, ok := cs.AspectRatio.Unwrap(); ok && ar > 0 && cs.MeasureIsNil(ctx.tree, ch) {
				_ = ar
			}
			usedSize = clampInf(fit, minB, maxB)
		} else {
			pk.Width = orthKnown
			if ow, ok := orthKnown.Unwrap(); ok {
				pa.Width = Definite(ow)
			} else {
				pa.Width = Definite(areaBasis.Width.UnwrapOr(0))
			}
			pa.Height = Definite(availInArea)
			out := ctx.computeNode(ch, pk, areaBasis, pa, runComputeSize, true)
			usedSize = clampInf(out.size.Height, minB, maxB)
		}
	}

	free := areaSize - usedSize
	switch {
	case autoStart && autoEnd:
		if free > 0 {
			mStart = free * 0.5
			mEnd = free - mStart
		} else {
			mStart = 0
			mEnd = 0
		}
		offset = mStart
	case autoStart:
		mStart = max32(0, free-mEnd)
		offset = mStart
	case autoEnd:
		mEnd = max32(0, free-mStart)
		offset = mStart
	case isBaseline:
		offset = mStart + (rowAscent - itemAscent)
	default:
		rem := free - mStart - mEnd
		switch selfAlign {
		case AlignItemCenter:
			offset = mStart + rem*0.5
		case AlignItemEnd, AlignItemFlexEnd:
			offset = mStart + rem
		default: // Start, FlexStart, Stretch, Baseline fallback
			offset = mStart
		}
	}
	return usedSize, mStart, mEnd, offset
}

func (s Style) MeasureIsNil(t Tree, id NodeID) bool {
	return t.Measure(id) == nil
}

// ---------------------------------------------------------------------------
// Absolute Positioning (CSS Positioned Layout Level 3)
// ---------------------------------------------------------------------------

func (ctx *solveCtx) layoutAbsoluteChild(
	ch NodeID,
	order uint32,
	cb Rect, // containing block in parent border-box coordinates
	contentOrigin Point,
	containerJustify, containerAlign ItemAlignment,
) (maxContentX, maxContentY float32) {
	cs := styleOrDefault(ctx.tree, ch)
	cbBasis := Size[Option[float32]]{
		Width:  Some(cb.Size.Width),
		Height: Some(cb.Size.Height),
	}
	cpb := edgesPB(cs, cbBasis.Width)
	fixedMgn := resolveEdgesFixed(cs.Margin, cbBasis.Width)

	leftOpt := cs.Inset.Left.Resolve(cbBasis.Width)
	rightOpt := cs.Inset.Right.Resolve(cbBasis.Width)
	topOpt := cs.Inset.Top.Resolve(cbBasis.Height)
	botOpt := cs.Inset.Bottom.Resolve(cbBasis.Height)

	minW, maxW := resolveMinMaxBorderAxis(cs, true, cbBasis, cpb)
	minH, maxH := resolveMinMaxBorderAxis(cs, false, cbBasis, cpb)

	var knownW, knownH Option[float32]
	if w, ok := cs.Size.Width.Resolve(cbBasis.Width).Unwrap(); ok {
		knownW = Some(clampInf(toBorderBox(w, cs.BoxSizing, true, cpb), minW, maxW))
	} else if leftOpt.IsSome() && rightOpt.IsSome() && cs.AspectRatio.IsNone() {
		stretchW := max32(0, cb.Size.Width-leftOpt.UnwrapOr(0)-rightOpt.UnwrapOr(0)-fixedMgn.Horizontal())
		knownW = Some(clampInf(stretchW, minW, maxW))
	}

	if h, ok := cs.Size.Height.Resolve(cbBasis.Height).Unwrap(); ok {
		knownH = Some(clampInf(toBorderBox(h, cs.BoxSizing, false, cpb), minH, maxH))
	} else if topOpt.IsSome() && botOpt.IsSome() && cs.AspectRatio.IsNone() {
		stretchH := max32(0, cb.Size.Height-topOpt.UnwrapOr(0)-botOpt.UnwrapOr(0)-fixedMgn.Vertical())
		knownH = Some(clampInf(stretchH, minH, maxH))
	}

	known := applyAspectRatio(Size[Option[float32]]{Width: knownW, Height: knownH}, cs, cbBasis, cpb)
	if known.Width.IsNone() && leftOpt.IsSome() && rightOpt.IsSome() {
		stretchW := max32(0, cb.Size.Width-leftOpt.UnwrapOr(0)-rightOpt.UnwrapOr(0)-fixedMgn.Horizontal())
		known.Width = Some(clampInf(stretchW, minW, maxW))
		known = applyAspectRatio(known, cs, cbBasis, cpb)
	}
	if known.Height.IsNone() && topOpt.IsSome() && botOpt.IsSome() {
		stretchH := max32(0, cb.Size.Height-topOpt.UnwrapOr(0)-botOpt.UnwrapOr(0)-fixedMgn.Vertical())
		known.Height = Some(clampInf(stretchH, minH, maxH))
		known = applyAspectRatio(known, cs, cbBasis, cpb)
	}

	availW := Definite(max32(0, cb.Size.Width-leftOpt.UnwrapOr(0)-rightOpt.UnwrapOr(0)-fixedMgn.Horizontal()))
	availH := Definite(max32(0, cb.Size.Height-topOpt.UnwrapOr(0)-botOpt.UnwrapOr(0)-fixedMgn.Vertical()))

	cout := ctx.computeNode(ch, known, cbBasis, Size[AvailableSpace]{Width: availW, Height: availH}, runPerformLayout, true)
	w := clampInf(cout.size.Width, minW, maxW)
	h := clampInf(cout.size.Height, minH, maxH)
	if !cache.FloatEqual(w, cout.size.Width) || !cache.FloatEqual(h, cout.size.Height) {
		cout = ctx.computeNode(ch, Size[Option[float32]]{Width: Some(w), Height: Some(h)}, cbBasis, Size[AvailableSpace]{Width: Definite(w), Height: Definite(h)}, runPerformLayout, true)
	}

	effJust := cs.JustifySelf
	if effJust == AlignItemAuto {
		effJust = containerJustify
	}
	effAlign := cs.AlignSelf
	if effAlign == AlignItemAuto {
		effAlign = containerAlign
	}

	xInCB, mLeft, mRight := resolveAbsAxisOffset(
		cb.Size.Width, w, leftOpt, rightOpt,
		cs.Margin.Left.IsAuto(), cs.Margin.Right.IsAuto(),
		fixedMgn.Left, fixedMgn.Right, effJust,
	)
	yInCB, mTop, mBot := resolveAbsAxisOffset(
		cb.Size.Height, h, topOpt, botOpt,
		cs.Margin.Top.IsAuto(), cs.Margin.Bottom.IsAuto(),
		fixedMgn.Top, fixedMgn.Bottom, effAlign,
	)

	loc := Point{X: cb.Origin.X + xInCB, Y: cb.Origin.Y + yInCB}
	if cst := ctx.tree.NodeState(ch); cst != nil {
		cst.Unrounded.Order = order
		cst.Unrounded.Location = loc
		cst.Unrounded.Margin = Edges{Top: mTop, Right: mRight, Bottom: mBot, Left: mLeft}
		cst.Final = cst.Unrounded
	}

	// Scrollable overflow contribution relative to parent's contentOrigin:
	relRight := (loc.X - contentOrigin.X) + w
	relBottom := (loc.Y - contentOrigin.Y) + h
	return max32(0, relRight), max32(0, relBottom)
}

func resolveAbsAxisOffset(
	cbSpan, itemSize float32,
	startInset, endInset Option[float32],
	autoStart, autoEnd bool,
	fixedStart, fixedEnd float32,
	selfAlign ItemAlignment,
) (offset, mStart, mEnd float32) {
	mStart, mEnd = fixedStart, fixedEnd
	sVal, hasS := startInset.Unwrap()
	eVal, hasE := endInset.Unwrap()

	switch {
	case hasS && hasE:
		free := cbSpan - sVal - eVal - itemSize
		switch {
		case autoStart && autoEnd:
			if free >= 0 {
				mStart = free * 0.5
				mEnd = free - mStart
			} else {
				mStart = 0
				mEnd = free
			}
			return sVal + mStart, mStart, mEnd
		case autoStart:
			mStart = free - fixedEnd
			return sVal + mStart, mStart, mEnd
		case autoEnd:
			mEnd = free - fixedStart
			return sVal + fixedStart, mStart, mEnd
		default:
			rem := free - fixedStart - fixedEnd
			switch selfAlign {
			case AlignItemCenter:
				return sVal + fixedStart + rem*0.5, mStart, mEnd
			case AlignItemEnd, AlignItemFlexEnd:
				return sVal + fixedStart + rem, mStart, mEnd
			default:
				return sVal + fixedStart, mStart, mEnd
			}
		}
	case hasS:
		if autoStart {
			mStart = 0
		}
		if autoEnd {
			mEnd = 0
		}
		return sVal + mStart, mStart, mEnd
	case hasE:
		if autoStart {
			mStart = 0
		}
		if autoEnd {
			mEnd = 0
		}
		return cbSpan - eVal - mEnd - itemSize, mStart, mEnd
	default:
		if autoStart {
			mStart = 0
		}
		if autoEnd {
			mEnd = 0
		}
		rem := cbSpan - itemSize - mStart - mEnd
		switch selfAlign {
		case AlignItemCenter:
			return mStart + rem*0.5, mStart, mEnd
		case AlignItemEnd, AlignItemFlexEnd:
			return mStart + rem, mStart, mEnd
		default:
			return mStart, mStart, mEnd
		}
	}
}

// ---------------------------------------------------------------------------
// Shared Box-Model, Cache, and Grid Conversion Helpers
// ---------------------------------------------------------------------------

func scrollbarGutter(s Style) Size[float32] {
	var out Size[float32]
	sw := max32(0, s.ScrollbarWidth)
	if sw == 0 {
		return out
	}
	// Vertical scrollbar (Overflow.Height == Scroll) sits on the inline-end (right) edge -> Width.
	if s.Overflow.Height == OverflowScroll {
		out.Width = sw
	}
	// Horizontal scrollbar (Overflow.Width == Scroll) sits on the block-end (bottom) edge -> Height.
	if s.Overflow.Width == OverflowScroll {
		out.Height = sw
	}
	return out
}

func resolveEdgesFixed(d EdgeDims, basis Option[float32]) Edges {
	return Edges{
		Top:    d.Top.Resolve(basis).UnwrapOr(0),
		Right:  d.Right.Resolve(basis).UnwrapOr(0),
		Bottom: d.Bottom.Resolve(basis).UnwrapOr(0),
		Left:   d.Left.Resolve(basis).UnwrapOr(0),
	}
}

func resolveEdgesNonNeg(d EdgeDims, basis Option[float32]) Edges {
	return Edges{
		Top:    max32(0, d.Top.Resolve(basis).UnwrapOr(0)),
		Right:  max32(0, d.Right.Resolve(basis).UnwrapOr(0)),
		Bottom: max32(0, d.Bottom.Resolve(basis).UnwrapOr(0)),
		Left:   max32(0, d.Left.Resolve(basis).UnwrapOr(0)),
	}
}

func edgesPB(s Style, inlineBasis Option[float32]) Edges {
	p := resolveEdgesNonNeg(s.Padding, inlineBasis)
	b := resolveEdgesNonNeg(s.Border, inlineBasis)
	return Edges{
		Top:    p.Top + b.Top,
		Right:  p.Right + b.Right,
		Bottom: p.Bottom + b.Bottom,
		Left:   p.Left + b.Left,
	}
}

func cpbAxis(pb Edges, isHoriz bool) float32 {
	if isHoriz {
		return pb.Horizontal()
	}
	return pb.Vertical()
}

func toBorderBox(val float32, bs BoxSizing, isHoriz bool, pb Edges) float32 {
	extra := cpbAxis(pb, isHoriz)
	if bs == BoxSizingContentBox {
		return max32(extra, val+extra)
	}
	return max32(extra, val)
}

func widthFromAspectRatio(borderH, ar float32, bs BoxSizing, pb Edges) float32 {
	if bs == BoxSizingContentBox {
		ch := max32(0, borderH-pb.Vertical())
		return ch*ar + pb.Horizontal()
	}
	return max32(pb.Horizontal(), borderH*ar)
}

func heightFromAspectRatio(borderW, ar float32, bs BoxSizing, pb Edges) float32 {
	if ar <= 0 {
		return pb.Vertical()
	}
	if bs == BoxSizingContentBox {
		cw := max32(0, borderW-pb.Horizontal())
		return cw/ar + pb.Vertical()
	}
	return max32(pb.Vertical(), borderW/ar)
}

func resolveKnownStyleSizes(s Style, parentBasis Size[Option[float32]], pb Edges) Size[Option[float32]] {
	var out Size[Option[float32]]
	if w, ok := s.Size.Width.Resolve(parentBasis.Width).Unwrap(); ok {
		out.Width = Some(toBorderBox(w, s.BoxSizing, true, pb))
	}
	if h, ok := s.Size.Height.Resolve(parentBasis.Height).Unwrap(); ok {
		out.Height = Some(toBorderBox(h, s.BoxSizing, false, pb))
	}
	return out
}

func resolveMaxBorderDim(s Style, isHoriz bool, parentBasis Size[Option[float32]], pb Edges) (float32, bool) {
	d := s.MaxSize.Width
	b := parentBasis.Width
	if !isHoriz {
		d = s.MaxSize.Height
		b = parentBasis.Height
	}
	if v, ok := d.Resolve(b).Unwrap(); ok {
		return toBorderBox(v, s.BoxSizing, isHoriz, pb), true
	}
	return 0, false
}

func resolveMinMaxBorderAxis(s Style, isHoriz bool, parentBasis Size[Option[float32]], pb Edges) (minB, maxB float32) {
	minDim := s.MinSize.Width
	maxDim := s.MaxSize.Width
	b := parentBasis.Width
	if !isHoriz {
		minDim = s.MinSize.Height
		maxDim = s.MaxSize.Height
		b = parentBasis.Height
	}
	minB = cpbAxis(pb, isHoriz)
	if v, ok := minDim.Resolve(b).Unwrap(); ok {
		minB = toBorderBox(v, s.BoxSizing, isHoriz, pb)
	}
	maxB = float32(math.Inf(1))
	if v, ok := maxDim.Resolve(b).Unwrap(); ok {
		maxB = toBorderBox(v, s.BoxSizing, isHoriz, pb)
	}
	if maxB < minB {
		// CSS 2.1 §10.4 / §10.7: min-width/height wins over max-width/height!
		maxB = minB
	}
	return minB, maxB
}

func clampBorderDim(v float32, s Style, isHoriz bool, parentBasis Size[Option[float32]], pb Edges) float32 {
	minB, maxB := resolveMinMaxBorderAxis(s, isHoriz, parentBasis, pb)
	return clampInf(v, minB, maxB)
}

func clampInf(v, minV, maxV float32) float32 {
	if !math.IsInf(float64(maxV), 1) && v > maxV {
		v = maxV
	}
	if v < minV {
		v = minV
	}
	if v < 0 {
		v = 0
	}
	return v
}

func applyAspectRatio(known Size[Option[float32]], s Style, parentBasis Size[Option[float32]], pb Edges) Size[Option[float32]] {
	ar, ok := s.AspectRatio.Unwrap()
	if !ok || ar <= 0 {
		return known
	}
	if known.Width.IsSome() && known.Height.IsNone() {
		w := clampBorderDim(known.Width.UnwrapOr(0), s, true, parentBasis, pb)
		h := clampBorderDim(heightFromAspectRatio(w, ar, s.BoxSizing, pb), s, false, parentBasis, pb)
		return Size[Option[float32]]{Width: Some(w), Height: Some(h)}
	}
	if known.Height.IsSome() && known.Width.IsNone() {
		h := clampBorderDim(known.Height.UnwrapOr(0), s, false, parentBasis, pb)
		w := clampBorderDim(widthFromAspectRatio(h, ar, s.BoxSizing, pb), s, true, parentBasis, pb)
		return Size[Option[float32]]{Width: Some(w), Height: Some(h)}
	}
	return known
}

func subAvail(a AvailableSpace, sub float32) AvailableSpace {
	if a.Kind != AvailDefinite {
		return a
	}
	return Definite(max32(0, a.Value-sub))
}

func orOpt(a, b Option[float32]) Option[float32] {
	if a.IsSome() {
		return a
	}
	return b
}

func optFloatEq(a, b Option[float32]) bool {
	if a.IsSome() != b.IsSome() {
		return false
	}
	if !a.IsSome() {
		return true
	}
	return cache.FloatEqual(a.value, b.value)
}

func availEq(a, b AvailableSpace) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind != AvailDefinite {
		return true
	}
	return cache.FloatEqual(a.Value, b.Value)
}

func cacheMatchesLayout(entry LayoutCacheEntry, known, parent Size[Option[float32]], avail Size[AvailableSpace]) bool {
	return entry.Valid &&
		optFloatEq(entry.Known.Width, known.Width) &&
		optFloatEq(entry.Known.Height, known.Height) &&
		optFloatEq(entry.Parent.Width, parent.Width) &&
		optFloatEq(entry.Parent.Height, parent.Height) &&
		availEq(entry.Available.Width, avail.Width) &&
		availEq(entry.Available.Height, avail.Height)
}

func sanitizeKnown(k Size[Option[float32]]) Size[Option[float32]] {
	if w, ok := k.Width.Unwrap(); ok {
		if math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
			k.Width = None[float32]()
		} else if w < 0 {
			k.Width = Some(float32(0))
		}
	}
	if h, ok := k.Height.Unwrap(); ok {
		if math.IsNaN(float64(h)) || math.IsInf(float64(h), 0) {
			k.Height = None[float32]()
		} else if h < 0 {
			k.Height = Some(float32(0))
		}
	}
	return k
}

func isFiniteSize(sz Size[float32]) bool {
	return !math.IsNaN(float64(sz.Width)) && !math.IsInf(float64(sz.Width), 0) &&
		!math.IsNaN(float64(sz.Height)) && !math.IsInf(float64(sz.Height), 0)
}

func sanitizeSize(sz Size[float32]) Size[float32] {
	var out Size[float32]
	if !math.IsNaN(float64(sz.Width)) && !math.IsInf(float64(sz.Width), 0) && sz.Width > 0 {
		out.Width = sz.Width
	}
	if !math.IsNaN(float64(sz.Height)) && !math.IsInf(float64(sz.Height), 0) && sz.Height > 0 {
		out.Height = sz.Height
	}
	return out
}

func contentAlignCode(a ContentAlignment, isReverse, isCross bool) uint8 {
	switch a {
	case AlignContentEnd:
		if isReverse {
			return 0
		}
		return 1
	case AlignContentFlexEnd:
		return 1
	case AlignContentStart:
		if isReverse {
			return 1
		}
		return 0
	case AlignContentFlexStart, AlignContentNormal, AlignContentStretch:
		_ = isCross
		return 0
	case AlignContentCenter:
		return 2
	case AlignContentSpaceBetween:
		return 3
	case AlignContentSpaceAround:
		return 4
	case AlignContentSpaceEvenly:
		return 5
	default:
		return 0
	}
}

func gridContentAlignCode(a ContentAlignment) uint8 {
	switch a {
	case AlignContentEnd, AlignContentFlexEnd:
		return 1
	case AlignContentCenter:
		return 2
	case AlignContentSpaceBetween:
		return 3
	case AlignContentSpaceAround:
		return 4
	case AlignContentSpaceEvenly:
		return 5
	default: // Normal, Stretch, Start, FlexStart
		return 0
	}
}

func availSizingMode(innerOpt Option[float32], avail AvailableSpace) uint8 {
	if innerOpt.IsSome() {
		return 0
	}
	if avail.Kind == AvailMinContent {
		return 1
	}
	return 2
}

func autoRepeatAxisLimit(
	innerOpt Option[float32],
	avail AvailableSpace,
	s Style,
	isHoriz bool,
	parentSize Size[Option[float32]],
	pb Edges,
	inset float32,
) (float32, bool) {
	if v, ok := innerOpt.Unwrap(); ok {
		return v, true
	}
	if maxB, ok := resolveMaxBorderDim(s, isHoriz, parentSize, pb); ok {
		return max32(0, maxB-inset), true
	}
	if avail.Kind == AvailDefinite {
		return max32(0, avail.Value-inset), true
	}
	minB, _ := resolveMinMaxBorderAxis(s, isHoriz, parentSize, pb)
	if minB > cpbAxis(pb, isHoriz) {
		return max32(0, minB-inset), true
	}
	return 0, false
}

func convertBreadth(b TrackBreadth, fitLim Dimension) grid.Breadth {
	switch b.Kind {
	case BreadthLength:
		return grid.Breadth{Kind: grid.BreadthLength, Value: b.Value}
	case BreadthPercent:
		return grid.Breadth{Kind: grid.BreadthPercent, Value: b.Value}
	case BreadthFr:
		return grid.Breadth{Kind: grid.BreadthFr, Value: b.Value}
	case BreadthMinContent:
		return grid.Breadth{Kind: grid.BreadthMinContent}
	case BreadthMaxContent:
		return grid.Breadth{Kind: grid.BreadthMaxContent}
	case BreadthFitContent:
		if fitLim.Kind == DimPercent {
			return grid.Breadth{Kind: grid.BreadthFitContent, Value: fitLim.Value, Pct: true}
		}
		if b.Value < 0 {
			return grid.Breadth{Kind: grid.BreadthFitContent, Value: -b.Value, Pct: true}
		}
		val := b.Value
		if fitLim.Kind == DimLength {
			val = fitLim.Value
		}
		return grid.Breadth{Kind: grid.BreadthFitContent, Value: val}
	default:
		return grid.Breadth{Kind: grid.BreadthAuto}
	}
}

func convertTrackSize(ts TrackSize) grid.TrackFunc {
	return grid.TrackFunc{
		Min: convertBreadth(ts.Min, Dimension{}),
		Max: convertBreadth(ts.Max, ts.Limit),
	}
}

func convertAutoTrackList(list []TrackSize) []grid.TrackFunc {
	if len(list) == 0 {
		return nil
	}
	out := make([]grid.TrackFunc, len(list))
	for i, ts := range list {
		out[i] = convertTrackSize(ts)
	}
	return out
}

func convertTemplateSegments(gt GridTemplate) []grid.TemplateSegment {
	if len(gt.Tracks) == 0 {
		return nil
	}
	segs := make([]grid.TemplateSegment, len(gt.Tracks))
	for i, d := range gt.Tracks {
		switch d.Repeat {
		case RepeatNone:
			segs[i] = grid.TemplateSegment{
				Repeat: 0,
				Tracks: []grid.TrackFunc{convertTrackSize(d.Single)},
			}
		default:
			tfs := make([]grid.TrackFunc, len(d.Tracks))
			for k, tr := range d.Tracks {
				tfs[k] = convertTrackSize(tr)
			}
			segs[i] = grid.TemplateSegment{
				Repeat:         uint8(d.Repeat),
				Count:          int(d.Count),
				Tracks:         tfs,
				InnerLineNames: d.InnerLineNames,
			}
		}
	}
	return segs
}

func resolveItemPlacementSpec(cs Style, areas map[string]grid.Area) (rowSpec, colSpec grid.AxisPlacement) {
	if cs.GridArea != "" {
		if a, ok := areas[cs.GridArea]; ok {
			rowSpec = grid.AxisPlacement{
				Start: grid.LineSpec{Kind: 1, Index: a.RowStart + 1},
				End:   grid.LineSpec{Kind: 1, Index: a.RowEnd + 1},
			}
			colSpec = grid.AxisPlacement{
				Start: grid.LineSpec{Kind: 1, Index: a.ColStart + 1},
				End:   grid.LineSpec{Kind: 1, Index: a.ColEnd + 1},
			}
			return rowSpec, colSpec
		}
	}
	return convertLineRange(cs.GridRow), convertLineRange(cs.GridColumn)
}

func convertLineRange(lr LineRange) grid.AxisPlacement {
	return grid.AxisPlacement{
		Start: convertGridLine(lr.Start),
		End:   convertGridLine(lr.End),
	}
}

func convertGridLine(gl GridLine) grid.LineSpec {
	return grid.LineSpec{
		Kind:  uint8(gl.Kind),
		Index: int(gl.Index),
		Name:  gl.Name,
	}
}

func spanHasIntrinsicTrack(defs []grid.TrackFunc, start, end int) bool {
	for i := start; i < end && i < len(defs); i++ {
		if i >= 0 && !defs[i].Collapsed {
			if defs[i].Min.IsIntrinsic() || defs[i].Max.IsIntrinsic() ||
				defs[i].Min.Kind == grid.BreadthPercent || defs[i].Max.Kind == grid.BreadthPercent {
				return true
			}
		}
	}
	return false
}

func defsHavePercent(defs []grid.TrackFunc) bool {
	for i := range defs {
		if !defs[i].Collapsed &&
			(defs[i].Min.Kind == grid.BreadthPercent || defs[i].Max.Kind == grid.BreadthPercent ||
				(defs[i].Max.Kind == grid.BreadthFitContent && defs[i].Max.Pct)) {
			return true
		}
	}
	return false
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
