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
// repeat(auto-fill / auto-fit / N), minmax, grid-template-areas, negative/span grid
// lines, flex-basis, order, baselines, zero/NaN/Inf viewports, deep nesting) and verifies:
//  1. Zero panics and zero NaN/Inf in solved Layout outputs.
//  2. MeasureFunc and BaselineFunc never receive NaN, Inf, or negative definite space.
//  3. Bit-for-bit determinism across two independent trees.
//  4. Bit-for-bit incremental equivalence (MarkDirty + relayout == scratch relayout).
func FuzzLayoutInvariants(f *testing.F) {
	for seed := uint64(1); seed <= 12; seed++ {
		f.Add(seed, uint8(24), float32(120), float32(40))
	}
	f.Add(uint64(99), uint8(66), float32(0), float32(0))
	f.Add(uint64(101), uint8(30), float32(-50), float32(math.Inf(1)))
	f.Add(uint64(202), uint8(45), float32(math.NaN()), float32(75.5))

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
					switch {
					case avail.Width.Kind == ntlayout.AvailMinContent:
						w = wWord
						h = hWord * 2
					case avail.Width.Kind == ntlayout.AvailDefinite && avail.Width.Value < wWord*2:
						w = wWord
						h = hWord * 2
					}
					return ntlayout.NewSize(w, h)
				}
			}

			makeLeafBaseline := func(frac float32) ntlayout.BaselineFunc {
				return func(sz ntlayout.Size[float32]) float32 {
					if math.IsNaN(float64(sz.Width)) || math.IsInf(float64(sz.Width), 0) || sz.Width < 0 ||
						math.IsNaN(float64(sz.Height)) || math.IsInf(float64(sz.Height), 0) || sz.Height < 0 {
						t.Fatalf("BaselineFunc received invalid contentSize: %+v", sz)
					}
					return sz.Height * frac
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
				// Ensure parent has no leaf callbacks when children attach:
				tree.SetMeasure(parent, nil)
				tree.SetBaseline(parent, nil)

				st := randomStyle(rng, false)
				isLeaf := !deepMode && rng.IntN(3) == 0
				var id ntlayout.NodeID
				if isLeaf {
					id = tree.NewLeaf(st, makeLeafMeasure(float32(rng.IntN(30)+1), float32(rng.IntN(10)+1)))
					if rng.IntN(2) == 0 {
						tree.SetBaseline(id, makeLeafBaseline(float32(rng.IntN(9)+1)*0.1))
					}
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

		// Invariant 1 & 3: Determinism and finite non-negative box sizes.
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

		// Invariant 4: Incremental equivalence!
		// Mutate one node on t1 via SetStyle/MarkDirty, and apply the exact same mutation
		// to a fresh scratch tree tScratch, then assert every node's Layout matches bit-for-bit.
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
	if b, ok := l.Baseline.Unwrap(); ok {
		if math.IsNaN(float64(b)) || math.IsInf(float64(b), 0) {
			t.Fatalf("node %d produced non-finite Baseline: %+v", id, l)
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
	s.Direction = ntlayout.Direction(rng.IntN(3))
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
		s.GridTemplateColumns = randomGridTemplate(rng)
		s.GridTemplateRows = randomGridTemplate(rng)
		s.GridAutoFlow = ntlayout.GridAutoFlow(rng.IntN(4))
		if rng.IntN(3) == 0 {
			s.GridAutoColumns = []ntlayout.TrackSize{randomTrack(rng)}
			s.GridAutoRows = []ntlayout.TrackSize{randomTrack(rng)}
		}
		if rng.IntN(4) == 0 {
			s.GridTemplateAreas = []string{
				"hdr hdr",
				"nav main",
			}
		}
	}

	if !isRoot {
		switch rng.IntN(5) {
		case 0:
			s.FlexBasis = ntlayout.BasisContent()
		case 1:
			s.FlexBasis = randomDim(rng, false)
		}
		if rng.IntN(4) == 0 {
			s.Order = int32(rng.IntN(7) - 3)
		}
		if rng.IntN(3) == 0 {
			s.AlignSelf = ntlayout.ItemAlignment(rng.IntN(8))
			s.JustifySelf = ntlayout.ItemAlignment(rng.IntN(8))
		}
		if rng.IntN(4) == 0 {
			if rng.IntN(4) == 0 {
				areas := []string{"hdr", "nav", "main"}
				name := areas[rng.IntN(len(areas))]
				s.GridArea = name
				s.GridRow = ntlayout.LineRange{Start: ntlayout.NamedLine(name), End: ntlayout.NamedLine(name)}
				s.GridColumn = ntlayout.LineRange{Start: ntlayout.NamedLine(name), End: ntlayout.NamedLine(name)}
			} else {
				s.GridRow = randomLineRange(rng)
				s.GridColumn = randomLineRange(rng)
			}
		}
	}

	s.FlexGrow = float32(rng.IntN(3))
	s.FlexShrink = float32(rng.IntN(3))
	s.JustifyContent = ntlayout.ContentAlignment(rng.IntN(10))
	s.AlignContent = ntlayout.ContentAlignment(rng.IntN(10))
	s.AlignItems = ntlayout.ItemAlignment(rng.IntN(8))
	s.JustifyItems = ntlayout.ItemAlignment(rng.IntN(8))
	return s
}

func randomGridTemplate(rng *rand.Rand) ntlayout.GridTemplate {
	switch rng.IntN(5) {
	case 0:
		return ntlayout.NewGridTemplate(randomTrack(rng), randomTrack(rng))
	case 1:
		return ntlayout.GridTemplate{
			Tracks: []ntlayout.TrackDef{
				ntlayout.Repeat(uint16(rng.IntN(3)+1), randomTrack(rng)),
				ntlayout.SingleTrack(randomTrack(rng)),
			},
		}
	case 2:
		fixed := ntlayout.TrackLength(float32(rng.IntN(24) + 6))
		return ntlayout.GridTemplate{
			Tracks: []ntlayout.TrackDef{ntlayout.RepeatAutoFillTracks(fixed)},
		}
	case 3:
		fixed := ntlayout.TrackMinMax(
			ntlayout.BreadthLengthVal(float32(rng.IntN(20)+6), ntlayout.UnitNone),
			ntlayout.Fr(1),
		)
		return ntlayout.GridTemplate{
			Tracks: []ntlayout.TrackDef{ntlayout.RepeatAutoFitTracks(fixed)},
		}
	default:
		return ntlayout.GridTemplate{
			Tracks: []ntlayout.TrackDef{
				ntlayout.SingleTrack(randomTrack(rng)),
				ntlayout.SingleTrack(randomTrack(rng)),
			},
			LineNames: [][]string{{"col-start"}, {"mid"}, {"col-end"}},
		}
	}
}

func randomLineRange(rng *rand.Rand) ntlayout.LineRange {
	pickLine := func() ntlayout.GridLine {
		switch rng.IntN(5) {
		case 0:
			return ntlayout.LineAuto()
		case 1:
			return ntlayout.Line(int16(rng.IntN(4) + 1))
		case 2:
			return ntlayout.Line(-int16(rng.IntN(3) + 1))
		case 3:
			return ntlayout.Span(uint16(rng.IntN(3) + 1))
		default:
			names := []string{"col-start", "mid", "col-end"}
			return ntlayout.NamedLine(names[rng.IntN(len(names))])
		}
	}
	return ntlayout.LineRange{Start: pickLine(), End: pickLine()}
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
	switch rng.IntN(8) {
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
	case 5:
		return ntlayout.TrackMaxContent()
	case 6:
		return ntlayout.TrackMinMax(
			ntlayout.BreadthLengthVal(float32(rng.IntN(16)+4), ntlayout.UnitNone),
			ntlayout.Fr(float32(rng.IntN(3)+1)),
		)
	default:
		return ntlayout.TrackFitContent(ntlayout.Length(float32(rng.IntN(50) + 10)))
	}
}

// FuzzStyleGrammars fuzzes untrusted CSS shorthand tokens across all exported
// dimension, edge, gap, aspect-ratio, grid template/line/area, and enum parsers,
// verifying zero panics, finite scalar outputs, and canonical round-trip formatting.
func FuzzStyleGrammars(f *testing.F) {
	seeds := []string{
		"",
		"auto",
		"none",
		"content",
		"0",
		"24ch",
		"100%",
		"-4px",
		"1.5m",
		"16 / 9",
		"1ch 2ch 3ch 4ch",
		"[nav-start] minmax(24ch, 30%) [nav-end] repeat(3, 1fr) fit-content(40ch)",
		"repeat(auto-fill, minmax(12ch, 1fr))",
		"repeat(auto-fit, 20px)",
		"repeat(999999, 1fr)",
		"header-start / span 2",
		"-2 / span 2 mid",
		"1 / 2 / 3 / 4",
		"row dense",
		"space-between",
		"first baseline",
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
		if d, err := ntlayout.ParseLength(input, true); err == nil {
			if math.IsNaN(float64(d.Value)) || math.IsInf(float64(d.Value), 0) {
				t.Fatalf("ParseLength(%q) produced non-finite value: %+v", input, d)
			}
			canon := ntlayout.FormatDimension(d)
			d2, err := ntlayout.ParseLength(canon, true)
			if err != nil || d2 != d {
				t.Fatalf("ParseLength round-trip failed for %q -> %q: got (%+v, %v), want %+v", input, canon, d2, err, d)
			}
		}
		if d, err := ntlayout.ParseLengthPercent(input, true); err == nil {
			if math.IsNaN(float64(d.Value)) || math.IsInf(float64(d.Value), 0) {
				t.Fatalf("ParseLengthPercent(%q) produced non-finite value: %+v", input, d)
			}
			canon := ntlayout.FormatDimension(d)
			d2, err := ntlayout.ParseLengthPercent(canon, true)
			if err != nil || d2 != d {
				t.Fatalf("ParseLengthPercent round-trip failed for %q -> %q: got (%+v, %v), want %+v", input, canon, d2, err, d)
			}
		}
		if d, _, err := ntlayout.ParseDimension(input, true, true, true, vars); err == nil {
			if math.IsNaN(float64(d.Value)) || math.IsInf(float64(d.Value), 0) {
				t.Fatalf("ParseDimension(%q) produced non-finite value: %+v", input, d)
			}
			canon := ntlayout.FormatDimension(d)
			d2, _, err := ntlayout.ParseDimension(canon, true, true, true, nil)
			if err != nil || d2 != d {
				t.Fatalf("ParseDimension round-trip failed for %q -> %q: got (%+v, %v), want %+v", input, canon, d2, err, d)
			}
		}
		for _, mode := range []ntlayout.EdgeParseMode{
			ntlayout.EdgeModeDimension,
			ntlayout.EdgeModePadding,
			ntlayout.EdgeModeBorder,
		} {
			_, _, _ = ntlayout.ParseEdgeToken(input, mode, vars)
			if e, err := ntlayout.ParseEdgeDims(input, mode, vars); err == nil {
				canon := ntlayout.FormatEdgeDims(e)
				e2, err := ntlayout.ParseEdgeDims(canon, mode, nil)
				if err != nil || e2 != e {
					t.Fatalf("ParseEdgeDims(mode=%d) round-trip failed for %q -> %q: got (%+v, %v), want %+v", mode, input, canon, e2, err, e)
				}
			}
		}
		if g, err := ntlayout.ParseGap(input, vars); err == nil {
			canon := ntlayout.FormatGap(g)
			g2, err := ntlayout.ParseGap(canon, nil)
			if err != nil || g2 != g {
				t.Fatalf("ParseGap round-trip failed for %q -> %q: got (%+v, %v), want %+v", input, canon, g2, err, g)
			}
		}
		if ar, err := ntlayout.ParseAspectRatio(input); err == nil {
			if math.IsNaN(float64(ar)) || math.IsInf(float64(ar), 0) || ar <= 0 {
				t.Fatalf("ParseAspectRatio(%q) produced invalid ratio: %v", input, ar)
			}
		}
		if gt, err := ntlayout.ParseGridTemplate(input, vars); err == nil {
			canon1 := ntlayout.FormatGridTemplate(gt)
			gt2, err := ntlayout.ParseGridTemplate(canon1, vars)
			if err != nil {
				t.Fatalf("ParseGridTemplate round-trip failed for %q -> %q: %v", input, canon1, err)
			}
			if canon2 := ntlayout.FormatGridTemplate(gt2); canon2 != canon1 {
				t.Fatalf("FormatGridTemplate non-idempotent: %q vs %q", canon1, canon2)
			}
		}
		if tl, err := ntlayout.ParseTrackList(input, vars); err == nil {
			canon1 := ntlayout.FormatTrackList(tl)
			tl2, err := ntlayout.ParseTrackList(canon1, vars)
			if err != nil {
				t.Fatalf("ParseTrackList round-trip failed for %q -> %q: %v", input, canon1, err)
			}
			if canon2 := ntlayout.FormatTrackList(tl2); canon2 != canon1 {
				t.Fatalf("FormatTrackList non-idempotent: %q vs %q", canon1, canon2)
			}
		}
		if gl, err := ntlayout.ParseGridLine(input); err == nil {
			canon1 := ntlayout.FormatGridLine(gl)
			gl2, err := ntlayout.ParseGridLine(canon1)
			if err != nil {
				t.Fatalf("ParseGridLine round-trip failed for %q -> %q: %v", input, canon1, err)
			}
			if canon2 := ntlayout.FormatGridLine(gl2); canon2 != canon1 {
				t.Fatalf("FormatGridLine non-idempotent: %q vs %q", canon1, canon2)
			}
		}
		if lr, err := ntlayout.ParseLineRange(input); err == nil {
			canon1 := ntlayout.FormatLineRange(lr)
			lr2, err := ntlayout.ParseLineRange(canon1)
			if err != nil {
				t.Fatalf("ParseLineRange round-trip failed for %q -> %q: %v", input, canon1, err)
			}
			if canon2 := ntlayout.FormatLineRange(lr2); canon2 != canon1 {
				t.Fatalf("FormatLineRange non-idempotent: %q vs %q", canon1, canon2)
			}
		}
		_, _, _, _ = ntlayout.ParseGridArea(input)

		// Enum parsers must never panic on untrusted tokens:
		_, _ = ntlayout.ParseDisplay(input)
		_, _ = ntlayout.ParseDirection(input)
		_, _ = ntlayout.ParseBoxSizing(input)
		_, _ = ntlayout.ParsePosition(input)
		_, _ = ntlayout.ParseOverflow(input)
		_, _ = ntlayout.ParseFlexDirection(input)
		_, _ = ntlayout.ParseFlexWrap(input)
		_, _ = ntlayout.ParseGridAutoFlow(input)
		_, _ = ntlayout.ParseContentAlignment(input)
		_, _ = ntlayout.ParseItemAlignment(input)
	})
}
