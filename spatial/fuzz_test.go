// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spatial_test

import (
	"math"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spatial"
)

// FuzzSpatialProject fuzzes 2D-to-3D projection across Plane, Cylinder, and
// Billboard surfaces (including zero, collinear, subnormal, huge, NaN, and Inf
// vectors, scales, radii, and arcs), asserting orthonormal finite right-handed
// Mat4 transforms and bounded positive texture dimensions.
func FuzzSpatialProject(f *testing.F) {
	f.Add(float32(1600), float32(900), float32(0), float32(1), float32(0), float32(3.0), float32(1.8), float32(400), float32(128), true)
	f.Add(float32(800), float32(600), float32(0), float32(0), float32(0), float32(0), float32(0), float32(0), float32(-10), false)
	f.Add(float32(100), float32(100), float32(0), float32(0), float32(1), float32(-2), float32(6.0), float32(100), float32(256), true)
	f.Add(float32(1600), float32(900), float32(1), float32(1), float32(1), float32(3), float32(150.8), float32(1e-30), float32(1e20), false)
	f.Add(float32(1200), float32(800), float32(1e25), float32(-1e25), float32(float32(math.NaN())), float32(float32(math.Inf(1))), float32(-3.14), float32(float32(math.NaN())), float32(float32(math.Inf(1))), true)

	f.Fuzz(func(t *testing.T, rootW, rootH, vx, vy, vz, radius, arc, upm, ppm float32, concave bool) {
		if math.IsNaN(float64(rootW)) || math.IsInf(float64(rootW), 0) || rootW <= 0 || rootW > 1e5 {
			rootW = 1200
		}
		if math.IsNaN(float64(rootH)) || math.IsInf(float64(rootH), 0) || rootH <= 0 || rootH > 1e5 {
			rootH = 800
		}

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayGrid
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(2))
		a := tree.NewNode(ntlayout.DefaultStyle())
		b := tree.NewNode(ntlayout.DefaultStyle())
		hiddenStyle := ntlayout.DefaultStyle()
		hiddenStyle.Display = ntlayout.DisplayNone
		hidden := tree.NewNode(hiddenStyle)
		root := tree.NewNode(rs, a, b, hidden)
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(rootW), ntlayout.Definite(rootH)))

		surfaces := []spatial.Surface{
			spatial.Plane{
				Center:         spatial.Vec3{X: vx, Y: vy, Z: vz},
				Right:          spatial.Vec3{X: vx, Y: vy, Z: vz},
				Up:             spatial.Vec3{X: vz, Y: vx, Z: vy},
				UnitsPerMeter:  upm,
				PixelsPerMeter: ppm,
			},
			spatial.Cylinder{
				Center:         spatial.Vec3{X: vx, Y: vy, Z: vz},
				Axis:           spatial.Vec3{X: vx, Y: vy, Z: vz},
				Forward:        spatial.Vec3{X: vy, Y: vz, Z: vx},
				Radius:         radius,
				ArcRadians:     arc,
				UnitsPerMeter:  upm,
				PixelsPerMeter: ppm,
				Concave:        concave,
			},
			spatial.Billboard{
				Origin:         spatial.Vec3{X: 0, Y: 2, Z: 0},
				CameraPos:      spatial.Vec3{X: vx, Y: vy, Z: vz},
				Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
				UnitsPerMeter:  upm,
				PixelsPerMeter: ppm,
			},
		}

		slots := map[ntlayout.NodeID]string{a: "left", b: "right", hidden: "hidden"}
		for _, surf := range surfaces {
			placements := spatial.ProjectSlots(tree, root, surf, slots)
			if len(placements) != 2 {
				t.Fatalf("got %d placements (expected DisplayNone filtered out), want 2", len(placements))
			}
			// ProjectSlots with nil map projects all visible leaves in deterministic order.
			leafPlacements := spatial.ProjectSlots(tree, root, surf, nil)
			if len(leafPlacements) != 2 {
				t.Fatalf("got %d leaf placements, want 2", len(leafPlacements))
			}

			for _, pl := range placements {
				for idx, v := range pl.Transform {
					if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
						t.Fatalf("non-finite Transform[%d]=%v on %T", idx, v, surf)
					}
				}
				assertUnitOrthonormalFrame(t, surf, pl.Right, pl.Up, pl.Normal)
				if math.IsNaN(float64(pl.SizeMeters.Width)) || math.IsInf(float64(pl.SizeMeters.Width), 0) || pl.SizeMeters.Width < 0 ||
					math.IsNaN(float64(pl.SizeMeters.Height)) || math.IsInf(float64(pl.SizeMeters.Height), 0) || pl.SizeMeters.Height < 0 {
					t.Fatalf("invalid SizeMeters=%+v on %T", pl.SizeMeters, surf)
				}
				if pl.Transform.Determinant3() <= 0 {
					t.Fatalf("non-positive determinant %v on %T", pl.Transform.Determinant3(), surf)
				}
				if pl.TexturePixels.X < 1 || pl.TexturePixels.Y < 1 {
					t.Fatalf("invalid TexturePixels=%v on %T", pl.TexturePixels, surf)
				}
				// Transforming local origin (0,0,0) must land on Position.
				if p0 := pl.Transform.Point(spatial.Vec3{}); p0.Sub(pl.Position).Len() > 1e-3*max(1, pl.Position.Len()) {
					t.Fatalf("Transform.Point(0)=%+v != Position=%+v on %T", p0, pl.Position, surf)
				}
			}
		}
	})
}

func assertUnitOrthonormalFrame(t *testing.T, surf spatial.Surface, r, u, n spatial.Vec3) {
	t.Helper()
	for _, axis := range []spatial.Vec3{r, u, n} {
		l := axis.Len()
		if math.IsNaN(float64(l)) || math.Abs(float64(l-1)) > 1e-3 {
			t.Fatalf("non-unit basis vector %+v (len=%v) on %T", axis, l, surf)
		}
	}
	if math.Abs(float64(r.Dot(u))) > 1e-3 || math.Abs(float64(u.Dot(n))) > 1e-3 || math.Abs(float64(r.Dot(n))) > 1e-3 {
		t.Fatalf("non-orthogonal basis r=%+v u=%+v n=%+v on %T", r, u, n, surf)
	}
	if r.Cross(u).Dot(n) < 0.999 {
		t.Fatalf("non-right-handed basis r=%+v u=%+v n=%+v on %T", r, u, n, surf)
	}
}
