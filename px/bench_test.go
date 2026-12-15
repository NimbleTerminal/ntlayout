// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package px_test

import (
	"context"
	"image"
	"image/color"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/px"
)

var benchSink any

func buildPxGrid16() (*ntlayout.ArenaTree, ntlayout.NodeID, map[ntlayout.NodeID]color.Color, map[ntlayout.NodeID]color.Color, map[ntlayout.NodeID]px.SlotPainter) {
	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayGrid
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackPx(220), ntlayout.TrackFr(2), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)
	rs.GridTemplateRows = ntlayout.NewGridTemplate(
		ntlayout.TrackPx(40), ntlayout.TrackFr(2), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)
	rs.Gap = ntlayout.NewSize(ntlayout.Px(8), ntlayout.Px(8))
	rs.Padding = ntlayout.EdgesAll(ntlayout.Px(8))

	bgs := make(map[ntlayout.NodeID]color.Color, 16)
	borders := make(map[ntlayout.NodeID]color.Color, 16)
	painters := make(map[ntlayout.NodeID]px.SlotPainter, 16)
	kids := make([]ntlayout.NodeID, 16)

	for i := range 16 {
		cs := ntlayout.DefaultStyle()
		cs.Border = ntlayout.EdgesAll(ntlayout.Px(1))
		cs.Padding = ntlayout.EdgesAll(ntlayout.Px(6))
		cs.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		id := tree.NewNode(cs)
		kids[i] = id
		bgs[id] = color.RGBA{R: 15, G: 23, B: 42, A: 255}
		borders[id] = color.RGBA{R: 56, G: 189, B: 248, A: 255}
		painters[id] = func(dst *image.RGBA, _, clipPx image.Rectangle) {
			if !clipPx.Empty() {
				dst.SetRGBA(clipPx.Min.X, clipPx.Min.Y, color.RGBA{R: 74, G: 222, B: 128, A: 255})
			}
		}
	}
	root := tree.NewNode(rs, kids...)
	return tree, root, bgs, borders, painters
}

func BenchmarkPxSolve(b *testing.B) {
	tree, root, _, _, _ := buildPxGrid16()
	var solved px.Solved
	b.ReportAllocs()
	for b.Loop() {
		tree.MarkDirty(root)
		solved = px.Solve(tree, root, 1280, 720, 2.0)
	}
	benchSink = solved
}

func BenchmarkPxRenderBoxes(b *testing.B) {
	tree, root, bgs, borders, painters := buildPxGrid16()
	solved := px.Solve(tree, root, 640, 360, 2.0)
	opts := px.RenderOptions{
		Background:   color.RGBA{R: 11, G: 15, B: 25, A: 255},
		Backgrounds:  bgs,
		BorderColors: borders,
		Painters:     painters,
	}
	ctx := context.Background()
	var img *image.RGBA
	b.ReportAllocs()
	for b.Loop() {
		var err error
		img, err = px.Render(ctx, solved, opts)
		if err != nil {
			b.Fatal(err)
		}
	}
	benchSink = img
}

func BenchmarkTypesetSlotWarmMeasureAndRaster(b *testing.B) {
	engine, err := px.NewDefaultEngine()
	if err != nil {
		b.Fatal(err)
	}
	doc := px.ParagraphDocument(
		"ntlayout solves W3C CSS Grid Level 1 and Flexbox Level 1 layouts in pure Go and snaps cumulatively onto HiDPI device pixels.",
		16,
		color.RGBA{R: 226, G: 232, B: 240, A: 255},
	)
	slot := px.NewTypesetSlot(engine, doc)

	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayFlex
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.Padding = ntlayout.EdgesAll(ntlayout.Px(8))

	ls := ntlayout.DefaultStyle()
	ls.FlexGrow = 1
	leaf := tree.NewLeaf(ls, slot.Measure())
	tree.SetBaseline(leaf, slot.Baseline())
	root := tree.NewNode(rs, leaf)

	ctx := context.Background()
	opts := px.RenderOptions{
		Background:   color.RGBA{R: 15, G: 23, B: 42, A: 255},
		TypesetSlots: map[ntlayout.NodeID]*px.TypesetSlot{leaf: slot},
	}
	// Prime layout cache before timing.
	solved := px.Solve(tree, root, 240, 96, 1.5)
	if _, err := px.Render(ctx, solved, opts); err != nil {
		b.Fatal(err)
	}

	var img *image.RGBA
	b.ReportAllocs()
	for b.Loop() {
		solved = px.Solve(tree, root, 240, 96, 1.5)
		img, err = px.Render(ctx, solved, opts)
		if err != nil {
			b.Fatal(err)
		}
	}
	benchSink = img
}

func BenchmarkTypesetSlotColdMeasure(b *testing.B) {
	engine, err := px.NewDefaultEngine()
	if err != nil {
		b.Fatal(err)
	}
	doc := px.ParagraphDocument(
		"ntlayout solves W3C CSS Grid Level 1 and Flexbox Level 1 layouts in pure Go and snaps cumulatively onto HiDPI device pixels.",
		16,
		color.RGBA{R: 226, G: 232, B: 240, A: 255},
	)
	slot := px.NewTypesetSlot(engine, doc)

	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayFlex
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	ls := ntlayout.DefaultStyle()
	ls.FlexGrow = 1
	leaf := tree.NewLeaf(ls, slot.Measure())
	root := tree.NewNode(rs, leaf)

	var solved px.Solved
	b.ReportAllocs()
	for b.Loop() {
		slot.Invalidate()
		tree.MarkDirty(leaf)
		solved = px.Solve(tree, root, 240, 96, 1.0)
	}
	benchSink = solved
}
