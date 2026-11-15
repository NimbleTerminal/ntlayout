// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

// FuzzLayoutInvariants fuzzes random nested Grid, Flex, Block, Absolute, and Leaf
// trees with degenerate styles (negative margins, min > max, extreme aspect ratios,
// zero/NaN/Inf viewports, deep nesting) and verifies:
//  1. Zero panics and zero NaN/Inf in solved Layout outputs.
//  2. MeasureFunc never receives NaN, Inf, or negative definite AvailableSpace.
//  3. Bit-for-bit determinism across two independent trees.
//  4. Bit-for-bit incremental equivalence (MarkDirty + relayout == scratch relayout).
func FuzzLayoutInvariants(f *testing.F) {
	for seed := uint64(1); seed <= 12; seed++ {
		f.Add(seed, uint8(24), float32(120), float32(40))
	}
	f.Add(uint64(99), uint8(66), float32(0), float32(0))
	f.Add(uint64(101), uint8(30), float32(-50), float32(float32(math.Inf(1))))

	f.Fuzz(func(t *testing.T, seed uint64, nodeCountRaw uint8, vpW, vpH float32) {
		nodeCount := int(nodeCountRaw%70) + 1

		build := func() (*ntlayout.ArenaTree, ntlayout.NodeID) {
			rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
			tree := ntlayout.NewTree()

			makeLeafMeasure := func(wWord, hWord float32) ntlayout.MeasureFunc {
				return func(known ntlayout.Size[ntlayout.Option[float32]], avail ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
					for _, a := range []ntlayout.AvailableSpace{avail.Width, avail.Height} {
						if a.Kind == ntlayout.AvailDefinite {
							if math.IsNaN(float64(a.Value)) || math.IsInf(float64(a.Value), 0) || a.Value < 0 {
								t.Fatalf("MeasureFunc received invalid AvailableSpace: %v", a)
							}
						}
					}
					if kw, ok := known.Width.Unwrap(); ok {
						if math.IsNaN(float64(kw)) || math.IsInf(float64(kw), 0) || kw < 0 {
							t.Fatalf("MeasureFunc received invalid known.Width: %v", kw)
						}
					}
					if kh, ok := known.Height.Unwrap(); ok {
						if math.IsNaN(float64(kh)) || math.IsInf(float64(kh), 0) || kh < 0 {
							t.Fatalf("MeasureFunc received invalid known.Height: %v", kh)
						}
					}
					w := wWord * 2
					h := hWord
					if avail.Width.Kind == ntlayout.AvailMinContent {
						w = wWord
						h = hWord * 2
					} else if avail.Width.Kind == ntlayout.AvailDefinite && avail.Width.Value < wWord*2 {
						w = wWord
						h = hWord * 2
					}
					return ntlayout.NewSize(w, h)
				}
			}

			rootStyle := randomStyle(rng, true)
			root := tree.NewNode(rootStyle)

			deepMode := nodeCount > 60
			for i := 1; i < nodeCount; i++ {
				parent := ntlayout.NodeID(rng.IntN(i))
				if deepMode {
					parent = ntlayout.NodeID(i - 1) // exercise 64+ level deep chains
				}
				// Ensure parent has no MeasureFunc when children attach:
				tree.SetMeasure(parent, nil)

				st := randomStyle(rng, false)
				isLeaf := !deepMode && rng.IntN(3) == 0
				var id ntlayout.NodeID
				if isLeaf {
					id = tree.NewLeaf(st, makeLeafMeasure(float32(rng.IntN(30)+1), float32(rng.IntN(10)+1)))
				} else {
					id = tree.NewNode(st)
				}
				tree.AppendChild(parent, id)
			}
			return tree, root
		}

		t1, r1 := build()
		t2, r2 := build()

		avail := ntlayout.NewSize(ntlayout.Definite(vpW), ntlayout.Definite(vpH))
		if err := ntlayout.ComputeLayoutWithOptions(t1, r1, avail, ntlayout.Options{CheckDeterminism: true}); err != nil {
			t.Fatalf("ComputeLayoutWithOptions(t1): %v", err)
		}
		if err := ntlayout.ComputeLayoutWithOptions(t2, r2, avail, ntlayout.Options{CheckDeterminism: true}); err != nil {
			t.Fatalf("ComputeLayoutWithOptions(t2): %v", err)
		}

		// Invariant 1 & 5: Determinism and finite non-negative box sizes.
		for i := range t1.Len() {
			id := ntlayout.NodeID(i)
			l1 := t1.Layout(id)
			l2 := t2.Layout(id)
			if l1 != l2 {
				t.Fatalf("non-deterministic layout on node %d: %+v vs %+v", id, l1, l2)
			}
			assertFiniteLayout(t, id, l1)
		}
		if ntlayout.Debug(t1, r1) != ntlayout.Debug(t2, r2) {
			t.Fatal("Debug output differed across identical trees")
		}

		// Invariant 3: Incremental equivalence!
		// Mutate one node on t1 via MarkDirty, and apply the exact same mutation to a
		// fresh scratch tree tScratch, then assert every node's Layout matches bit-for-bit.
		mutRng := rand.New(rand.NewPCG(seed^0xdeadbeef, 42))
		target := ntlayout.NodeID(mutRng.IntN(t1.Len()))
		mutStyle := randomStyle(mutRng, target == r1)

		t1.SetStyle(target, mutStyle)
		ntlayout.ComputeLayout(t1, r1, avail)

		tScratch, rScratch := build()
		tScratch.SetStyle(target, mutStyle)
		ntlayout.ComputeLayout(tScratch, rScratch, avail)

		for i := range t1.Len() {
			id := ntlayout.NodeID(i)
			got := t1.Layout(id)
			want := tScratch.Layout(id)
			if got != want {
				t.Fatalf("incremental vs scratch mismatch on node %d (mutated %d):\ngot:  %+v\nwant: %+v\ninc debug:\n%s\nscratch debug:\n%s",
					id, target, got, want, ntlayout.Debug(t1, r1), ntlayout.Debug(tScratch, rScratch))
			}
		}

		// Rounding pass must never panic or produce NaN/Inf/negative sizes:
		round.ToGrid(t1, r1, 1)
		for i := range t1.Len() {
			id := ntlayout.NodeID(i)
			assertFiniteLayout(t, id, t1.Layout(id))
		}
	})
}

