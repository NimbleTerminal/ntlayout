// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term_test

import (
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

// FuzzTermSolveAndBorders fuzzes terminal cell solving, unit policy scaling,
// collapsed box-drawing border junctions, batched border highlight runs,
// ANSI/CJK/emoji/Kitty-APC slot clipping, scrolling, and hit-testing across
// arbitrary viewport dimensions and untrusted slot strings.
func FuzzTermSolveAndBorders(f *testing.F) {
	f.Add(uint8(80), uint8(24), true, uint8(0), uint8(0), "Hello 世界\n\x1b[32mOK\x1b[0m", "👩‍💻 NimbleTerminal")
	f.Add(uint8(12), uint8(4), false, uint8(1), uint8(2), "\x1b[1;38;2;56;189;248mWIDE CJK 漢字テスト\x1b[0m", "line1\nline2\nline3\nline4")
	f.Add(uint8(1), uint8(1), true, uint8(2), uint8(1), "\x1b_Ga=T,f=100;AAAA\x1b\\\U0010EEEE", "")
	f.Add(byte('2'), byte('\x04'), true, byte('\x01'), uint8(0), "0", "0\xc2")
	f.Add(byte('5'), byte('['), false, byte('\x02'), uint8(3), "\x1b_G\xf4", "")
	f.Add(uint8(40), uint8(10), true, uint8(0), uint8(1), "\x1b_G\n\x1b\\\x1bPfoo\x1b]8;;bar", "\t\r\n")

	borderSets := []term.BorderGlyphs{term.BorderRounded, term.BorderLight, term.BorderHeavy}

	f.Fuzz(func(t *testing.T, rawCols, rawRows uint8, merge bool, borderIdx, scrollRaw uint8, slotA, slotB string) {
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
		rs.GridTemplateRows = ntlayout.NewGridTemplate(ntlayout.TrackAuto(), ntlayout.TrackFr(1))

		hdrStyle := ntlayout.DefaultStyle()
		hdrStyle.GridColumn = ntlayout.LineRange{Start: ntlayout.Line(1), End: ntlayout.Span(2)}
		hdr := tree.NewLeaf(hdrStyle, term.MeasureText(slotA, true))
		tree.SetBaseline(hdr, term.FirstLineBaseline())
		*tree.Meta(hdr) = ntlayout.NodeMeta{ID: "hdr", Slot: "hdr"}

		makeSlot := func(name string) ntlayout.NodeID {
			cs := ntlayout.DefaultStyle()
			cs.Border = ntlayout.EdgesAll(ntlayout.Px(8))
			cs.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowScroll)
			id := tree.NewNode(cs)
			*tree.Meta(id) = ntlayout.NodeMeta{ID: name, Slot: name}
			return id
		}
		a := makeSlot("a")
		b := makeSlot("b")
		root := tree.NewNode(rs, hdr, a, b)

		policy := term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8, PxPerRow: 16}
		if err := term.ValidateAndScaleTree(tree, root, policy); err != nil {
			t.Fatalf("ValidateAndScaleTree: %v", err)
		}

		glyphs := borderSets[int(borderIdx)%len(borderSets)]
		borderStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8"))
		ctr := term.NewContainer(tree, root)
		ctr.SetBorderOptions(glyphs, borderStyle, merge)
		ctr.SetSlotRenderer("hdr", func(term.CellRect) string { return slotA })
		ctr.SetSlotRenderer("a", func(term.CellRect) string { return slotA })
		ctr.SetSlotRenderer("b", func(term.CellRect) string { return slotB })
		ctr.SetScroll("a", int(scrollRaw%5), int((scrollRaw>>3)%5))
		ctr.Resize(cols, rows)

		out := ctr.RenderString()
		assertFrameWithinBounds(t, out, cols, rows)

		// Exercise direct Render with explicit BorderHighlight overlays as well.
		solved := ctr.Solved()
		hlOut := term.Render(solved, term.RenderOptions{
			Views:        map[ntlayout.NodeID]string{a: slotA, b: slotB},
			Scroll:       map[ntlayout.NodeID]image.Point{b: {X: int(scrollRaw % 4), Y: int(scrollRaw % 3)}},
			BorderGlyphs: glyphs,
			BorderStyle:  borderStyle,
			MergeBorders: merge,
			Highlights: []term.BorderHighlight{
				{
					Rect:  term.CellRect{X: cols / 3, Y: 0, Width: 1, Height: rows},
					Glyph: term.BorderHeavy.Vertical,
					Style: borderStyle,
				},
			},
		})
		assertFrameWithinBounds(t, hlOut, cols, rows)
		_ = solved.HitTest(cols/2, rows/2)
	})
}

const fuzzSplitterSpec = `{
	"ntlayout": "1",
	"id": "fuzz-splitters",
	"vars": {
		"$top-h": "4row",
		"$left-w": "20ch",
		"$right-w": "18ch",
		"$bot-h": "4row"
	},
	"root": {
		"display": "grid",
		"width": "100%",
		"height": "100%",
		"rows": "$top-h 1fr $bot-h",
		"children": [
			{ "id": "header", "slot": "header", "border": "1ch" },
			{
				"id": "body",
				"display": "grid",
				"columns": "$left-w 1fr 1ch $right-w",
				"breakpoints": [
					{ "when": { "max-width": "48ch" }, "columns": "1fr" }
				],
				"children": [
					{ "id": "left", "slot": "left", "border": "1ch" },
					{ "id": "center", "slot": "center", "border": "1ch" },
					{
						"id": "gutter",
						"slot": "gutter",
						"breakpoints": [{ "when": { "max-width": "48ch" }, "display": "none" }]
					},
					{
						"id": "right",
						"slot": "right",
						"border": "1ch",
						"breakpoints": [{ "when": { "max-width": "48ch" }, "display": "none" }]
					}
				]
			},
			{ "id": "footer", "slot": "footer", "border": "1ch" }
		]
	}
}`

