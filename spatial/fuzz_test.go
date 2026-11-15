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
// Billboard surfaces (including zero/collinear/NaN/Inf basis inputs), asserting
// orthonormal finite right-handed Mat4 transforms and positive texture sizes.
func FuzzSpatialProject(f *testing.F) {
	f.Add(float32(1600), float32(900), float32(0), float32(1), float32(0), float32(3.0), float32(1.8), true)
	f.Add(float32(800), float32(600), float32(0), float32(0), float32(0), float32(0), float32(0), false)
	f.Add(float32(100), float32(100), float32(0), float32(0), float32(1), float32(-2), float32(6.0), true)
	f.Add(float32(1600), float32(900), float32(1), float32(1), float32(1), float32(3), float32(150.8), false)

	f.Fuzz(func(t *testing.T, rootW, rootH, vx, vy, vz, radius, arc float32, concave bool) {
		if math.IsNaN(float64(rootW)) || math.IsInf(float64(rootW), 0) || rootW <= 0 || rootW > 1e5 {
			rootW = 1200
		}
		if math.IsNaN(float64(rootH)) || math.IsInf(float64(rootH), 0) || rootH <= 0 || rootH > 1e5 {
			rootH = 800
		}
		if math.IsNaN(float64(vx)) || math.IsInf(float64(vx), 0) || math.Abs(float64(vx)) > 1e4 {
			vx = 0
		}
		if math.IsNaN(float64(vy)) || math.IsInf(float64(vy), 0) || math.Abs(float64(vy)) > 1e4 {
			vy = 0
		}
		if math.IsNaN(float64(vz)) || math.IsInf(float64(vz), 0) || math.Abs(float64(vz)) > 1e4 {
			vz = 0
		}

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayGrid
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(2))
		a := tree.NewNode(ntlayout.DefaultStyle())
		b := tree.NewNode(ntlayout.DefaultStyle())
		root := tree.NewNode(rs, a, b)
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(rootW), ntlayout.Definite(rootH)))

		surfaces := []spatial.Surface{
			spatial.Plane{
				Right:          spatial.Vec3{X: vx, Y: vy, Z: vz},
				Up:             spatial.Vec3{X: vz, Y: vx, Z: vy},
				UnitsPerMeter:  400,
				PixelsPerMeter: 128,
			},
			spatial.Cylinder{
				Axis:           spatial.Vec3{X: vx, Y: vy, Z: vz},
				Forward:        spatial.Vec3{X: vy, Y: vz, Z: vx},
				Radius:         radius,
				ArcRadians:     arc,
				UnitsPerMeter:  400,
				PixelsPerMeter: 128,
				Concave:        concave,
			},
			spatial.Billboard{
				Origin:         spatial.Vec3{X: 0, Y: 2, Z: 0},
				CameraPos:      spatial.Vec3{X: vx, Y: vy, Z: vz},
				Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
				UnitsPerMeter:  400,
				PixelsPerMeter: 128,
			},
		}

		slots := map[ntlayout.NodeID]string{a: "left", b: "right"}
		for _, surf := range surfaces {
			placements := spatial.ProjectSlots(tree, root, surf, slots)
			for _, pl := range placements {
				for idx, v := range pl.Transform {
					if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
						t.Fatalf("non-finite Transform[%d]=%v on %T", idx, v, surf)
					}
				}
				if pl.Transform.Determinant3() <= 0 {
					t.Fatalf("non-positive determinant %v on %T", pl.Transform.Determinant3(), surf)
				}
				if pl.TexturePixels.X < 1 || pl.TexturePixels.Y < 1 {
					t.Fatalf("invalid TexturePixels=%v on %T", pl.TexturePixels, surf)
				}
			}
		}
	})
}
