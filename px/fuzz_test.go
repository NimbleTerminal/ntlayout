// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package px_test

import (
	"context"
	"image"
	"image/color"
	"math"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/px"
)

// FuzzPxSolveAndRender fuzzes logical-to-device-pixel unit scaling, layout solving,
// DPR snapping, absolute overlays, border/background rasterization, clipping,
// and hit-testing.
func FuzzPxSolveAndRender(f *testing.F) {
	f.Add(uint16(320), uint16(180), float32(1.0), uint8(2), uint8(6))
	f.Add(uint16(240), uint16(120), float32(2.0), uint8(4), uint8(12))
	f.Add(uint16(8), uint16(8), float32(1.5), uint8(1), uint8(0))
	f.Add(uint16(64), uint16(48), float32(-1.0), uint8(3), uint8(5))
	f.Add(uint16(100), uint16(80), float32(math.NaN()), uint8(0), uint8(2))

	f.Fuzz(func(t *testing.T, rawW, rawH uint16, dpr float32, borderPx, padPx uint8) {
		w := float32(rawW%400 + 1)
		h := float32(rawH%300 + 1)
		// Allow <= 0 or NaN/Inf through to exercise px.Solve's DPR sanitization,
		// while capping positive finite DPR so test buffers stay bounded.
		if dpr > 3.0 {
			dpr = 2.0
		} else if dpr > 0 && dpr < 0.25 {
			dpr = 0.25
		}

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayGrid
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(1))
		rs.Gap = ntlayout.NewSize(ntlayout.Ch(float32(padPx%3)), ntlayout.Row(float32(padPx%2)))

		c1 := ntlayout.DefaultStyle()
		c1.Border = ntlayout.EdgesAll(ntlayout.Px(float32(borderPx % 8)))
		c1.Padding = ntlayout.EdgesAll(ntlayout.Px(float32(padPx % 8)))
		c1.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		n1 := tree.NewNode(c1)
		n2 := tree.NewNode(c1)

		badgeStyle := ntlayout.DefaultStyle()
		badgeStyle.Position = ntlayout.PositionAbsolute
		badgeStyle.Inset = ntlayout.EdgeDims{
			Top: ntlayout.Px(2), Right: ntlayout.Px(2),
			Bottom: ntlayout.Auto(), Left: ntlayout.Auto(),
		}
		badgeStyle.Size = ntlayout.NewSize(ntlayout.Meters(0.05), ntlayout.Px(10))
		badge := tree.NewNode(badgeStyle)

		root := tree.NewNode(rs, n1, n2, badge)

		err := px.ValidateAndScaleTree(tree, root, px.UnitPolicy{
			PxPerCh:    8,
			PxPerRow:   16,
			PxPerMeter: 300,
		})
		if err != nil {
			t.Fatalf("ValidateAndScaleTree: %v", err)
		}

		solved := px.Solve(tree, root, w, h, dpr)
		img, err := px.Render(context.Background(), solved, px.RenderOptions{
			Background: color.RGBA{R: 11, G: 15, B: 25, A: 255},
			Backgrounds: map[ntlayout.NodeID]color.Color{
				n1:    color.RGBA{R: 15, G: 23, B: 42, A: 255},
				badge: color.RGBA{R: 245, G: 158, B: 11, A: 255},
			},
			BorderColors: map[ntlayout.NodeID]color.Color{
				n1: color.RGBA{R: 56, G: 189, B: 248, A: 255},
				n2: color.RGBA{R: 74, G: 222, B: 128, A: 255},
			},
			Painters: map[ntlayout.NodeID]px.SlotPainter{
				n2: func(dst *image.RGBA, contentPx, clipPx image.Rectangle) {
					vis := contentPx.Intersect(clipPx)
					if !vis.Empty() {
						dst.SetRGBA(vis.Min.X, vis.Min.Y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
					}
				},
			},
		})
		if err != nil {
			t.Fatalf("px.Render: %v", err)
		}
		if img.Bounds().Dx() != solved.DeviceSize.X || img.Bounds().Dy() != solved.DeviceSize.Y {
			t.Fatalf("bounds %v != DeviceSize %v", img.Bounds(), solved.DeviceSize)
		}
		_ = solved.HitTest(w*0.5, h*0.5)
		_ = solved.HitTest(w-3, 3)
	})
}

