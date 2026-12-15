// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout_test

import (
	"testing"

	"nimbleterminal.dev/ntlayout"
)

// benchSink retains each benchmark's output after its loop so compilers such as
// TinyGo/LLVM cannot eliminate benchmark work as dead code.
var benchSink any

func buildDashboard200() (*ntlayout.ArenaTree, ntlayout.NodeID, ntlayout.NodeID) {
	tree := ntlayout.NewTree()

	// Root 3-column x 3-row Grid shell -> 8 Flex/Grid regions -> ~25 leaf/card nodes each (~209 nodes total).
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackCh(28), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)
	rootStyle.GridTemplateRows = ntlayout.NewGridTemplate(
		ntlayout.TrackRow(1), ntlayout.TrackFr(3), ntlayout.TrackFr(1),
	)
	rootStyle.Gap = ntlayout.NewSize(ntlayout.Ch(1), ntlayout.Row(1))
	root := tree.NewNode(rootStyle)

	var targetLeaf ntlayout.NodeID
	for p := range 8 {
		panelStyle := ntlayout.DefaultStyle()
		if p%2 == 0 {
			panelStyle.Display = ntlayout.DisplayFlex
			panelStyle.FlexDirection = ntlayout.FlexColumn
		} else {
			panelStyle.Display = ntlayout.DisplayGrid
			panelStyle.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(1))
		}
		panelStyle.Border = ntlayout.EdgesAll(ntlayout.Length(1))
		panelStyle.Gap = ntlayout.NewSize(ntlayout.Length(1), ntlayout.Length(1))
		panel := tree.NewNode(panelStyle)
		tree.AppendChild(root, panel)

		for row := range 6 {
			rowStyle := ntlayout.DefaultStyle()
			rowStyle.Display = ntlayout.DisplayFlex
			rowStyle.FlexGrow = 1
			rowStyle.Gap = ntlayout.NewSize(ntlayout.Length(1), ntlayout.Zero())
			rowNode := tree.NewNode(rowStyle)
			tree.AppendChild(panel, rowNode)

			for c := range 3 {
				leafStyle := ntlayout.DefaultStyle()
				leafStyle.FlexGrow = float32((c % 2) + 1)
				leaf := tree.NewLeaf(leafStyle, func(_ ntlayout.Size[ntlayout.Option[float32]], _ ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
					return ntlayout.NewSize[float32](12, 1)
				})
				tree.AppendChild(rowNode, leaf)
				if p == 4 && row == 3 && c == 1 {
					targetLeaf = leaf
				}
			}
		}
	}
	return tree, root, targetLeaf
}

func buildMixedTree10k() (*ntlayout.ArenaTree, ntlayout.NodeID) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1),
	)
	root := tree.NewNode(rootStyle)

	// 50 sections x 20 rows x 9 leaves = 50 + 1000 + 9000 + 1 = 10,051 nodes.
	for sec := range 50 {
		secStyle := ntlayout.DefaultStyle()
		secStyle.Display = ntlayout.DisplayFlex
		secStyle.FlexDirection = ntlayout.FlexColumn
		secStyle.Padding = ntlayout.EdgesAll(ntlayout.Length(1))
		secNode := tree.NewNode(secStyle)
		tree.AppendChild(root, secNode)

		for r := range 20 {
			rowStyle := ntlayout.DefaultStyle()
			if (sec+r)%3 == 0 {
				rowStyle.Display = ntlayout.DisplayGrid
				rowStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
					ntlayout.TrackFr(1), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
				)
			} else {
				rowStyle.Display = ntlayout.DisplayFlex
			}
			rowStyle.Gap = ntlayout.NewSize(ntlayout.Length(1), ntlayout.Length(1))
			rowNode := tree.NewNode(rowStyle)
			tree.AppendChild(secNode, rowNode)

			for range 9 {
				ls := ntlayout.DefaultStyle()
				ls.FlexGrow = 1
				ls.Size.Height = ntlayout.Length(2)
				leaf := tree.NewNode(ls)
				tree.AppendChild(rowNode, leaf)
			}
		}
	}
	return tree, root
}

func BenchmarkDashboard200Full(b *testing.B) {
	tree, root, _ := buildDashboard200()
	avail := ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(60))
	b.ReportAllocs()
	for b.Loop() {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchSink = tree.Layout(root)
}

func BenchmarkDashboard200Resize(b *testing.B) {
	tree, root, _ := buildDashboard200()
	availA := ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(60))
	availB := ntlayout.NewSize(ntlayout.Definite(202), ntlayout.Definite(60))
	ntlayout.ComputeLayout(tree, root, availA)
	flip := false
	b.ReportAllocs()
	for b.Loop() {
		flip = !flip
		if flip {
			ntlayout.ComputeLayout(tree, root, availB)
		} else {
			ntlayout.ComputeLayout(tree, root, availA)
		}
	}
	benchSink = tree.Layout(root)
}