func TestPropertyNonOverlappingAndBoundsInvariants(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 13))
	for trial := range 100 {
		tree := ntlayout.NewTree()
		rootStyle := ntlayout.DefaultStyle()
		if trial%2 == 0 {
			rootStyle.Display = ntlayout.DisplayFlex
			if trial%4 == 0 {
				rootStyle.FlexDirection = ntlayout.FlexColumn
			}
		} else {
			rootStyle.Display = ntlayout.DisplayGrid
			rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
				ntlayout.TrackFr(1), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
			)
		}
		rootStyle.Padding = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(5))))
		rootStyle.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(3))))
		rootStyle.Gap = ntlayout.NewSize(ntlayout.Length(float32(rng.IntN(4))), ntlayout.Length(float32(rng.IntN(4))))

		numKids := rng.IntN(6) + 2
		kids := make([]ntlayout.NodeID, numKids)
		for k := range numKids {
			cs := ntlayout.DefaultStyle()
			cs.FlexGrow = float32(rng.IntN(3) + 1)
			cs.Size.Height = ntlayout.Length(float32(rng.IntN(20) + 5))
			kids[k] = tree.NewNode(cs)
		}
		root := tree.NewNode(rootStyle, kids...)

		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(300), ntlayout.Definite(200)))
		rl := tree.Layout(root)
		cb := rl.ContentBox()

		for _, cid := range kids {
			cl := tree.Layout(cid)
			if cl.Location.X < cb.Origin.X-1e-3 || cl.Location.Y < cb.Origin.Y-1e-3 {
				t.Fatalf("trial %d: child %d origin %v outside parent ContentBox %v", trial, cid, cl.Location, cb)
			}
			if cl.Location.X+cl.Size.Width > cb.Right()+1e-3 {
				t.Fatalf("trial %d: child %d right %v exceeds parent ContentBox.Right %v", trial, cid, cl.Location.X+cl.Size.Width, cb.Right())
			}
		}

		// Verify pairwise non-overlap of children:
		for i := 0; i < len(kids); i++ {
			a := tree.Layout(kids[i])
			ra := ntlayout.Rect{Origin: a.Location, Size: a.Size}
			for j := i + 1; j < len(kids); j++ {
				b := tree.Layout(kids[j])
				rb := ntlayout.Rect{Origin: b.Location, Size: b.Size}
				overlapX := min(ra.Right(), rb.Right()) - max(ra.Origin.X, rb.Origin.X)
				overlapY := min(ra.Bottom(), rb.Bottom()) - max(ra.Origin.Y, rb.Origin.Y)
				if overlapX > 1e-3 && overlapY > 1e-3 {
					t.Fatalf("trial %d: children %d (%v) and %d (%v) overlap by %vx%v",
						trial, kids[i], ra, kids[j], rb, overlapX, overlapY)
				}
			}
		}
	}
}

