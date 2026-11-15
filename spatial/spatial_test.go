// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spatial_test

import (
	"math"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spatial"
)

func TestPlaneProjection(t *testing.T) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(1))
	rootStyle.GridTemplateRows = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(1))
	root := tree.NewNode(rootStyle)

	slots := make(map[ntlayout.NodeID]string, 4)
	names := []string{"tl", "tr", "bl", "br"}
	for _, name := range names {
		id := tree.NewNode(ntlayout.DefaultStyle())
		tree.AppendChild(root, id)
		slots[id] = name
	}

	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(100)))

	plane := spatial.Plane{
		Center:         spatial.Vec3{X: 0, Y: 2, Z: 1},
		Right:          spatial.Vec3{X: 1, Y: 0, Z: 0},
		Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
		UnitsPerMeter:  100,
		PixelsPerMeter: 200,
	}

	panels := spatial.ProjectSlots(tree, root, plane, slots)
	if len(panels) != 4 {
		t.Fatalf("got %d panels, want 4", len(panels))
	}

	// Root is 2.0m x 1.0m centered at (0, 2, 1); each quadrant is 1.0m x 0.5m (200x100 px).
	wantCenters := map[string]spatial.Vec3{
		"tl": {X: -0.5, Y: 2, Z: 1.25},
		"tr": {X: +0.5, Y: 2, Z: 1.25},
		"bl": {X: -0.5, Y: 2, Z: 0.75},
		"br": {X: +0.5, Y: 2, Z: 0.75},
	}
	for _, p := range panels {
		wc := wantCenters[p.Slot]
		if p.Position.Sub(wc).Len() > 1e-5 {
			t.Errorf("slot %q pos = %+v, want %+v", p.Slot, p.Position, wc)
		}
		if math.Abs(float64(p.SizeMeters.Width-1.0)) > 1e-5 || math.Abs(float64(p.SizeMeters.Height-0.5)) > 1e-5 {
			t.Errorf("slot %q sizeMeters = %+v, want 1.0x0.5", p.Slot, p.SizeMeters)
		}
		if p.TexturePixels.X != 200 || p.TexturePixels.Y != 100 {
			t.Errorf("slot %q texturePixels = %+v, want 200x100", p.Slot, p.TexturePixels)
		}
		if det := p.Transform.Determinant3(); math.Abs(det-0.5) > 1e-5 {
			t.Errorf("slot %q Determinant3 = %v, want +0.5 (>0)", p.Slot, det)
		}
		// Transforming origin of unit quad should yield Position.
		if gotOrigin := p.Transform.Point(spatial.Vec3{}); gotOrigin.Sub(p.Position).Len() > 1e-5 {
			t.Errorf("slot %q Transform.Point(0) = %+v, want %+v", p.Slot, gotOrigin, p.Position)
		}
	}
}

func TestCylinderProjectionConcaveAndConvex(t *testing.T) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1),
	)
	root := tree.NewNode(rootStyle)
	slots := make(map[ntlayout.NodeID]string, 3)
	for _, name := range []string{"left", "mid", "right"} {
		id := tree.NewNode(ntlayout.DefaultStyle())
		tree.AppendChild(root, id)
		slots[id] = name
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(300), ntlayout.Definite(100)))

	for _, concave := range []bool{true, false} {
		cyl := spatial.Cylinder{
			Center:         spatial.Vec3{X: 0, Y: 0, Z: 1.5},
			Axis:           spatial.Vec3{X: 0, Y: 0, Z: 1},
			Forward:        spatial.Vec3{X: 0, Y: 1, Z: 0},
			Radius:         3.0,
			ArcRadians:     math.Pi * 0.5, // 90 deg
			UnitsPerMeter:  100,
			PixelsPerMeter: 128,
			Concave:        concave,
		}
		panels := spatial.ProjectSlots(tree, root, cyl, slots)
		if len(panels) != 3 {
			t.Fatalf("concave=%v: got %d panels, want 3", concave, len(panels))
		}
		for _, p := range panels {
			// Horizontal distance from Center (ignoring Z) must equal Radius = 3.0.
			dx := p.Position.X - cyl.Center.X
			dy := p.Position.Y - cyl.Center.Y
			dist := float32(math.Hypot(float64(dx), float64(dy)))
			if math.Abs(float64(dist-cyl.Radius)) > 1e-5 {
				t.Errorf("concave=%v slot=%q radial dist = %v, want %v", concave, p.Slot, dist, cyl.Radius)
			}
			// Normal check: Concave faces inward toward Center; Convex faces outward.
			toCenter := cyl.Center.Sub(spatial.Vec3{X: p.Position.X, Y: p.Position.Y, Z: cyl.Center.Z}).Normalize()
			dot := p.Normal.Dot(toCenter)
			if concave && math.Abs(float64(dot-1)) > 1e-5 {
				t.Errorf("concave slot=%q normal·toCenter = %v, want +1", p.Slot, dot)
			}
			if !concave && math.Abs(float64(dot+1)) > 1e-5 {
				t.Errorf("convex slot=%q normal·toCenter = %v, want -1", p.Slot, dot)
			}
			if det := p.Transform.Determinant3(); det <= 0 {
				t.Errorf("concave=%v slot=%q Determinant3 = %v, want > 0", concave, p.Slot, det)
			}
		}
		// Left has negative X, mid has X == 0, right has positive X.
		if !(panels[0].Position.X < -1e-3 && math.Abs(float64(panels[1].Position.X)) < 1e-5 && panels[2].Position.X > 1e-3) {
			t.Errorf("concave=%v unexpected X ordering: %v, %v, %v",
				concave, panels[0].Position.X, panels[1].Position.X, panels[2].Position.X)
		}
	}
}

func TestBillboardProjection(t *testing.T) {
	bb := spatial.Billboard{
		Origin:         spatial.Vec3{X: 1, Y: 2, Z: 1},
		CameraPos:      spatial.Vec3{X: 4, Y: -2, Z: 1},
		Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
		UnitsPerMeter:  100,
		PixelsPerMeter: 256,
	}
	p := bb.Project(1, "hud", ntlayout.Rect{Origin: ntlayout.Point{X: 0, Y: 0}, Size: ntlayout.NewSize[float32](100, 50)}, ntlayout.NewSize[float32](100, 50))
	wantNormal := bb.CameraPos.Sub(bb.Origin).Normalize()
	if p.Normal.Sub(wantNormal).Len() > 1e-5 {
		t.Fatalf("billboard normal = %+v, want %+v", p.Normal, wantNormal)
	}
	if det := p.Transform.Determinant3(); det <= 0 {
		t.Fatalf("billboard Determinant3 = %v, want > 0", det)
	}
}
