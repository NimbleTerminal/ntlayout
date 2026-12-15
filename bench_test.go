// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout_test

import (
	"testing"

	"nimbleterminal.dev/ntlayout"
)

// benchLayoutSink retains each benchmark's solved root layout so compilers
// such as TinyGo cannot elide benchmark work.
var benchLayoutSink ntlayout.Layout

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

	// 50 sections x 20 rows x 9 leaves = 50 + 1000 + 9000 + 1 = 10,051 nodes!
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
	b.ResetTimer()
	for range b.N {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchLayoutSink = tree.Layout(root)
}

func BenchmarkDashboard200Resize(b *testing.B) {
	tree, root, _ := buildDashboard200()
	availA := ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(60))
	availB := ntlayout.NewSize(ntlayout.Definite(202), ntlayout.Definite(60))
	ntlayout.ComputeLayout(tree, root, availA)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i%2 == 0 {
			ntlayout.ComputeLayout(tree, root, availB)
		} else {
			ntlayout.ComputeLayout(tree, root, availA)
		}
	}
	benchLayoutSink = tree.Layout(root)
}

func BenchmarkDashboard200IncrementalLeaf(b *testing.B) {
	tree, root, targetLeaf := buildDashboard200()
	avail := ntlayout.NewSize(ntlayout.Definite(200), ntlayout.Definite(60))
	ntlayout.ComputeLayout(tree, root, avail)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tree.MarkDirty(targetLeaf)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchLayoutSink = tree.Layout(root)
}

func BenchmarkLargeMixedTree10k(b *testing.B) {
	tree, root := buildMixedTree10k()
	avail := ntlayout.NewSize(ntlayout.Definite(1920), ntlayout.Definite(1080))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		markSubtreeDirty(tree, root)
		ntlayout.ComputeLayout(tree, root, avail)
	}
	benchLayoutSink = tree.Layout(root)
}

func markSubtreeDirty(tree *ntlayout.ArenaTree, id ntlayout.NodeID) {
	st := tree.NodeState(id)
	st.Cache.Clear()
	st.Dirty = true
	for _, ch := range tree.Children(id) {
		markSubtreeDirty(tree, ch)
	}
}
