// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// TinyGo's js/wasm os package omits os.SameFile, which nttypeset's transitive
// ntconfine dependency references. Keep wall-of-screens buildable under
// tinygo -target=wasm using pure ntlayout + round + basicfont until ntconfine
// drops os.SameFile on GOOS=js.
//go:build tinygo && js

package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"nimbleterminal.dev/nt3d"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
	"nimbleterminal.dev/ntlayout/spatial"
)

func scaleSpecTreeUnits(tree *ntlayout.ArenaTree, root ntlayout.NodeID) error {
	var walk func(id ntlayout.NodeID) error
	walk = func(id ntlayout.NodeID) error {
		bs, err := scaleDemoStyle(tree.BaseStyle(id))
		if err != nil {
			return err
		}
		tree.SetBaseStyle(id, bs)
		st, err := scaleDemoStyle(*tree.Style(id))
		if err != nil {
			return err
		}
		tree.SetStyle(id, st)
		for _, ch := range tree.Children(id) {
			if err := walk(ch); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

func scaleDemoDim(d ntlayout.Dimension) (ntlayout.Dimension, error) {
	if d.Kind != ntlayout.DimLength {
		return d, nil
	}
	switch d.Unit {
	case ntlayout.UnitNone, ntlayout.UnitPx:
		return d, nil
	case ntlayout.UnitCh:
		return ntlayout.Px(d.Value * 10), nil
	case ntlayout.UnitRow:
		return ntlayout.Px(d.Value * 20), nil
	default:
		return d, &ntlayout.UnitError{Token: ntlayout.FormatDimension(d), Unit: d.Unit.String()}
	}
}

func scaleDemoEdges(e ntlayout.EdgeDims) (ntlayout.EdgeDims, error) {
	var err error
	if e.Top, err = scaleDemoDim(e.Top); err != nil {
		return e, err
	}
	if e.Right, err = scaleDemoDim(e.Right); err != nil {
		return e, err
	}
	if e.Bottom, err = scaleDemoDim(e.Bottom); err != nil {
		return e, err
	}
	if e.Left, err = scaleDemoDim(e.Left); err != nil {
		return e, err
	}
	return e, nil
}

func scaleDemoTrack(ts ntlayout.TrackSize) (ntlayout.TrackSize, error) {
	scaleB := func(tb ntlayout.TrackBreadth) (ntlayout.TrackBreadth, error) {
		if tb.Kind != ntlayout.BreadthLength && !(tb.Kind == ntlayout.BreadthFitContent && tb.Value >= 0) {
			return tb, nil
		}
		d, err := scaleDemoDim(ntlayout.Dimension{Kind: ntlayout.DimLength, Value: tb.Value, Unit: tb.Unit})
		if err != nil {
			return tb, err
		}
		tb.Value, tb.Unit = d.Value, d.Unit
		return tb, nil
	}
	var err error
	if ts.Min, err = scaleB(ts.Min); err != nil {
		return ts, err
	}
	if ts.Max, err = scaleB(ts.Max); err != nil {
		return ts, err
	}
	if ts.Syntax == ntlayout.TrackSyntaxFitContent {
		if ts.Limit, err = scaleDemoDim(ts.Limit); err != nil {
			return ts, err
		}
	}
	return ts, nil
}

func scaleDemoTemplate(tpl ntlayout.GridTemplate) (ntlayout.GridTemplate, error) {
	if len(tpl.Tracks) == 0 {
		return tpl, nil
	}
	out := tpl
	out.Tracks = make([]ntlayout.TrackDef, len(tpl.Tracks))
	copy(out.Tracks, tpl.Tracks)
	for i := range out.Tracks {
		var err error
		if out.Tracks[i].Repeat == ntlayout.RepeatNone {
			if out.Tracks[i].Single, err = scaleDemoTrack(out.Tracks[i].Single); err != nil {
				return tpl, err
			}
		} else {
			sub := make([]ntlayout.TrackSize, len(out.Tracks[i].Tracks))
			for j, t := range out.Tracks[i].Tracks {
				if sub[j], err = scaleDemoTrack(t); err != nil {
					return tpl, err
				}
			}
			out.Tracks[i].Tracks = sub
		}
	}
	return out, nil
}

func scaleDemoStyle(s ntlayout.Style) (ntlayout.Style, error) {
	var err error
	for _, p := range []*ntlayout.Dimension{
		&s.Size.Width, &s.Size.Height,
		&s.MinSize.Width, &s.MinSize.Height,
		&s.MaxSize.Width, &s.MaxSize.Height,
		&s.FlexBasis, &s.Gap.Width, &s.Gap.Height,
	} {
		if *p, err = scaleDemoDim(*p); err != nil {
			return s, err
		}
	}
	for _, ep := range []*ntlayout.EdgeDims{&s.Padding, &s.Border, &s.Margin, &s.Inset} {
		if *ep, err = scaleDemoEdges(*ep); err != nil {
			return s, err
		}
	}
	if s.GridTemplateColumns, err = scaleDemoTemplate(s.GridTemplateColumns); err != nil {
		return s, err
	}
	if s.GridTemplateRows, err = scaleDemoTemplate(s.GridTemplateRows); err != nil {
		return s, err
	}
	return s, nil
}

func buildPanelTextures(ctx context.Context, placements []spatial.PanelPlacement) (map[string]*nt3d.Texture, error) {
	textures := make(map[string]*nt3d.Texture, len(placements))
	for _, pl := range placements {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		panelRGBA := renderPanelTextureFallback(pl.Slot, pl.TexturePixels)
		tex, err := nt3d.NewTexture(panelRGBA)
		if err != nil {
			return nil, fmt.Errorf("nt3d texture %s: %w", pl.Slot, err)
		}
		textures[pl.Slot] = tex
	}
	return textures, nil
}

func renderPanelTextureFallback(slot string, texSize image.Point) *image.RGBA {
	w := max(64, texSize.X)
	h := max(24, texSize.Y)

	titleText := panelTitle(slot)
	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayFlex
	rs.FlexDirection = ntlayout.FlexColumn
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.Border = ntlayout.EdgesAll(ntlayout.Px(2))
	rs.Padding = ntlayout.EdgesAll(ntlayout.Px(8))
	root := tree.NewNode(rs)

	hdrStyle := ntlayout.DefaultStyle()
	hdrStyle.FlexShrink = 0
	hdrNode := tree.NewLeaf(hdrStyle, func(_ ntlayout.Size[ntlayout.Option[float32]], _ ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
		return ntlayout.NewSize(float32(len(titleText)*7), 16)
	})
	tree.AppendChild(root, hdrNode)

	bodyStyle := ntlayout.DefaultStyle()
	bodyStyle.FlexGrow = 1
	bodyNode := tree.NewNode(bodyStyle)
	tree.AppendChild(root, bodyNode)

	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(float32(w)), ntlayout.Definite(float32(h))))
	round.ToGrid(tree, root, 1.0)

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := &image.Uniform{C: color.RGBA{R: 15, G: 23, B: 42, A: 255}}
	border := &image.Uniform{C: color.RGBA{R: 56, G: 189, B: 248, A: 255}}
	draw.Draw(dst, dst.Bounds(), bg, image.Point{}, draw.Src)
	draw.Draw(dst, image.Rect(0, 0, w, 2), border, image.Point{}, draw.Src)
	draw.Draw(dst, image.Rect(0, h-2, w, h), border, image.Point{}, draw.Src)
	draw.Draw(dst, image.Rect(0, 0, 2, h), border, image.Point{}, draw.Src)
	draw.Draw(dst, image.Rect(w-2, 0, w, h), border, image.Point{}, draw.Src)

	hdrLay := tree.AbsoluteLayout(hdrNode)
	hdrCB := hdrLay.ContentBox()
	hx := int(math.Round(float64(hdrLay.Location.X + hdrCB.Origin.X)))
	hy := int(math.Round(float64(hdrLay.Location.Y + hdrCB.Origin.Y)))
	d := &font.Drawer{
		Dst:  dst,
		Src:  &image.Uniform{C: color.RGBA{R: 226, G: 242, B: 255, A: 255}},
		Face: basicfont.Face7x13,
		Dot:  fixed.P(hx, hy+12),
	}
	d.DrawString(titleText)

	bodyLay := tree.AbsoluteLayout(bodyNode)
	bodyCB := bodyLay.ContentBox()
	bx0 := int(math.Round(float64(bodyLay.Location.X + bodyCB.Origin.X)))
	by0 := int(math.Round(float64(bodyLay.Location.Y + bodyCB.Origin.Y)))
	bx1 := int(math.Round(float64(bodyLay.Location.X + bodyCB.Origin.X + bodyCB.Size.Width)))
	by1 := int(math.Round(float64(bodyLay.Location.Y + bodyCB.Origin.Y + bodyCB.Size.Height)))
	paintSlotData(dst, slot, image.Rect(bx0, by0, bx1, by1).Intersect(image.Rect(2, 2, w-2, h-2)))
	return dst
}