func BenchmarkDashboard200IncrementalLeaf(b *testing.B) {
	tree, root, targetLeaf := buildDashboard200()
	avail := ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(60))
	ntlayout.ComputeLayout(tree, root, avail)
	b.ReportAllocs()
	for b.Loop() {
		tree.MarkDirty(targetLeaf)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchSink = tree.Layout(root)
}

func BenchmarkGridAutoFillCards(b *testing.B) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Auto())
	rootStyle.GridTemplateColumns = ntlayout.GridTemplate{
		Tracks: []ntlayout.TrackDef{
			ntlayout.RepeatAutoFillTracks(
				ntlayout.TrackMinMax(ntlayout.BreadthLengthVal(18, ntlayout.UnitCh), ntlayout.Fr(1)),
			),
		},
	}
	rootStyle.Gap = ntlayout.NewSize(ntlayout.Ch(1), ntlayout.Row(1))
	root := tree.NewNode(rootStyle)

	for i := range 64 {
		cs := ntlayout.DefaultStyle()
		cs.Border = ntlayout.EdgesAll(ntlayout.Ch(1))
		cs.Padding = ntlayout.EdgesAll(ntlayout.Ch(1))
		h := float32((i % 4) + 2)
		card := tree.NewLeaf(cs, func(_ ntlayout.Size[ntlayout.Option[float32]], _ ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
			return ntlayout.NewSize[float32](14, h)
		})
		tree.AppendChild(root, card)
	}

	avail := ntlayout.NewSize(ntlayout.Definite(160), ntlayout.Definite(48))
	b.ReportAllocs()
	for b.Loop() {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchSink = tree.Layout(root)
}

func BenchmarkFlexWrapBaseline(b *testing.B) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayFlex
	rootStyle.FlexWrap = ntlayout.FlexWrapWrap
	rootStyle.AlignItems = ntlayout.AlignItemBaseline
	rootStyle.JustifyContent = ntlayout.AlignContentSpaceBetween
	rootStyle.Gap = ntlayout.NewSize(ntlayout.Length(2), ntlayout.Length(1))
	root := tree.NewNode(rootStyle)

	for i := range 64 {
		cs := ntlayout.DefaultStyle()
		cs.Padding = ntlayout.EdgesAll(ntlayout.Length(1))
		w := float32(8 + (i%7)*3)
		h := float32(2 + (i % 3))
		base := float32(1 + (i % 2))
		chip := tree.NewLeaf(cs, func(_ ntlayout.Size[ntlayout.Option[float32]], _ ntlayout.Size[ntlayout.AvailableSpace]) ntlayout.Size[float32] {
			return ntlayout.NewSize(w, h)
		})
		tree.SetBaseline(chip, func(_ ntlayout.Size[float32]) float32 {
			return base
		})
		tree.AppendChild(root, chip)
	}

	avail := ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(40))
	b.ReportAllocs()
	for b.Loop() {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchSink = tree.Layout(root)
}

func BenchmarkParseGridTemplate(b *testing.B) {
	inputs := []string{
		"$side 1fr 2fr",
		"[nav-start] minmax(24ch, 30%) [nav-end main-start] repeat(3, minmax(16ch, 1fr)) [main-end] fit-content(40ch)",
		"repeat(auto-fill, minmax(18ch, 1fr))",
		"repeat(auto-fit, minmax(120px, 1fr))",
		"1row 1fr auto min-content max-content",
		"[hdr-start] 3row [hdr-end body-start] 1fr [body-end ftr-start] 2row [ftr-end]",
		"28ch 1ch 1fr 1ch $inspector",
		"repeat(4, [col-start] 1fr [col-end])",
	}
	vars := map[string]string{
		"$side":      "28ch",
		"$inspector": "36ch",
	}
	out := make([]string, len(inputs))
	b.ReportAllocs()
	for b.Loop() {
		for i, s := range inputs {
			tpl, err := ntlayout.ParseGridTemplate(s, vars)
			if err != nil {
				b.Fatal(err)
			}
			out[i] = ntlayout.FormatGridTemplate(tpl)
		}
	}
	b.ReportMetric(float64(len(inputs)), "templates/op")
	benchSink = out
}

func BenchmarkLargeMixedTree10k(b *testing.B) {
	tree, root := buildMixedTree10k()
	avail := ntlayout.NewSize(ntlayout.Definite(1920), ntlayout.Definite(1080))
	b.ReportAllocs()
	for b.Loop() {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchSink = tree.Layout(root)
}

func markSubtreeDirty(tree *ntlayout.ArenaTree, id ntlayout.NodeID) {
	st := tree.NodeState(id)
	st.Cache.Clear()
	st.Dirty = true
	for _, ch := range tree.Children(id) {
		markSubtreeDirty(tree, ch)
	}
}