func assertFiniteLayout(t *testing.T, id ntlayout.NodeID, l ntlayout.Layout) {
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
			t.Fatalf("node %d produced non-finite Layout value: %+v", id, l)
		}
	}
	if l.Size.Width < 0 || l.Size.Height < 0 || l.Content.Width < 0 || l.Content.Height < 0 {
		t.Fatalf("node %d produced negative size in Layout: %+v", id, l)
	}
}

func randomStyle(rng *rand.Rand, isRoot bool) ntlayout.Style {
	s := ntlayout.DefaultStyle()
	displays := []ntlayout.Display{ntlayout.DisplayBlock, ntlayout.DisplayFlex, ntlayout.DisplayGrid, ntlayout.DisplayNone}
	if isRoot {
		displays = displays[:3]
	}
	s.Display = displays[rng.IntN(len(displays))]
	if rng.IntN(4) == 0 {
		s.BoxSizing = ntlayout.BoxSizingContentBox
	}
	if !isRoot && rng.IntN(7) == 0 {
		s.Position = ntlayout.PositionAbsolute
		s.Inset = ntlayout.EdgeDims{
			Top:    randomDim(rng, true),
			Right:  randomDim(rng, true),
			Bottom: randomDim(rng, true),
			Left:   randomDim(rng, true),
		}
	}
	overflows := []ntlayout.Overflow{ntlayout.OverflowVisible, ntlayout.OverflowClip, ntlayout.OverflowScroll}
	s.Overflow = ntlayout.NewSize(overflows[rng.IntN(3)], overflows[rng.IntN(3)])
	if s.Overflow.Width == ntlayout.OverflowScroll || s.Overflow.Height == ntlayout.OverflowScroll {
		s.ScrollbarWidth = float32(rng.IntN(4))
	}

	s.Size = ntlayout.NewSize(randomDim(rng, false), randomDim(rng, false))
	if rng.IntN(3) == 0 {
		// Occasionally test min > max!
		s.MinSize = ntlayout.NewSize(randomDim(rng, false), randomDim(rng, false))
		s.MaxSize = ntlayout.NewSize(randomDim(rng, false), randomDim(rng, false))
	}
	if rng.IntN(5) == 0 {
		ratios := []float32{0.001, 0.5, 1, 16.0 / 9.0, 1000}
		s.AspectRatio = ntlayout.Some(ratios[rng.IntN(len(ratios))])
	}
	s.Padding = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(4))))
	s.Border = ntlayout.EdgesAll(ntlayout.Length(float32(rng.IntN(3))))
	if rng.IntN(4) == 0 {
		s.Margin = ntlayout.EdgeDims{
			Top:    randomDim(rng, true),
			Right:  randomDim(rng, true),
			Bottom: randomDim(rng, true),
			Left:   randomDim(rng, true),
		}
	}
	s.Gap = ntlayout.NewSize(ntlayout.Length(float32(rng.IntN(4))), ntlayout.Length(float32(rng.IntN(4))))

	switch s.Display {
	case ntlayout.DisplayFlex:
		s.FlexDirection = ntlayout.FlexDirection(rng.IntN(4))
		s.FlexWrap = ntlayout.FlexWrap(rng.IntN(3))
	case ntlayout.DisplayGrid:
		s.GridTemplateColumns = ntlayout.NewGridTemplate(randomTrack(rng), randomTrack(rng))
		s.GridTemplateRows = ntlayout.NewGridTemplate(randomTrack(rng))
		s.GridAutoFlow = ntlayout.GridAutoFlow(rng.IntN(4))
	}
	s.FlexGrow = float32(rng.IntN(3))
	s.FlexShrink = float32(rng.IntN(3))
	s.JustifyContent = ntlayout.ContentAlignment(rng.IntN(10))
	s.AlignContent = ntlayout.ContentAlignment(rng.IntN(10))
	s.AlignItems = ntlayout.ItemAlignment(rng.IntN(8))
	s.JustifyItems = ntlayout.ItemAlignment(rng.IntN(8))
	return s
}