// FuzzTermSplitters fuzzes interactive border-edge and gutter mouse splitters on
// term.Container across arbitrary mouse click/drag/release/double-click and
// responsive breakpoint resize streams.
func FuzzTermSplitters(f *testing.F) {
	f.Add([]byte{0, 100, 30, 1, 20, 10, 2, 30, 10, 3, 30, 10, 5})
	f.Add([]byte{0, 90, 24, 1, 71, 10, 2, 60, 10, 0, 40, 20, 2, 50, 10, 3, 50, 10, 5})
	f.Add([]byte{0, 1, 1, 1, 0, 0, 2, 255, 255, 3, 0, 0, 4, 1, 5})
	f.Add([]byte{0, 80, 24, 1, 19, 8, 3, 19, 8, 1, 19, 8, 3, 19, 8, 5})

	doc, err := spec.ParseJSON([]byte(fuzzSplitterSpec))
	if err != nil {
		f.Fatalf("ParseJSON(fuzzSplitterSpec): %v", err)
	}

	vars := []string{"$top-h", "$left-w", "$right-w", "$bot-h"}

	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 512 {
			ops = ops[:512]
		}
		ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
		if err != nil {
			t.Fatalf("NewContainerFromSpec: %v", err)
		}
		ctr.SetBorderOptions(term.BorderRounded, lipgloss.NewStyle(), true)
		for _, slot := range []string{"header", "left", "center", "gutter", "right", "footer"} {
			name := slot
			ctr.SetSlotRenderer(name, func(term.CellRect) string { return name })
		}

		var reserveA, reserveB, maxTop int
		if len(ops) > 0 && ops[0]&1 != 0 {
			reserveA = 8
			reserveB = 24
		}
		if len(ops) > 0 && ops[0]&2 != 0 {
			maxTop = 2 // exercise explicit MaxCells below default MinCells (4)
		}
		ctr.BindSplitter(term.Splitter{Target: "header", Edge: term.EdgeBottom, Var: "$top-h", MaxCells: maxTop, MaxReserve: reserveA})
		ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$left-w", MinCells: 8, MaxReserve: reserveB})
		ctr.BindSplitter(term.Splitter{Target: "gutter", Edge: term.EdgeGutter, Measure: "right", Var: "$right-w", Axis: term.AxisHorizontal, Invert: true, MinCells: 8, MaxReserve: reserveB})
		ctr.BindSplitter(term.Splitter{Target: "footer", Edge: term.EdgeTop, Var: "$bot-h", MinCells: 3, MaxReserve: reserveA})

		cols, rows := 80, 24
		ctr.Resize(cols, rows)

		for i := 0; i < len(ops); {
			op := ops[i] % 6
			i++
			switch op {
			case 0: // Resize (including narrow <48ch breakpoint and 1x1)
				if i+1 >= len(ops) {
					i = len(ops)
					continue
				}
				cols = int(ops[i] % 140)
				rows = int(ops[i+1] % 48)
				i += 2
				ctr.Update(tea.WindowSizeMsg{Width: cols, Height: rows})
			case 1: // MouseClickMsg
				if i+1 >= len(ops) {
					i = len(ops)
					continue
				}
				x := int(ops[i]) - 16
				y := int(ops[i+1]) - 8
				i += 2
				btn := tea.MouseLeft
				if (x+y)&7 == 0 {
					btn = tea.MouseRight
				}
				_, cmd := ctr.Update(tea.MouseClickMsg{X: x, Y: y, Button: btn})
				if cmd != nil {
					_ = cmd()
				}
			case 2: // MouseMotionMsg
				if i+1 >= len(ops) {
					i = len(ops)
					continue
				}
				x := int(ops[i]) - 16
				y := int(ops[i+1]) - 8
				i += 2
				_, cmd := ctr.Update(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft})
				if cmd != nil {
					_ = cmd()
				}
			case 3: // MouseReleaseMsg
				if i+1 >= len(ops) {
					i = len(ops)
					continue
				}
				x := int(ops[i]) - 16
				y := int(ops[i+1]) - 8
				i += 2
				ctr.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			case 4: // ResetSplitter
				if i >= len(ops) {
					continue
				}
				v := vars[int(ops[i])%len(vars)]
				i++
				cmd, err := ctr.ResetSplitter(v)
				if err != nil {
					t.Fatalf("ResetSplitter(%q): %v", v, err)
				}
				if cmd != nil {
					_ = cmd()
				}
			case 5: // Render frame & check bounds
				out := ctr.RenderString()
				if cols <= 0 || rows <= 0 {
					if out != "" {
						t.Fatalf("expected empty render at %dx%d, got %q", cols, rows, out)
					}
				} else {
					assertFrameWithinBounds(t, out, cols, rows)
				}
			}
		}

		out := ctr.RenderString()
		if cols > 0 && rows > 0 {
			assertFrameWithinBounds(t, out, cols, rows)
		}
	})
}

func assertFrameWithinBounds(t *testing.T, out string, cols, rows int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) > rows {
		t.Fatalf("rendered %d lines for rows=%d", len(lines), rows)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > cols {
			t.Fatalf("line %d display width %d exceeds cols=%d", i, w, cols)
		}
	}
}
