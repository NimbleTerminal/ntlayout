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

// FuzzRoundToGrid fuzzes cumulative discrete grid snapping across fractional
// track splits, HiDPI DPR steps, zero/negative/non-finite steps, and repeated
// idempotent re-snapping without drift.
func FuzzRoundToGrid(f *testing.F) {
	f.Add(uint64(1), float32(100), float32(31), float32(1.0))
	f.Add(uint64(2), float32(137.5), float32(49.25), float32(0.5))
	f.Add(uint64(3), float32(80), float32(24), float32(0))
	f.Add(uint64(4), float32(80), float32(24), float32(-1))
	f.Add(uint64(43), float32(90), float32(57), float32(1.0))

	f.Fuzz(func(t *testing.T, seed uint64, vpW, vpH, step float32) {
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		tree := ntlayout.NewTree()

		rootStyle := ntlayout.DefaultStyle()
		rootStyle.Display = ntlayout.DisplayFlex
		rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))

		nKids := rng.IntN(7) + 2
		kids := make([]ntlayout.NodeID, nKids)
		for i := range nKids {
			cs := ntlayout.DefaultStyle()
			cs.FlexGrow = float32(rng.IntN(5) + 1)
			cs.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))
			cs.Padding = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(2))))
			kids[i] = tree.NewNode(cs)
		}
		root := tree.NewNode(rootStyle, kids...)

		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(vpW), ntlayout.Definite(vpH)))
		round.ToGrid(tree, root, step)

		for i := range tree.Len() {
			l := tree.Layout(ntlayout.NodeID(i))
			if math.IsNaN(float64(l.Location.X)) || math.IsInf(float64(l.Location.X), 0) ||
				math.IsNaN(float64(l.Location.Y)) || math.IsInf(float64(l.Location.Y), 0) ||
				math.IsNaN(float64(l.Size.Width)) || math.IsInf(float64(l.Size.Width), 0) ||
				math.IsNaN(float64(l.Size.Height)) || math.IsInf(float64(l.Size.Height), 0) {
				t.Fatalf("non-finite rounded layout at node %d: %+v", i, l)
			}
			if l.Size.Width < 0 || l.Size.Height < 0 {
				t.Fatalf("negative rounded size at node %d: %+v", i, l)
			}
		}

		// Idempotence: snapping to 0.5 then back to step must match snapping directly to step.
		snap1 := make([]ntlayout.Layout, tree.Len())
		for i := range tree.Len() {
			snap1[i] = tree.Layout(ntlayout.NodeID(i))
		}
		round.ToGrid(tree, root, 0.5)
		round.ToGrid(tree, root, step)
		for i := range tree.Len() {
			if got := tree.Layout(ntlayout.NodeID(i)); got != snap1[i] {
				t.Fatalf("ToGrid drift at node %d: got %+v, want %+v", i, got, snap1[i])
			}
		}

		// Zero-seam invariant for positive integer step=1 on clean finite viewports.
		if step == 1 && vpW >= 10 && vpW <= 2000 && vpH >= 4 && vpH <= 2000 {
			for i := 1; i < len(kids); i++ {
				prev := tree.Layout(kids[i-1])
				curr := tree.Layout(kids[i])
				prevRight := prev.Location.X + prev.Size.Width
				if math.Abs(float64(curr.Location.X-prevRight)) > 1e-4 {
					t.Fatalf("seam between sibling %d (right=%v) and %d (left=%v)", i-1, prevRight, i, curr.Location.X)
				}
			}
		}
	})
}
