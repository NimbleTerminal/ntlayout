// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package round_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

// FuzzRoundToGrid fuzzes cumulative discrete grid snapping across nested 2D
// CSS Grid, Flexbox (row and column), Block, and PositionAbsolute trees with
// fractional track splits, HiDPI DPR steps, zero/negative/non-finite steps,
// repeated idempotent re-snapping without drift, and zero-seam sibling abutment.
func FuzzRoundToGrid(f *testing.F) {
	f.Add(uint64(1), float32(100), float32(31), float32(1.0))
	f.Add(uint64(2), float32(137.5), float32(49.25), float32(0.5))
	f.Add(uint64(3), float32(80), float32(24), float32(0))
	f.Add(uint64(4), float32(80), float32(24), float32(-1))
	f.Add(uint64(43), float32(90), float32(57), float32(1.0))
	f.Add(uint64(77), float32(121.3), float32(37.7), float32(1.0/3.0))

	f.Fuzz(func(t *testing.T, seed uint64, vpW, vpH, step float32) {
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		tree := ntlayout.NewTree()

		rootStyle := ntlayout.DefaultStyle()
		rootStyle.Display = ntlayout.DisplayFlex
		rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rootStyle.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))

		nCols := rng.IntN(5) + 2
		cols := make([]ntlayout.NodeID, nCols)
		var colStacks [][]ntlayout.NodeID
		for i := range nCols {
			cs := ntlayout.DefaultStyle()
			cs.FlexGrow = float32(rng.IntN(5) + 1)
			cs.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))
			cs.Padding = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))

			switch i % 3 {
			case 0:
				// Nested vertical Flex column with abutting stacked children (zero gap)
				cs.Display = ntlayout.DisplayFlex
				cs.FlexDirection = ntlayout.FlexColumn
				nRows := rng.IntN(4) + 2
				stack := make([]ntlayout.NodeID, nRows)
				for r := range nRows {
					rs := ntlayout.DefaultStyle()
					rs.FlexGrow = float32(rng.IntN(4) + 1)
					rs.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))
					stack[r] = tree.NewNode(rs)
				}
				cols[i] = tree.NewNode(cs, stack...)
				colStacks = append(colStacks, stack)
			case 1:
				// Nested 2x2 fractional CSS Grid
				cs.Display = ntlayout.DisplayGrid
				cs.GridTemplateColumns = ntlayout.NewGridTemplate(
					ntlayout.TrackFr(float32(rng.IntN(3)+1)),
					ntlayout.TrackFr(float32(rng.IntN(3)+1)),
				)
				cs.GridTemplateRows = ntlayout.NewGridTemplate(
					ntlayout.TrackFr(1),
					ntlayout.TrackFr(2),
				)
				var cells [4]ntlayout.NodeID
				for c := range 4 {
					cells[c] = tree.NewNode(ntlayout.DefaultStyle())
				}
				cols[i] = tree.NewNode(cs, cells[:]...)
			default:
				// Block container with an out-of-flow absolute overlay child
				absStyle := ntlayout.DefaultStyle()
				absStyle.Position = ntlayout.PositionAbsolute
				absStyle.Inset = ntlayout.EdgeDims{
					Top:    ntlayout.Percent(15),
					Right:  ntlayout.Percent(10),
					Bottom: ntlayout.Percent(20),
					Left:   ntlayout.Percent(10),
				}
				cols[i] = tree.NewNode(cs, tree.NewNode(absStyle))
			}
		}
		root := tree.NewNode(rootStyle, cols...)

		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(vpW), ntlayout.Definite(vpH)))
		round.ToGrid(tree, root, step)

		for i := range tree.Len() {
			assertFiniteRoundedLayout(t, i, tree.Layout(ntlayout.NodeID(i)))
		}

		// Idempotence: snapping to 0.5, 0.25, 0 (reset), and back to step must match
		// snapping directly to step bit-for-bit without cumulative drift.
		snap1 := make([]ntlayout.Layout, tree.Len())
		for i := range tree.Len() {
			snap1[i] = tree.Layout(ntlayout.NodeID(i))
		}
		round.ToGrid(tree, root, 0.5)
		round.ToGrid(tree, root, 0.25)
		round.ToGrid(tree, root, 0)
		round.ToGrid(tree, root, step)
		for i := range tree.Len() {
			if got := tree.Layout(ntlayout.NodeID(i)); got != snap1[i] {
				t.Fatalf("ToGrid drift at node %d: got %+v, want %+v", i, got, snap1[i])
			}
		}

		// Zero-seam invariant on both horizontal and vertical axes for step=1 on valid viewports.
		if step == 1 && vpW >= 24 && vpW <= 2000 && vpH >= 16 && vpH <= 2000 {
			for i := 1; i < len(cols); i++ {
				prev := tree.Layout(cols[i-1])
				curr := tree.Layout(cols[i])
				prevRight := prev.Location.X + prev.Size.Width
				if math.Abs(float64(curr.Location.X-prevRight)) > 1e-4 {
					t.Fatalf("horizontal seam between col %d (right=%v) and %d (left=%v)", i-1, prevRight, i, curr.Location.X)
				}
			}
			for sIdx, stack := range colStacks {
				for r := 1; r < len(stack); r++ {
					prev := tree.Layout(stack[r-1])
					curr := tree.Layout(stack[r])
					prevBottom := prev.Location.Y + prev.Size.Height
					if math.Abs(float64(curr.Location.Y-prevBottom)) > 1e-4 {
						t.Fatalf("vertical seam in stack %d between row %d (bottom=%v) and %d (top=%v)",
							sIdx, r-1, prevBottom, r, curr.Location.Y)
					}
				}
			}
		}
	})
}

func assertFiniteRoundedLayout(t *testing.T, idx int, l ntlayout.Layout) {
	t.Helper()
	vals := []float32{
		l.Location.X, l.Location.Y,
		l.Size.Width, l.Size.Height,
		l.Content.Width, l.Content.Height,
		l.Scrollbar.Width, l.Scrollbar.Height,
		l.Padding.Top, l.Padding.Right, l.Padding.Bottom, l.Padding.Left,
		l.Border.Top, l.Border.Right, l.Border.Bottom, l.Border.Left,
		l.Margin.Top, l.Margin.Right, l.Margin.Bottom, l.Margin.Left,
	}
	for _, v := range vals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("non-finite rounded layout at node %d: %+v", idx, l)
		}
	}
	if l.Size.Width < 0 || l.Size.Height < 0 ||
		l.Content.Width < 0 || l.Content.Height < 0 ||
		l.Scrollbar.Width < 0 || l.Scrollbar.Height < 0 ||
		l.Padding.Top < 0 || l.Padding.Right < 0 || l.Padding.Bottom < 0 || l.Padding.Left < 0 ||
		l.Border.Top < 0 || l.Border.Right < 0 || l.Border.Bottom < 0 || l.Border.Left < 0 {
		t.Fatalf("negative rounded box geometry at node %d: %+v", idx, l)
	}
	cb := l.ContentBox()
	if cb.Size.Width < 0 || cb.Size.Height < 0 {
		t.Fatalf("negative ContentBox size at node %d: %+v", idx, cb)
	}
}