// FuzzPxTypesetSlot fuzzes nttypeset-backed intrinsic/extrinsic leaf measurement,
// baseline alignment, cache invalidation, scrolling, and HiDPI glyph rasterization.
func FuzzPxTypesetSlot(f *testing.F) {
	f.Add("NimbleTerminal CSS Grid & Typeset", uint8(18), uint16(180), uint16(90), float32(1.0), int16(0), int16(0))
	f.Add("Wide CJK 漢字 and emoji 🚀✨ wrapping test", uint8(14), uint16(96), uint16(64), float32(2.0), int16(4), int16(8))
	f.Add("", uint8(0), uint16(32), uint16(24), float32(1.5), int16(-5), int16(0))
	f.Add("supercalifragilisticexpialidocious\nsecond line", uint8(22), uint16(40), uint16(40), float32(1.0), int16(0), int16(12))

	engine, err := px.NewDefaultEngine()
	if err != nil {
		f.Fatalf("NewDefaultEngine: %v", err)
	}
	ink := color.RGBA{R: 226, G: 232, B: 240, A: 255}

	f.Fuzz(func(t *testing.T, text string, rawFontSize uint8, rawW, rawH uint16, dpr float32, scrollX, scrollY int16) {
		if len(text) > 512 {
			text = text[:512]
		}
		fontSize := int(rawFontSize % 36)
		w := float32(rawW%220 + 8)
		h := float32(rawH%140 + 8)
		if math.IsNaN(float64(dpr)) || math.IsInf(float64(dpr), 0) || dpr < 0.5 || dpr > 2.0 {
			dpr = 1.0
		}

		slot := px.NewTypesetSlot(engine, px.ParagraphDocument(text, fontSize, ink))

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayFlex
		rs.AlignItems = ntlayout.AlignItemBaseline
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.Padding = ntlayout.EdgesAll(ntlayout.Px(2))

		ls := ntlayout.DefaultStyle()
		ls.FlexGrow = 1
		ls.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowScroll)
		leaf := tree.NewLeaf(ls, slot.Measure())
		tree.SetBaseline(leaf, slot.Baseline())
		root := tree.NewNode(rs, leaf)

		solved1 := px.Solve(tree, root, w, h, dpr)
		img, err := px.Render(context.Background(), solved1, px.RenderOptions{
			Background:   color.RGBA{R: 15, G: 23, B: 42, A: 255},
			TypesetSlots: map[ntlayout.NodeID]*px.TypesetSlot{leaf: slot},
			Scroll: map[ntlayout.NodeID]image.Point{
				leaf: {X: int(scrollX), Y: int(scrollY)},
			},
		})
		if err != nil {
			t.Fatalf("px.Render(TypesetSlot): %v", err)
		}
		if img.Bounds().Dx() != solved1.DeviceSize.X || img.Bounds().Dy() != solved1.DeviceSize.Y {
			t.Fatalf("bounds %v != DeviceSize %v", img.Bounds(), solved1.DeviceSize)
		}

		// Cache invalidation + re-solve must produce identical box geometry.
		slot.Invalidate()
		tree.MarkDirty(leaf)
		solved2 := px.Solve(tree, root, w, h, dpr)
		b1, ok1 := solved1.Box(leaf)
		b2, ok2 := solved2.Box(leaf)
		if ok1 != ok2 || b1.ContentPx != b2.ContentPx {
			t.Fatalf("TypesetSlot geometry changed after Invalidate: %+v vs %+v", b1.ContentPx, b2.ContentPx)
		}
	})
}
