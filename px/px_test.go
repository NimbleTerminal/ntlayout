// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package px_test

import (
	"context"
	"errors"
	"image/color"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/px"
	"nimbleterminal.dev/ntlayout/spec"
)

func TestUnitPolicyRejectsChUnlessConfigured(t *testing.T) {
	doc, err := spec.ParseJSON([]byte(`{
		"ntlayout": "1",
		"root": {
			"display": "flex",
			"width": "40ch",
			"height": "10row"
		}
	}`))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		t.Fatalf("BuildTree: %v", err)
	}
	if err := px.ValidateAndScaleTree(tree, root, px.DefaultUnitPolicy()); err == nil {
		t.Fatal("expected *ntlayout.UnitError for unconfigured ch in px")
	} else {
		var uerr *ntlayout.UnitError
		if !errors.As(err, &uerr) || uerr.Unit != "ch" {
			t.Fatalf("got %T (%v), want *ntlayout.UnitError(ch)", err, err)
		}
	}

	if err := px.ValidateAndScaleTree(tree, root, px.UnitPolicy{PxPerCh: 8, PxPerRow: 16}); err != nil {
		t.Fatalf("ValidateAndScaleTree with scale: %v", err)
	}
	solved := px.Solve(tree, root, 640, 480, 1)
	b, _ := solved.Box(root)
	if b.OuterPx.Dx() != 320 || b.OuterPx.Dy() != 160 {
		t.Fatalf("scaled OuterPx = %v, want 320x160", b.OuterPx)
	}

	// Verify ch/row unit conversion persists across EvaluateBreakpoints and live $var updates in px:
	varTree, varRoot, _, err := spec.LoadTreeJSON([]byte(`{
		"ntlayout": "1",
		"vars": { "$pad": "2ch" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"padding": "1row $pad"
		}
	}`))
	if err != nil {
		t.Fatalf("LoadTreeJSON(varTree): %v", err)
	}
	if err := px.ValidateAndScaleTree(varTree, varRoot, px.UnitPolicy{PxPerCh: 8, PxPerRow: 16}); err != nil {
		t.Fatalf("ValidateAndScaleTree(varTree): %v", err)
	}
	if err := spec.EvaluateBreakpoints(varTree, varRoot, ntlayout.NewSize[float32](200, 100)); err != nil {
		t.Fatalf("EvaluateBreakpoints initial: %v", err)
	}
	s1 := px.Solve(varTree, varRoot, 200, 100, 1)
	rb1, _ := s1.Box(varRoot)
	if rb1.ContentPx.Min.X != 16 || rb1.ContentPx.Dx() != 168 || rb1.ContentPx.Min.Y != 16 || rb1.ContentPx.Dy() != 68 {
		t.Fatalf("px ContentPx after EvaluateBreakpoints = %v, want (16,16)-(184,84)", rb1.ContentPx)
	}
	varTree.SetVar("$pad", "3ch")
	if err := spec.EvaluateBreakpoints(varTree, varRoot, ntlayout.NewSize[float32](200, 100)); err != nil {
		t.Fatalf("EvaluateBreakpoints($pad=3ch): %v", err)
	}
	s2 := px.Solve(varTree, varRoot, 200, 100, 1)
	rb2, _ := s2.Box(varRoot)
	if rb2.ContentPx.Min.X != 24 || rb2.ContentPx.Dx() != 152 || rb2.ContentPx.Min.Y != 16 || rb2.ContentPx.Dy() != 68 {
		t.Fatalf("px ContentPx after $pad=3ch = %v, want (24,16)-(176,84)", rb2.ContentPx)
	}
}

func TestDPRSnappingZeroSeams(t *testing.T) {
	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayGrid
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1),
	)
	root := tree.NewNode(rs)
	c0 := tree.NewNode(ntlayout.DefaultStyle())
	c1 := tree.NewNode(ntlayout.DefaultStyle())
	c2 := tree.NewNode(ntlayout.DefaultStyle())
	tree.AppendChild(root, c0)
	tree.AppendChild(root, c1)
	tree.AppendChild(root, c2)

	// 101 logical px at DPR=2 -> 202 physical device pixels across 3 columns with zero gaps/overlaps!
	solved := px.Solve(tree, root, 101, 50, 2.0)
	if solved.DeviceSize.X != 202 || solved.DeviceSize.Y != 100 {
		t.Fatalf("DeviceSize = %v, want 202x100", solved.DeviceSize)
	}
	b0, _ := solved.Box(c0)
	b1, _ := solved.Box(c1)
	b2, _ := solved.Box(c2)
	if b0.OuterPx.Min.X != 0 || b0.OuterPx.Max.X != b1.OuterPx.Min.X || b1.OuterPx.Max.X != b2.OuterPx.Min.X || b2.OuterPx.Max.X != 202 {
		t.Fatalf("expected seamless device-pixel tiling across 202px, got %v, %v, %v", b0.OuterPx, b1.OuterPx, b2.OuterPx)
	}
}

