// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package round_test

import (
	"math"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

func TestToGridGapFreeTilingAndIdempotence(t *testing.T) {
	// Test dividing prime / non-divisible widths across 3, 5, and 7 1fr tracks,
	// even inside a parent with fractional padding/offset!
	for _, totalW := range []float32{80, 100, 101, 137.4, 255} {
		for _, numCols := range []int{3, 5, 7} {
			tree := ntlayout.NewTree()
			cols := make([]ntlayout.TrackSize, numCols)
			kids := make([]ntlayout.NodeID, numCols)
			for i := range numCols {
				cols[i] = ntlayout.TrackFr(1)
				cs := ntlayout.DefaultStyle()
				kids[i] = tree.NewNode(cs)
			}

			gridStyle := ntlayout.DefaultStyle()
			gridStyle.Display = ntlayout.DisplayGrid
			gridStyle.Size = ntlayout.NewSize(ntlayout.Length(totalW), ntlayout.Length(25))
			gridStyle.Padding = ntlayout.EdgesAll(ntlayout.Length(1.3))
			gridStyle.Border = ntlayout.EdgesAll(ntlayout.Length(1))
			gridStyle.GridTemplateColumns = ntlayout.NewGridTemplate(cols...)
			gridNode := tree.NewNode(gridStyle, kids...)

			wrapStyle := ntlayout.DefaultStyle()
			wrapStyle.Padding = ntlayout.EdgeDims{
				Left: ntlayout.Length(3.7),
				Top:  ntlayout.Length(2.4),
			}
			root := tree.NewNode(wrapStyle, gridNode)

			ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(300), ntlayout.Definite(100)))

			for _, step := range []float32{1, 0.5, 0.25, 1} {
				round.ToGrid(tree, root, step)

				gl := tree.Layout(gridNode)
				cb := gl.ContentBox()
				var sumW float32
				prevRight := cb.Origin.X - gl.Location.X
				for i, cid := range kids {
					cl := tree.Layout(cid)
					if math.Abs(float64(cl.Location.X-prevRight)) > 1e-5 {
						t.Fatalf("totalW=%v cols=%d step=%v child %d X=%v != prevRight=%v (gap/overlap!)",
							totalW, numCols, step, i, cl.Location.X, prevRight)
					}
					prevRight = cl.Location.X + cl.Size.Width
					sumW += cl.Size.Width
				}
				if math.Abs(float64(sumW-cb.Size.Width)) > 1e-4 {
					t.Fatalf("totalW=%v cols=%d step=%v sumW=%v != parent ContentBox.Width=%v",
						totalW, numCols, step, sumW, cb.Size.Width)
				}
			}

			// Verify Unrounded was never mutated by ToGrid:
			round.ToGrid(tree, root, 0)
			if tree.Layout(kids[0]) != tree.UnroundedLayout(kids[0]) {
				t.Fatalf("step=0 did not restore exact Unrounded geometry")
			}
		}
	}
}