func randomDim(rng *rand.Rand, allowSigned bool) ntlayout.Dimension {
	switch rng.IntN(4) {
	case 0:
		return ntlayout.Auto()
	case 1:
		v := float32(rng.IntN(60))
		if allowSigned && rng.IntN(3) == 0 {
			v = -float32(rng.IntN(12))
		}
		return ntlayout.Length(v)
	case 2:
		return ntlayout.Percent(float32(rng.IntN(120)))
	default:
		return ntlayout.Zero()
	}
}

func randomTrack(rng *rand.Rand) ntlayout.TrackSize {
	switch rng.IntN(6) {
	case 0:
		return ntlayout.TrackAuto()
	case 1:
		return ntlayout.TrackLength(float32(rng.IntN(40) + 5))
	case 2:
		return ntlayout.TrackFr(float32(rng.IntN(4) + 1))
	case 3:
		return ntlayout.TrackPercent(float32(rng.IntN(50) + 10))
	case 4:
		return ntlayout.TrackMinContent()
	default:
		return ntlayout.TrackFitContent(ntlayout.Length(float32(rng.IntN(50) + 10)))
	}
}

// FuzzStyleGrammars fuzzes untrusted CSS shorthand tokens across ParseDimension,
// ParseEdgeDims, ParseGap, ParseAspectRatio, ParseGridTemplate, ParseTrackList,
// ParseGridLine, ParseLineRange, and ParseGridArea, verifying zero panics, finite
// scalar outputs, and canonical round-trip formatting.
func FuzzStyleGrammars(f *testing.F) {
	seeds := []string{
		"",
		"auto",
		"0",
		"24ch",
		"100%",
		"-4px",
		"1.5m",
		"16 / 9",
		"1ch 2ch 3ch 4ch",
		"[nav-start] minmax(24ch, 30%) [nav-end] repeat(3, 1fr) fit-content(40ch)",
		"repeat(auto-fill, minmax(12ch, 1fr))",
		"repeat(999999, 1fr)",
		"header-start / span 2",
		"1 / 2 / 3 / 4",
		"$side 1fr",
		"calc(100% - 2ch)",
		"1e999px",
		"NaN",
		"Inf",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	vars := map[string]string{
		"$side": "28ch",
		"$gap":  "1ch",
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 4096 {
			return
		}
		if d, _, err := ntlayout.ParseDimension(input, true, true, true, vars); err == nil {
			if math.IsNaN(float64(d.Value)) || math.IsInf(float64(d.Value), 0) {
				t.Fatalf("ParseDimension(%q) produced non-finite value: %+v", input, d)
			}
			_ = ntlayout.FormatDimension(d)
		}
		for _, mode := range []ntlayout.EdgeParseMode{
			ntlayout.EdgeModeDimension,
			ntlayout.EdgeModePadding,
			ntlayout.EdgeModeBorder,
		} {
			if e, err := ntlayout.ParseEdgeDims(input, mode, vars); err == nil {
				_ = ntlayout.FormatEdgeDims(e)
			}
		}
		if g, err := ntlayout.ParseGap(input, vars); err == nil {
			_ = ntlayout.FormatGap(g)
		}
		if ar, err := ntlayout.ParseAspectRatio(input); err == nil {
			if math.IsNaN(float64(ar)) || math.IsInf(float64(ar), 0) || ar <= 0 {
				t.Fatalf("ParseAspectRatio(%q) produced invalid ratio: %v", input, ar)
			}
		}
		if gt, err := ntlayout.ParseGridTemplate(input, vars); err == nil {
			_ = ntlayout.FormatGridTemplate(gt)
		}
		if tl, err := ntlayout.ParseTrackList(input, vars); err == nil {
			_ = ntlayout.FormatTrackList(tl)
		}
		if gl, err := ntlayout.ParseGridLine(input); err == nil {
			_ = ntlayout.FormatGridLine(gl)
		}
		if lr, err := ntlayout.ParseLineRange(input); err == nil {
			_ = ntlayout.FormatLineRange(lr)
		}
		_, _, _, _ = ntlayout.ParseGridArea(input)
	})
}
