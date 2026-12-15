// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spatial_test

import (
	"fmt"
	"math"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spatial"
)

var benchSink any

func buildSpatialWall64() (*ntlayout.ArenaTree, ntlayout.NodeID, map[ntlayout.NodeID]string) {
	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayGrid
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.GridTemplateColumns = ntlayout.GridTemplate{
		Tracks: []ntlayout.TrackDef{ntlayout.Repeat(8, ntlayout.TrackFr(1))},
	}
	rs.GridTemplateRows = ntlayout.GridTemplate{
		Tracks: []ntlayout.TrackDef{ntlayout.Repeat(8, ntlayout.TrackFr(1))},
	}
	rs.Gap = ntlayout.NewSize(ntlayout.Length(8), ntlayout.Length(8))

	slots := make(map[ntlayout.NodeID]string, 64)
	kids := make([]ntlayout.NodeID, 64)
	for i := range 64 {
		id := tree.NewNode(ntlayout.DefaultStyle())
		kids[i] = id
		slots[id] = fmt.Sprintf("screen-%02d", i)
	}
	root := tree.NewNode(rs, kids...)
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(1920), ntlayout.Definite(1080)))
	return tree, root, slots
}

func BenchmarkProjectSlots(b *testing.B) {
	tree, root, slots := buildSpatialWall64()

	cases := []struct {
		name    string
		surface spatial.Surface
	}{
		{
			name: "Plane",
			surface: spatial.Plane{
				Center:         spatial.Vec3{X: 0, Y: 3, Z: 1.6},
				Right:          spatial.Vec3{X: 1, Y: 0, Z: 0},
				Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
				UnitsPerMeter:  400,
				PixelsPerMeter: 256,
			},
		},
		{
			name: "Cylinder",
			surface: spatial.Cylinder{
				Center:         spatial.Vec3{X: 0, Y: 0, Z: 1.6},
				Axis:           spatial.Vec3{X: 0, Y: 0, Z: 1},
				Forward:        spatial.Vec3{X: 0, Y: 1, Z: 0},
				Radius:         3.2,
				ArcRadians:     math.Pi * 0.65,
				UnitsPerMeter:  400,
				PixelsPerMeter: 256,
				Concave:        true,
			},
		},
		{
			name: "Billboard",
			surface: spatial.Billboard{
				Origin:         spatial.Vec3{X: 0, Y: 3, Z: 1.8},
				CameraPos:      spatial.Vec3{X: 1.2, Y: -1.5, Z: 1.6},
				Up:             spatial.Vec3{X: 0, Y: 0, Z: 1},
				UnitsPerMeter:  400,
				PixelsPerMeter: 256,
			},
		},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			var placements []spatial.PanelPlacement
			b.ReportAllocs()
			for b.Loop() {
				placements = spatial.ProjectSlots(tree, root, tc.surface, slots)
			}
			b.ReportMetric(float64(len(placements)), "panels/op")
			benchSink = placements
		})
	}
}
