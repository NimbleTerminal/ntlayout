// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term_test

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/term"
)

// FuzzTermSolveAndBorders fuzzes terminal cell solving, collapsed box-drawing
// border junctions, ANSI/CJK/emoji slot clipping, and hit-testing across
// arbitrary viewport dimensions and untrusted slot strings.
func FuzzTermSolveAndBorders(f *testing.F) {
	f.Add(uint8(80), uint8(24), true, uint8(0), "Hello 世界\n\x1b[32mOK\x1b[0m", "👩‍💻 NimbleTerminal")
	f.Add(uint8(12), uint8(4), false, uint8(1), "\x1b[1;38;2;56;189;248mWIDE CJK 漢字テスト\x1b[0m", "line1\nline2\nline3\nline4")
	f.Add(uint8(1), uint8(1), true, uint8(2), "\x1b_Ga=T,f=100;AAAA\x1b\\\U0010EEEE", "")
	f.Add(byte('2'), byte('\x04'), true, byte('\x01'), "0", "0\xc2")
	f.Add(byte('5'), byte('['), false, byte('\x02'), "\x1b_G\xf4", "")
	f.Add(uint8(40), uint8(10), true, uint8(0), "\x1b_G\n\x1b\\\x1bPfoo\x1b]8;;bar", "\t\r\n")

	borderSets := []term.BorderGlyphs{term.BorderRounded, term.BorderLight, term.BorderHeavy}

	f.Fuzz(func(t *testing.T, rawCols, rawRows uint8, merge bool, borderIdx uint8, slotA, slotB string) {
		if len(slotA) > 2048 || len(slotB) > 2048 {
			return
		}
		cols := int(rawCols%140) + 1
		rows := int(rawRows%50) + 1

		tree := ntlayout.NewTree()
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayGrid
		rs.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
		rs.GridTemplateColumns = ntlayout.NewGridTemplate(ntlayout.TrackFr(1), ntlayout.TrackFr(2))
		rs.GridTemplateRows = ntlayout.NewGridTemplate(ntlayout.TrackFr(1))

		makeSlot := func(name string) ntlayout.NodeID {
			cs := ntlayout.DefaultStyle()
			cs.Border = ntlayout.EdgesAll(ntlayout.Ch(1))
			cs.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
			id := tree.NewNode(cs)
			*tree.Meta(id) = ntlayout.NodeMeta{ID: name, Slot: name}
			return id
		}
		a := makeSlot("a")
		b := makeSlot("b")
		root := tree.NewNode(rs, a, b)

		ctr := term.NewContainer(tree, root)
		ctr.SetBorderOptions(
			borderSets[int(borderIdx)%len(borderSets)],
			lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")),
			merge,
		)
		ctr.SetSlotRenderer("a", func(term.CellRect) string { return slotA })
		ctr.SetSlotRenderer("b", func(term.CellRect) string { return slotB })
		ctr.Resize(cols, rows)

		out := ctr.RenderString()
		lines := strings.Split(out, "\n")
		if len(lines) > rows {
			t.Fatalf("rendered %d lines for rows=%d", len(lines), rows)
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w > cols {
				t.Fatalf("line %d display width %d exceeds cols=%d", i, w, cols)
			}
		}
		_ = ctr.Solved().HitTest(cols/2, rows/2)
	})
}