func TestTypesetSlotMeasureRenderAndHitTest(t *testing.T) {
	eng, err := px.NewDefaultEngine()
	if err != nil {
		t.Fatalf("NewDefaultEngine: %v", err)
	}
	ink := color.RGBA{R: 240, G: 248, B: 255, A: 255}
	doc := px.ParagraphDocument(
		"NimbleTerminal ntlayout composes multi-line HarfBuzz shaped paragraphs cleanly inside CSS Grid and Flexbox boxes.",
		24,
		ink,
	)
	ts := px.NewTypesetSlot(eng, doc)
	mf := ts.Measure()

	minSz := mf(
		ntlayout.NewSize(ntlayout.None[float32](), ntlayout.None[float32]()),
		ntlayout.NewSize(ntlayout.AvailMin(), ntlayout.AvailMax()),
	)
	maxSz := mf(
		ntlayout.NewSize(ntlayout.None[float32](), ntlayout.None[float32]()),
		ntlayout.NewSize(ntlayout.AvailMax(), ntlayout.AvailMax()),
	)
	if !(minSz.Width > 0 && maxSz.Width > minSz.Width && minSz.Height > maxSz.Height) {
		t.Fatalf("unexpected intrinsic text sizes: minContent=%+v maxContent=%+v", minSz, maxSz)
	}

	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayFlex
	rs.FlexDirection = ntlayout.FlexColumn
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.Padding = ntlayout.EdgesAll(ntlayout.Px(12))
	root := tree.NewNode(rs)

	cardStyle := ntlayout.DefaultStyle()
	cardStyle.Border = ntlayout.EdgesAll(ntlayout.Px(2))
	cardStyle.Padding = ntlayout.EdgesAll(ntlayout.Px(8))
	card := tree.NewLeaf(cardStyle, ts.Measure())
	tree.SetBaseline(card, ts.Baseline())
	tree.AppendChild(root, card)

	solved := px.Solve(tree, root, 320, 240, 2.0)
	hits := solved.HitTest(30, 30)
	if len(hits) == 0 || hits[0] != card {
		t.Fatalf("HitTest(30,30) = %v, want innermost card %d", hits, card)
	}

	bg := color.RGBA{R: 12, G: 18, B: 30, A: 255}
	borderCol := color.RGBA{R: 56, G: 189, B: 248, A: 255}
	img, err := px.Render(context.Background(), solved, px.RenderOptions{
		Background: bg,
		BorderColors: map[ntlayout.NodeID]color.Color{
			card: borderCol,
		},
		TypesetSlots: map[ntlayout.NodeID]*px.TypesetSlot{
			card: ts,
		},
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 480 {
		t.Fatalf("rendered bounds = %v, want 640x480", img.Bounds())
	}

	cardBox, _ := solved.Box(card)
	// Verify border pixel at top-left of card OuterPx.
	gotBorder := img.RGBAAt(cardBox.OuterPx.Min.X, cardBox.OuterPx.Min.Y)
	if gotBorder != borderCol {
		t.Fatalf("border pixel = %+v, want %+v", gotBorder, borderCol)
	}

	// Verify rendered glyph ink inside ContentPx differs from uniform palette background!
	nonBgPixels := 0
	firstPx := img.RGBAAt(cardBox.ContentPx.Min.X, cardBox.ContentPx.Min.Y)
	for y := cardBox.ContentPx.Min.Y; y < cardBox.ContentPx.Max.Y; y++ {
		for x := cardBox.ContentPx.Min.X; x < cardBox.ContentPx.Max.X; x++ {
			if img.RGBAAt(x, y) != firstPx {
				nonBgPixels++
			}
		}
	}
	if nonBgPixels < 100 {
		t.Fatalf("expected rasterized glyphs inside ContentPx (%v), found only %d varied pixels", cardBox.ContentPx, nonBgPixels)
	}
}
