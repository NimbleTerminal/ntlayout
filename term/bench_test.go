// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

var benchSink any

func buildTermGrid16() (*ntlayout.ArenaTree, ntlayout.NodeID, map[ntlayout.NodeID]string) {
	tree := ntlayout.NewTree()
	rs := ntlayout.DefaultStyle()
	rs.Display = ntlayout.DisplayGrid
	rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	rs.GridTemplateColumns = ntlayout.NewGridTemplate(
		ntlayout.TrackCh(28), ntlayout.TrackFr(2), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)
	rs.GridTemplateRows = ntlayout.NewGridTemplate(
		ntlayout.TrackRow(3), ntlayout.TrackFr(2), ntlayout.TrackFr(2), ntlayout.TrackFr(1),
	)

	views := make(map[ntlayout.NodeID]string, 16)
	kids := make([]ntlayout.NodeID, 16)
	sampleLines := strings.Join([]string{
		"\x1b[1;38;2;56;189;248mBTC-USD\x1b[0m  98,412.50  \x1b[32m+2.41%\x1b[0m",
		"漢字 CJK wide metrics  •  👩‍💻 status OK",
		"bid 98,411.00  ask 98,413.25  vol 14,209",
		"latency 0.42ms  queue 0  frames 60fps",
	}, "\n")
	for i := range 16 {
		cs := ntlayout.DefaultStyle()
		cs.Border = ntlayout.EdgesAll(ntlayout.Ch(1))
		cs.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		id := tree.NewNode(cs)
		name := fmt.Sprintf("pane-%02d", i)
		*tree.Meta(id) = ntlayout.NodeMeta{ID: name, Slot: name}
		kids[i] = id
		views[id] = sampleLines
	}
	root := tree.NewNode(rs, kids...)
	return tree, root, views
}

func BenchmarkTermSolve(b *testing.B) {
	tree, root, _ := buildTermGrid16()
	var solved term.Solved
	b.ReportAllocs()
	for b.Loop() {
		tree.MarkDirty(root)
		solved = term.Solve(tree, root, 160, 48)
	}
	benchSink = solved
}

func BenchmarkRenderMergedBorders(b *testing.B) {
	tree, root, views := buildTermGrid16()
	solved := term.Solve(tree, root, 160, 48)
	borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#334155"))
	hlStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")).Bold(true)
	opts := term.RenderOptions{
		Views:        views,
		BorderGlyphs: term.BorderRounded,
		BorderStyle:  borderStyle,
		MergeBorders: true,
		Highlights: []term.BorderHighlight{
			{
				Rect:  term.CellRect{X: 27, Y: 3, Width: 1, Height: 44},
				Glyph: term.BorderHeavy.Vertical,
				Style: hlStyle,
			},
		},
	}
	var frame string
	b.ReportAllocs()
	for b.Loop() {
		frame = term.Render(solved, opts)
	}
	benchSink = frame
}

func BenchmarkMeasureTextWrap(b *testing.B) {
	fn := term.MeasureText(
		"\x1b[1;36mntlayout\x1b[0m solves CSS Grid Level 1 & Flexbox Level 1 layouts for Bubble Tea v2 漢字 terminals 🚀 with zero track seams.",
		true,
	)
	queries := []ntlayout.Size[ntlayout.AvailableSpace]{
		ntlayout.NewSize(ntlayout.AvailMin(), ntlayout.AvailMax()),
		ntlayout.NewSize(ntlayout.AvailMax(), ntlayout.AvailMax()),
		ntlayout.NewSize(ntlayout.Definite(24), ntlayout.AvailMax()),
		ntlayout.NewSize(ntlayout.Definite(48), ntlayout.AvailMax()),
	}
	known := ntlayout.NewSize(ntlayout.None[float32](), ntlayout.None[float32]())
	var sz ntlayout.Size[float32]
	b.ReportAllocs()
	for b.Loop() {
		for _, q := range queries {
			sz = fn(known, q)
		}
	}
	b.ReportMetric(float64(len(queries)), "probes/op")
	benchSink = sz
}

func BenchmarkHitTest(b *testing.B) {
	tree, root, _ := buildTermGrid16()
	solved := term.Solve(tree, root, 160, 48)
	const queries = 1024
	var last []ntlayout.NodeID
	b.ReportAllocs()
	for b.Loop() {
		for i := range queries {
			col := (i * 37) % 160
			row := (i * 13) % 48
			last = solved.HitTest(col, row)
		}
	}
	b.ReportMetric(queries, "queries/op")
	benchSink = last
}

func BenchmarkContainerSplitterDrag(b *testing.B) {
	doc, err := spec.ParseJSON([]byte(fuzzSplitterSpec))
	if err != nil {
		b.Fatal(err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		b.Fatal(err)
	}
	ctr.BindSplitter(term.Splitter{
		Target:     "left",
		Edge:       term.EdgeRight,
		Var:        "$left-w",
		MinCells:   10,
		MaxReserve: 30,
	})
	ctr.Resize(120, 36)
	// Start drag on left's right border (X=19).
	ctr.Update(tea.MouseClickMsg{X: 19, Y: 12, Button: tea.MouseLeft})

	x := 20
	step := 1
	b.ReportAllocs()
	for b.Loop() {
		x += step
		if x >= 44 {
			step = -1
		} else if x <= 16 {
			step = 1
		}
		_, cmd := ctr.Update(tea.MouseMotionMsg{X: x, Y: 12, Button: tea.MouseLeft})
		if cmd != nil {
			benchSink = cmd()
		}
	}
}
