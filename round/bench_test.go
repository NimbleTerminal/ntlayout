// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package round_test

import (
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/round"
)

var benchSink any

func buildSolvedDashboard200() (*ntlayout.ArenaTree, ntlayout.NodeID) {
	tree := ntlayout.NewTree()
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

		for range 6 {
			rowStyle := ntlayout.DefaultStyle()
			rowStyle.Display = ntlayout.DisplayFlex
			rowStyle.FlexGrow = 1
			rowNode := tree.NewNode(rowStyle)
			tree.AppendChild(panel, rowNode)

			for c := range 3 {
				ls := ntlayout.DefaultStyle()
				ls.FlexGrow = float32((c % 3) + 1)
				ls.Padding = ntlayout.EdgesAll(ntlayout.Length(0.5))
				leaf := tree.NewNode(ls)
				tree.AppendChild(rowNode, leaf)
			}
		}
	}

	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(201.5), ntlayout.Definite(61.25)))
	return tree, root
}

func buildSolvedTree10k() (*ntlayout.ArenaTree, ntlayout.NodeID) {
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayGrid
	rootStyle.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1), ntlayout.TrackFr(1),
	)
	root := tree.NewNode(rootStyle)

	for range 50 {
		secStyle := ntlayout.DefaultStyle()
		secStyle.Display = ntlayout.DisplayFlex
		secStyle.FlexDirection = ntlayout.FlexColumn
		secStyle.Padding = ntlayout.EdgesAll(ntlayout.Length(1))
		secNode := tree.NewNode(secStyle)
		tree.AppendChild(root, secNode)

		for range 20 {
			rowStyle := ntlayout.DefaultStyle()
			rowStyle.Display = ntlayout.DisplayFlex
			rowNode := tree.NewNode(rowStyle)
			tree.AppendChild(secNode, rowNode)

			for c := range 9 {
				ls := ntlayout.DefaultStyle()
				ls.FlexGrow = float32((c % 3) + 1)
				ls.Size.Height = ntlayout.Length(2)
				tree.AppendChild(rowNode, tree.NewNode(ls))
			}
		}
	}

	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(1920), ntlayout.Definite(1080)))
	return tree, root
}

func BenchmarkToGridDashboard200(b *testing.B) {
	tree, root := buildSolvedDashboard200()
	b.Run("cell", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			round.ToGrid(tree, root, 1)
		}
		benchSink = tree.Layout(root)
	})
	b.Run("hidpi2x", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			round.ToGrid(tree, root, 0.5)
		}
		benchSink = tree.Layout(root)
	})
}

func BenchmarkToGrid10k(b *testing.B) {
	tree, root := buildSolvedTree10k()
	b.ReportAllocs()
	for b.Loop() {
		round.ToGrid(tree, root, 1)
	}
	benchSink = tree.Layout(root)
}
