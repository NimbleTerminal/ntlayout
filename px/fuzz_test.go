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

// FuzzPxSolveAndRender fuzzes logical-to-device-pixel layout solving, DPR
// snapping, border/background rasterization, clipping, and hit-testing.
func FuzzPxSolveAndRender(f *testing.F) {
	f.Add(uint16(320), uint16(180), float32(1.0), uint8(2), uint8(6))
	f.Add(uint16(240), uint16(120), float32(2.0), uint8(4), uint8(12))
	f.Add(uint16(8), uint16(8), float32(1.5), uint8(1), uint8(0))

	f.Fuzz(func(t *testing.T, rawW, rawH uint16, dpr float32, borderPx, padPx uint8) {
		w := float32(rawW%400 + 1)
		h := float32(rawH%300 + 1)
		if dpr <= 0.25 || dpr > 3.0 {
			dpr = 1.0
		}

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayGrid
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(1))
		rs.Gap = ntlayout.NewSize(ntlayout.Px(float32(padPx%10)), ntlayout.Px(float32(padPx%10)))

		c1 := ntlayout.DefaultStyle()
		c1.Border = ntlayout.EdgesAll(ntlayout.Px(float32(borderPx % 8)))
		c1.Padding = ntlayout.EdgesAll(ntlayout.Px(float32(padPx % 8)))
		c1.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		n1 := tree.NewNode(c1)
		n2 := tree.NewNode(c1)
		root := tree.NewNode(rs, n1, n2)

		solved := px.Solve(tree, root, w, h, dpr)
		img, err := px.Render(context.Background(), solved, px.RenderOptions{
			Background: color.RGBA{R: 11, G: 15, B: 25, A: 255},
			Backgrounds: map[ntlayout.NodeID]color.Color{
				n1: color.RGBA{R: 15, G: 23, B: 42, A: 255},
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
	})
}
