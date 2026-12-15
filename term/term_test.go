// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

func TestUnitPolicyRejectsPxUnlessConfigured(t *testing.T) {
	doc, err := spec.ParseJSON([]byte(`{
		"ntlayout": "1",
		"root": {
			"display": "flex",
			"width": "160px",
			"height": "48px"
		}
	}`))
	if err != nil {
		t.Fatalf("LoadJSON: %v", err)
	}
	if _, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy()); err == nil {
		t.Fatal("expected *ntlayout.UnitError for unconfigured px in term")
	} else {
		var uerr *ntlayout.UnitError
		if !errors.As(err, &uerr) || uerr.Unit != "px" {
			t.Fatalf("got %T (%v), want *ntlayout.UnitError(px)", err, err)
		}
	}

	scaledPolicy := term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8, PxPerRow: 16}
	ctr, err := term.NewContainerFromSpec(doc, scaledPolicy)
	if err != nil {
		t.Fatalf("NewContainerFromSpec with scale: %v", err)
	}
	solved := term.Solve(ctr.Tree(), ctr.Root(), 80, 24)
	outer, _ := solved.OuterRect(ctr.Root())
	if outer.Width != 20 || outer.Height != 3 {
		t.Fatalf("scaled outer = %+v, want 20x3", outer)
	}
}

func TestMeasureTextANSIAndWideCJK(t *testing.T) {
	styled := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38BDF8")).Render("你好") + " world"
	withAPC := "\x1b_Ga=T,f=32,i=7;AAAA\x1b\\" + styled
	mf := term.MeasureText(withAPC, true)

	// "你好" = 4 cols, " world" = 6 cols -> max-content = 10 cols, 1 row.
	maxSz := mf(
		ntlayout.NewSize(ntlayout.None[float32](), ntlayout.None[float32]()),
		ntlayout.NewSize(ntlayout.AvailMax(), ntlayout.AvailMax()),
	)
	if maxSz.Width != 10 || maxSz.Height != 1 {
		t.Fatalf("max-content = %+v, want 10x1", maxSz)
	}

	// Definite width 6 wraps onto 2 lines ("你好" + "world").
	wrapSz := mf(
		ntlayout.NewSize(ntlayout.Some[float32](6), ntlayout.None[float32]()),
		ntlayout.NewSize(ntlayout.Definite(6), ntlayout.AvailMax()),
	)
	if wrapSz.Width != 6 || wrapSz.Height != 2 {
		t.Fatalf("wrapped size = %+v, want 6x2", wrapSz)
	}
}

func TestBorderMergingAndWideCJKClipping(t *testing.T) {
	// Two 5x3 bordered boxes overlapping their shared vertical border (x=4) via -1 margin,
	// or stacked in a 2x2 grid sharing borders. Let's test overlapping 1-cell border junctions!
	tree := ntlayout.NewTree()
	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayBlock
	rootStyle.Size = ntlayout.NewSize(ntlayout.Length(9), ntlayout.Length(5))
	root := tree.NewNode(rootStyle)

	makeBox := func(x, y, w, h float32) ntlayout.NodeID {
		s := ntlayout.DefaultStyle()
		s.Position = ntlayout.PositionAbsolute
		s.Inset.Left = ntlayout.Length(x)
		s.Inset.Top = ntlayout.Length(y)
		s.Size = ntlayout.NewSize(ntlayout.Length(w), ntlayout.Length(h))
		s.Border = ntlayout.EdgesAll(ntlayout.Length(1))
		s.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		id := tree.NewNode(s)
		tree.AppendChild(root, id)
		return id
	}

	tl := makeBox(0, 0, 5, 3)
	tr := makeBox(4, 0, 5, 3)
	bl := makeBox(0, 2, 5, 3)
	br := makeBox(4, 2, 5, 3)

	solved := term.Solve(tree, root, 9, 5)
	rendered := term.Render(solved, term.RenderOptions{
		Views: map[ntlayout.NodeID]string{
			// Content box of tl is 3x1; "你好" is 4 cols wide -> second char must clip cleanly!
			tl: "你好",
			tr: "XYZ999",
			bl: "ABC",
			br: "\x1b_Ga=T,i=1;AA\x1b\\OK",
		},
		BorderGlyphs: term.BorderLight,
		MergeBorders: true,
	})

	if !strings.HasPrefix(rendered, "\x1b_Ga=T,i=1;AA\x1b\\") {
		t.Fatalf("expected Kitty APC prefix preserved, got %q", rendered)
	}
	plain := ansi.Strip(strings.TrimPrefix(rendered, "\x1b_Ga=T,i=1;AA\x1b\\"))
	want := strings.Join([]string{
		"┌───┬───┐",
		"│你 │XYZ│",
		"├───┼───┤",
		"│ABC│OK │",
		"└───┴───┘",
	}, "\n")
	if plain != want {
		t.Fatalf("merged border render mismatch:\ngot:\n%s\nwant:\n%s", plain, want)
	}
}

type slotRecorderModel struct {
	name       string
	lastWin    tea.WindowSizeMsg
	lastBounds term.BoundsMsg
	lastMouse  *tea.Mouse
	keyCount   int
}

func (m *slotRecorderModel) Init() tea.Cmd { return nil }

func (m *slotRecorderModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.WindowSizeMsg:
		m.lastWin = ev
	case term.BoundsMsg:
		m.lastBounds = ev
	case tea.MouseMsg:
		mv := ev.Mouse()
		m.lastMouse = &mv
	case tea.KeyMsg:
		m.keyCount++
	}
	return m, nil
}

func (m *slotRecorderModel) View() tea.View {
	return tea.NewView(fmt.Sprintf("%s:%dx%d", m.name, m.lastWin.Width, m.lastWin.Height))
}

func TestContainerStudioShellBreakpointsSplitterAndRouting(t *testing.T) {
	const studioSpec = `{
		"ntlayout": "1",
		"id": "studio-shell",
		"vars": { "$right-pane": "40ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"rows": "1row 1fr",
			"children": [
				{ "id": "topbar", "slot": "topbar" },
				{
					"id": "workspace",
					"display": "grid",
					"columns": "1fr 1ch $right-pane",
					"breakpoints": [
						{ "when": { "max-width": "75ch" }, "columns": "1fr" }
					],
					"children": [
						{ "id": "editor", "slot": "editor" },
						{
							"id": "splitter",
							"slot": "splitter",
							"breakpoints": [
								{ "when": { "max-width": "75ch" }, "display": "none" }
							]
						},
						{
							"id": "viewer",
							"slot": "viewer",
							"breakpoints": [
								{ "when": { "max-width": "75ch" }, "display": "none" }
							]
						}
					]
				}
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(studioSpec))
	if err != nil {
		t.Fatalf("LoadJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}

	editorM := &slotRecorderModel{name: "ED"}
	viewerM := &slotRecorderModel{name: "VW"}
	ctr.SetSlotModel("editor", editorM)
	ctr.SetSlotModel("viewer", viewerM)
	ctr.SetSlotRenderer("topbar", func(r term.CellRect) string {
		return "STUDIO"
	})
	ctr.SetSlotRenderer("splitter", func(r term.CellRect) string {
		lines := make([]string, r.Height)
		for i := range lines {
			lines[i] = "│"
		}
		return strings.Join(lines, "\n")
	})

	// 1. Degenerate 1x1 terminal must never panic.
	ctr.Update(tea.WindowSizeMsg{Width: 1, Height: 1})
	if out := ctr.RenderString(); out == "" {
		t.Fatal("expected non-empty 1x1 render")
	}

	// 2. Wide 120x30 terminal: editor = 79x29 at (0,1), splitter = 1x29 at (79,1), viewer = 40x29 at (80,1).
	ctr.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if editorM.lastBounds.Content != (term.CellRect{X: 0, Y: 1, Width: 79, Height: 29}) || !editorM.lastBounds.Visible {
		t.Fatalf("editor bounds = %+v, want {0 1 79 29} visible", editorM.lastBounds)
	}
	if viewerM.lastBounds.Content != (term.CellRect{X: 80, Y: 1, Width: 40, Height: 29}) || !viewerM.lastBounds.Visible {
		t.Fatalf("viewer bounds = %+v, want {80 1 40 29} visible", viewerM.lastBounds)
	}

	// Click inside viewer at screen (85, 4) -> focuses viewer and translates mouse to local (5, 3)!
	ctr.Update(tea.MouseClickMsg{X: 85, Y: 4, Button: tea.MouseLeft})
	if ctr.FocusedSlot() != "viewer" {
		t.Fatalf("focused slot = %q, want viewer", ctr.FocusedSlot())
	}
	if viewerM.lastMouse == nil || viewerM.lastMouse.X != 5 || viewerM.lastMouse.Y != 3 {
		t.Fatalf("viewer local mouse = %+v, want (5, 3)", viewerM.lastMouse)
	}

	// 3. Drag splitter: SetVar("$right-pane", "50ch") -> editor shrinks to 69, viewer grows to 50 at X=70.
	if _, err := ctr.SetVar("$right-pane", "50ch"); err != nil {
		t.Fatalf("SetVar: %v", err)
	}
	if editorM.lastBounds.Content.Width != 69 || viewerM.lastBounds.Content != (term.CellRect{X: 70, Y: 1, Width: 50, Height: 29}) {
		t.Fatalf("after splitter SetVar: editor=%+v viewer=%+v", editorM.lastBounds, viewerM.lastBounds)
	}

	// 4. Narrow 70x24 (<76ch breakpoint): splitter and viewer collapse (`Visible == false`), editor fills 70x23.
	ctr.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	if editorM.lastBounds.Content != (term.CellRect{X: 0, Y: 1, Width: 70, Height: 23}) {
		t.Fatalf("narrow editor bounds = %+v, want {0 1 70 23}", editorM.lastBounds)
	}
	if viewerM.lastBounds.Visible {
		t.Fatalf("expected viewer Visible=false under <76ch breakpoint, got %+v", viewerM.lastBounds)
	}
}

func TestContainerBorderAndGutterSplitters(t *testing.T) {
	const splitSpec = `{
		"ntlayout": "1",
		"id": "border-splitters",
		"vars": {
			"$top-h": "6row",
			"$left-w": "minmax(20ch, 40%)",
			"$bottom-h": "6row"
		},
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"rows": "$top-h 1fr",
			"children": [
				{ "id": "header", "slot": "header", "border": "1ch" },
				{
					"id": "body",
					"display": "grid",
					"columns": "$left-w 1fr",
					"breakpoints": [
						{ "when": { "max-width": "60ch" }, "columns": "1fr", "rows": "1fr 1fr" }
					],
					"children": [
						{ "id": "left", "slot": "left", "border": "1ch" },
						{
							"id": "right-stack",
							"display": "grid",
							"rows": "1fr $bottom-h",
							"children": [
								{ "id": "main", "slot": "main", "border": "1ch" },
								{ "id": "footer", "slot": "footer", "border": "1ch" }
							]
						}
					]
				}
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(splitSpec))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	ctr.SetBorderOptions(term.BorderRounded, lipgloss.NewStyle(), true)

	headerM := &slotRecorderModel{name: "HD"}
	leftM := &slotRecorderModel{name: "LF"}
	mainM := &slotRecorderModel{name: "MN"}
	footerM := &slotRecorderModel{name: "FT"}
	ctr.SetSlotModel("header", headerM)
	ctr.SetSlotModel("left", leftM)
	ctr.SetSlotModel("main", mainM)
	ctr.SetSlotModel("footer", footerM)

	ctr.BindSplitter(term.Splitter{
		Target:     "header",
		Edge:       term.EdgeBottom,
		Var:        "$top-h",
		MinCells:   4,
		MaxReserve: 12,
	})
	ctr.BindSplitter(term.Splitter{
		Target:     "left",
		Edge:       term.EdgeRight,
		Var:        "$left-w",
		MinCells:   16,
		MaxReserve: 30,
	})
	ctr.BindSplitter(term.Splitter{
		Target:     "footer",
		Edge:       term.EdgeTop,
		Var:        "$bottom-h",
		MinCells:   4,
		MaxReserve: 8,
	})

	// Solve at 100x30: header Outer = {0,0,100,6}, left Outer = {0,6,40,24}, footer Outer = {40,24,60,6}.
	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if leftM.lastBounds.Outer.Width != 40 {
		t.Fatalf("initial left width = %d, want 40", leftM.lastBounds.Outer.Width)
	}

	// 1. Hover over adjacent right border column (X=40, touching left's X=39 right border) highlights vertical bar.
	ctr.Update(tea.MouseMotionMsg{X: 40, Y: 14})
	if !strings.Contains(ansi.Strip(ctr.RenderString()), "┃") {
		t.Fatal("expected heavy splitter highlight glyph ┃ on hover")
	}

	// 2. Click at X=40, drag right to X=52 (+12 cols), clamp at MaxReserve (100-30=70) when dragged to X=95.
	ctr.Update(tea.MouseClickMsg{X: 40, Y: 14, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("ActiveSplitter = (%q, %v), want ($left-w, true)", v, active)
	}
	_, dragCmd := ctr.Update(tea.MouseMotionMsg{X: 52, Y: 14, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 52 {
		t.Fatalf("dragged left width = %d, want 52", leftM.lastBounds.Outer.Width)
	}
	if dragCmd == nil {
		t.Fatal("expected non-nil command batch from splitter drag")
	}

	// Drag past max (X=95 -> clamped to 70).
	ctr.Update(tea.MouseMotionMsg{X: 95, Y: 14, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 70 {
		t.Fatalf("clamped max left width = %d, want 70", leftM.lastBounds.Outer.Width)
	}
	ctr.Update(tea.MouseReleaseMsg{X: 95, Y: 14, Button: tea.MouseLeft})
	if _, active := ctr.ActiveSplitter(); active {
		t.Fatal("expected ActiveSplitter=false after MouseReleaseMsg")
	}

	// 3. Double-click on the moved border (now at X=69..70) resets "$left-w" to default "minmax(20ch, 40%)" -> 40!
	ctr.Update(tea.MouseClickMsg{X: 69, Y: 14, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 69, Y: 14, Button: tea.MouseLeft})
	ctr.Update(tea.MouseClickMsg{X: 69, Y: 14, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 69, Y: 14, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 40 {
		t.Fatalf("left width after double-click reset = %d, want 40", leftM.lastBounds.Outer.Width)
	}

	// 4. Drag footer's EdgeTop upward (Y=24 -> Y=20, delta=-4, inverted -> +4 rows -> height=10).
	ctr.Update(tea.MouseClickMsg{X: 60, Y: 24, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 60, Y: 20, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 60, Y: 20, Button: tea.MouseLeft})
	if footerM.lastBounds.Outer.Height != 10 {
		t.Fatalf("footer height after upward EdgeTop drag = %d, want 10", footerM.lastBounds.Outer.Height)
	}

	// 5. Under narrow <60ch breakpoint (50x30), left fills 100% width so EdgeRight auto-disables.
	ctr.Update(tea.WindowSizeMsg{Width: 50, Height: 30})
	ctr.Update(tea.MouseClickMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	if _, active := ctr.ActiveSplitter(); active {
		t.Fatal("expected EdgeRight splitter to auto-disable when stacked at 100% width under breakpoint")
	}
}

func TestSplitterDefaultMaxReserveKeepsHandleReachable(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": {
			"$top-h": "6row",
			"$left-w": "40ch",
			"$right-w": "20ch",
			"$bottom-h": "6row"
		},
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"rows": "$top-h 1fr $bottom-h",
			"children": [
				{ "id": "header", "slot": "header", "border": "1ch" },
				{
					"id": "body",
					"display": "grid",
					"columns": "$left-w 1fr $right-w",
					"children": [
						{ "id": "left", "slot": "left", "border": "1ch" },
						{ "id": "center", "slot": "center", "border": "1ch" },
						{ "id": "right", "slot": "right", "border": "1ch" }
					]
				},
				{ "id": "footer", "slot": "footer", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}

	headerM := &slotRecorderModel{name: "HD"}
	leftM := &slotRecorderModel{name: "LF"}
	rightM := &slotRecorderModel{name: "RT"}
	footerM := &slotRecorderModel{name: "FT"}
	ctr.SetSlotModel("header", headerM)
	ctr.SetSlotModel("left", leftM)
	ctr.SetSlotModel("right", rightM)
	ctr.SetSlotModel("footer", footerM)

	// Zero-value MaxReserve (0) on all four border-edge splitters.
	ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$left-w"})
	ctr.BindSplitter(term.Splitter{Target: "right", Edge: term.EdgeLeft, Var: "$right-w"})
	ctr.BindSplitter(term.Splitter{Target: "header", Edge: term.EdgeBottom, Var: "$top-h"})
	ctr.BindSplitter(term.Splitter{Target: "footer", Edge: term.EdgeTop, Var: "$bottom-h"})

	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// 1. Drag left's EdgeRight past 100 columns (X=39 -> X=120) with default MaxReserve: 0.
	// With right=20ch fixed and default reserve=4, left clamps so its right border remains
	// strictly interior (< 100) and reachable after release.
	ctr.Update(tea.MouseClickMsg{X: 39, Y: 12, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 120, Y: 12, Button: tea.MouseLeft})
	clampedW := leftM.lastBounds.Outer.Width
	if clampedW >= 100 || clampedW != 96 {
		t.Fatalf("left width at full rightward drag = %d, want 96 (< 100)", clampedW)
	}
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("splitter became inactive mid-drag at full extension: (%q, %v)", v, active)
	}
	ctr.Update(tea.MouseReleaseMsg{X: 120, Y: 12, Button: tea.MouseLeft})

	// Re-grab the clamped border at X = clampedW-1 and drag back to 30ch.
	grabX := leftM.lastBounds.Outer.X + leftM.lastBounds.Outer.Width - 1
	ctr.Update(tea.MouseClickMsg{X: grabX, Y: 12, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("expected clamped EdgeRight handle at X=%d to remain reachable, got (%q, %v)", grabX, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: grabX - (clampedW - 30), Y: 12, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 29, Y: 12, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 30 {
		t.Fatalf("left width after dragging back from max = %d, want 30", leftM.lastBounds.Outer.Width)
	}

	// 2. Drag header's EdgeBottom past 30 rows (Y=5 -> Y=50), release, and drag back to 8 rows.
	ctr.Update(tea.MouseClickMsg{X: 50, Y: 5, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 50, Y: 50, Button: tea.MouseLeft})
	clampedH := headerM.lastBounds.Outer.Height
	if clampedH >= 30 || clampedH != 26 {
		t.Fatalf("header height at full downward drag = %d, want 26 (< 30)", clampedH)
	}
	ctr.Update(tea.MouseReleaseMsg{X: 50, Y: 50, Button: tea.MouseLeft})

	grabY := headerM.lastBounds.Outer.Y + headerM.lastBounds.Outer.Height - 1
	ctr.Update(tea.MouseClickMsg{X: 50, Y: grabY, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$top-h" {
		t.Fatalf("expected clamped EdgeBottom handle at Y=%d to remain reachable, got (%q, %v)", grabY, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: 50, Y: grabY - (clampedH - 8), Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 50, Y: 7, Button: tea.MouseLeft})
	if headerM.lastBounds.Outer.Height != 8 {
		t.Fatalf("header height after dragging back from max = %d, want 8", headerM.lastBounds.Outer.Height)
	}

	// 3. Drag right's EdgeLeft past X=0 (X=80 -> X=-30), release, and drag back to 24ch.
	rightGrabX := rightM.lastBounds.Outer.X
	ctr.Update(tea.MouseClickMsg{X: rightGrabX, Y: 12, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: -30, Y: 12, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: -30, Y: 12, Button: tea.MouseLeft})
	if rightM.lastBounds.Outer.X <= 0 {
		t.Fatalf("expected EdgeLeft to stay strictly > 0, got Outer=%+v", rightM.lastBounds.Outer)
	}
	rightClampedW := rightM.lastBounds.Outer.Width
	rightGrabX = rightM.lastBounds.Outer.X
	ctr.Update(tea.MouseClickMsg{X: rightGrabX, Y: 12, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$right-w" {
		t.Fatalf("expected clamped EdgeLeft handle at X=%d to remain reachable, got (%q, %v)", rightGrabX, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: rightGrabX + (rightClampedW - 24), Y: 12, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 76, Y: 12, Button: tea.MouseLeft})
	if rightM.lastBounds.Outer.Width != 24 {
		t.Fatalf("right width after dragging back from max = %d, want 24", rightM.lastBounds.Outer.Width)
	}

	// 4. Drag footer's EdgeTop past Y=0 (Y=24 -> Y=-20), release, and drag back to 5 rows.
	footerGrabY := footerM.lastBounds.Outer.Y
	ctr.Update(tea.MouseClickMsg{X: 50, Y: footerGrabY, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 50, Y: -20, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 50, Y: -20, Button: tea.MouseLeft})
	if footerM.lastBounds.Outer.Y <= 0 {
		t.Fatalf("expected EdgeTop to stay strictly > 0, got Outer=%+v", footerM.lastBounds.Outer)
	}
	footerClampedH := footerM.lastBounds.Outer.Height
	footerGrabY = footerM.lastBounds.Outer.Y
	ctr.Update(tea.MouseClickMsg{X: 50, Y: footerGrabY, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$bottom-h" {
		t.Fatalf("expected clamped EdgeTop handle at Y=%d to remain reachable, got (%q, %v)", footerGrabY, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: 50, Y: footerGrabY + (footerClampedH - 5), Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 50, Y: 25, Button: tea.MouseLeft})
	if footerM.lastBounds.Outer.Height != 5 {
		t.Fatalf("footer height after dragging back from max = %d, want 5", footerM.lastBounds.Outer.Height)
	}
}

func TestSplitterConsecutiveDragsWithinDoubleClickWindowDoNotReset(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": { "$left-w": "40ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "$left-w 1fr",
			"children": [
				{ "id": "left", "slot": "left", "border": "1ch" },
				{ "id": "right", "slot": "right", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "LF"}
	ctr.SetSlotModel("left", leftM)
	ctr.BindSplitter(term.Splitter{
		Target: "left",
		Edge:   term.EdgeRight,
		Var:    "$left-w",
	})
	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// First drag: 40ch -> 50ch.
	ctr.Update(tea.MouseClickMsg{X: 39, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 50 {
		t.Fatalf("left width after first drag = %d, want 50", leftM.lastBounds.Outer.Width)
	}

	// Second drag started immediately (< 400 ms after first click) must NOT reset to 40ch.
	ctr.Update(tea.MouseClickMsg{X: 49, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 50 {
		t.Fatalf("second drag click triggered unexpected double-click reset to %d, want 50", leftM.lastBounds.Outer.Width)
	}
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("expected second drag to be active, got (%q, %v)", v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 60 {
		t.Fatalf("left width after second drag = %d, want 60", leftM.lastBounds.Outer.Width)
	}

	// A genuine stationary double-click (no drag motion) at X=59 DOES reset back to 40ch.
	ctr.Update(tea.MouseClickMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseClickMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 59, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 40 {
		t.Fatalf("left width after stationary double-click = %d, want 40", leftM.lastBounds.Outer.Width)
	}
}

func TestSplitterDoesNotInterceptAdjacentUnborderedChildClicks(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": { "$left-w": "40ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "$left-w 1fr",
			"children": [
				{ "id": "left", "slot": "left", "border": "1ch" },
				{
					"id": "right-stack",
					"display": "grid",
					"rows": "10row 1fr",
					"children": [
						{ "id": "top-right", "slot": "top-right" },
						{ "id": "bot-right", "slot": "bot-right", "border": "1ch" }
					]
				}
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "LF"}
	topM := &slotRecorderModel{name: "TR"}
	botM := &slotRecorderModel{name: "BR"}
	ctr.SetSlotModel("left", leftM)
	ctr.SetSlotModel("top-right", topM)
	ctr.SetSlotModel("bot-right", botM)
	ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$left-w"})
	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// At midpoint Y=15, X=40 is bot-right's left border, whereas at Y=3, X=40 is
	// top-right's unbordered child content. Clicking (40, 3) MUST go to top-right
	// rather than starting a splitter drag!
	ctr.Update(tea.MouseClickMsg{X: 40, Y: 3, Button: tea.MouseLeft})
	if _, active := ctr.ActiveSplitter(); active {
		t.Fatal("click inside unbordered neighbor content (40, 3) unexpectedly activated splitter")
	}
	if ctr.FocusedSlot() != "top-right" {
		t.Fatalf("focused slot = %q, want top-right", ctr.FocusedSlot())
	}
	if topM.lastMouse == nil || topM.lastMouse.X != 0 || topM.lastMouse.Y != 3 {
		t.Fatalf("top-right local mouse = %+v, want (0, 3)", topM.lastMouse)
	}
	ctr.Update(tea.MouseMotionMsg{X: 55, Y: 3, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 55, Y: 3, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 40 {
		t.Fatalf("left width changed during child drag = %d, want 40", leftM.lastBounds.Outer.Width)
	}

	// Clicking (40, 18) on bot-right's actual left border DOES activate the splitter.
	ctr.Update(tea.MouseClickMsg{X: 40, Y: 18, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("click on bordered neighbor border (40, 18) did not activate splitter: (%q, %v)", v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: 50, Y: 18, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 50, Y: 18, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 50 {
		t.Fatalf("left width after border drag = %d, want 50", leftM.lastBounds.Outer.Width)
	}
}

func TestSplitterReclampsInteractiveOverrideOnViewportShrink(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": { "$left-w": "40ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "$left-w 1fr",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "columns": "1fr", "rows": "1fr 1fr" }
			],
			"children": [
				{ "id": "left", "slot": "left", "border": "1ch" },
				{ "id": "right", "slot": "right", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "LF"}
	ctr.SetSlotModel("left", leftM)
	ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$left-w"})

	// 1. At 100x30, drag left pane to 90 columns.
	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	ctr.Update(tea.MouseClickMsg{X: 39, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 89, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 89, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 90 {
		t.Fatalf("left width at 100 cols = %d, want 90", leftM.lastBounds.Outer.Width)
	}

	// 2. Shrink viewport from 100 to 80 columns: $left-w reclamps to 76ch (80 - 4)
	// so the handle stays visible and reachable instead of stranding at 90ch.
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	if leftM.lastBounds.Outer.Width != 76 {
		t.Fatalf("left width after shrinking viewport to 80 cols = %d, want 76", leftM.lastBounds.Outer.Width)
	}
	grabX := leftM.lastBounds.Outer.X + leftM.lastBounds.Outer.Width - 1
	ctr.Update(tea.MouseClickMsg{X: grabX, Y: 10, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$left-w" {
		t.Fatalf("expected reclamped handle at X=%d to be reachable after shrink, got (%q, %v)", grabX, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: grabX - 30, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: grabX - 30, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 46 {
		t.Fatalf("left width after dragging reclamped handle = %d, want 46", leftM.lastBounds.Outer.Width)
	}

	// 3. Shrink below the <50ch stacked breakpoint (40x30) and widen back to 80x30:
	// the dormant $left-w override (46ch) is preserved rather than clobbered while stacked.
	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	if leftM.lastBounds.Outer.Width != 46 {
		t.Fatalf("left width after round-trip through stacked breakpoint = %d, want 46", leftM.lastBounds.Outer.Width)
	}
}

func TestSplitterHonorsExplicitMaxCellsBelowDefaultMinCells(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": { "$left-w": "2ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "$left-w 1fr",
			"children": [
				{ "id": "left", "slot": "left", "border": "1ch" },
				{ "id": "right", "slot": "right", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "LF"}
	ctr.SetSlotModel("left", leftM)
	// Explicit MaxCells: 2 with default MinCells: 0 must never produce a 4-cell pane.
	ctr.BindSplitter(term.Splitter{
		Target:   "left",
		Edge:     term.EdgeRight,
		Var:      "$left-w",
		MaxCells: 2,
	})
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	ctr.Update(tea.MouseClickMsg{X: 1, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 25, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 25, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 2 {
		t.Fatalf("left width with MaxCells=2 = %d, want 2", leftM.lastBounds.Outer.Width)
	}
}

func TestSplitterGutterReclampsWithPrecedingFixedTracks(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": { "$w": "40ch" },
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "10ch $w 1ch 1fr",
			"children": [
				{ "id": "rail", "slot": "rail" },
				{ "id": "mid", "slot": "mid", "border": "1ch" },
				{ "id": "gutter", "slot": "gutter" },
				{ "id": "right", "slot": "right", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	midM := &slotRecorderModel{name: "MD"}
	gutterM := &slotRecorderModel{name: "GT"}
	ctr.SetSlotModel("mid", midM)
	ctr.SetSlotModel("gutter", gutterM)
	ctr.BindSplitter(term.Splitter{
		Target:  "gutter",
		Measure: "mid",
		Edge:    term.EdgeGutter,
		Axis:    term.AxisHorizontal,
		Invert:  false,
		Var:     "$w",
	})

	// At 100 columns, drag mid ($w) from 40ch (gutter at X=50) to 75ch (gutter at X=85).
	ctr.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	ctr.Update(tea.MouseClickMsg{X: 50, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 85, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 85, Y: 10, Button: tea.MouseLeft})
	if midM.lastBounds.Outer.Width != 75 || gutterM.lastBounds.Outer.X != 85 {
		t.Fatalf("at 100 cols: mid=%+v gutter=%+v, want width=75 gutter.X=85", midM.lastBounds.Outer, gutterM.lastBounds.Outer)
	}

	// Shrink viewport to 80 columns: accounting for the 10ch preceding rail and 4-cell
	// default reserve, $w reclamps to 66ch so gutter lands at X=76 (< 80) and stays reachable.
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if midM.lastBounds.Outer.Width != 66 || gutterM.lastBounds.Outer.X != 76 || !gutterM.lastBounds.Visible {
		t.Fatalf("at 80 cols: mid=%+v gutter=%+v (vis=%v), want width=66 gutter.X=76 visible",
			midM.lastBounds.Outer, gutterM.lastBounds.Outer, gutterM.lastBounds.Visible)
	}

	ctr.Update(tea.MouseClickMsg{X: gutterM.lastBounds.Outer.X, Y: 10, Button: tea.MouseLeft})
	if v, active := ctr.ActiveSplitter(); !active || v != "$w" {
		t.Fatalf("expected reclamped gutter at X=%d to be reachable, got (%q, %v)", gutterM.lastBounds.Outer.X, v, active)
	}
	ctr.Update(tea.MouseMotionMsg{X: gutterM.lastBounds.Outer.X - 36, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 40, Y: 10, Button: tea.MouseLeft})
	if midM.lastBounds.Outer.Width != 30 {
		t.Fatalf("mid width after dragging reclamped gutter = %d, want 30", midM.lastBounds.Outer.Width)
	}
}

func TestSplitterBreakpointPrefixVarNameDoesNotClobberDormantOverride(t *testing.T) {
	const specJSON = `{
		"ntlayout": "1",
		"vars": {
			"$w": "40ch",
			"$w-small": "20ch"
		},
		"root": {
			"display": "grid",
			"width": "100%",
			"height": "100%",
			"columns": "$w 1fr",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "columns": "$w-small 1fr" }
			],
			"children": [
				{ "id": "left", "slot": "left", "border": "1ch" },
				{ "id": "right", "slot": "right", "border": "1ch" }
			]
		}
	}`

	doc, err := spec.ParseJSON([]byte(specJSON))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "LF"}
	ctr.SetSlotModel("left", leftM)
	ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$w"})

	// Drag $w to 46ch at 80 columns.
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	ctr.Update(tea.MouseClickMsg{X: 39, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 45, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 45, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 46 {
		t.Fatalf("left width at 80 cols = %d, want 46", leftM.lastBounds.Outer.Width)
	}

	// Shrink to 40 columns (activates "$w-small 1fr" -> 20ch), attempt to drag the
	// border 5 columns while $w-small is in control, then widen back to 80:
	// "$w" is inactive under the breakpoint so the drag must not activate or overwrite $w (46ch).
	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if leftM.lastBounds.Outer.Width != 20 {
		t.Fatalf("left width under $w-small breakpoint = %d, want 20", leftM.lastBounds.Outer.Width)
	}
	ctr.Update(tea.MouseClickMsg{X: 19, Y: 10, Button: tea.MouseLeft})
	if _, active := ctr.ActiveSplitter(); active {
		t.Fatal("expected $w splitter to disable while breakpoint substitutes $w-small")
	}
	ctr.Update(tea.MouseMotionMsg{X: 24, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 24, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 20 {
		t.Fatalf("left width changed during disabled breakpoint drag = %d, want 20", leftM.lastBounds.Outer.Width)
	}

	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if leftM.lastBounds.Outer.Width != 46 {
		t.Fatalf("left width after breakpoint round-trip = %d, want 46", leftM.lastBounds.Outer.Width)
	}
}

func TestSplitterFlexBasisLiveDragAndReclamp(t *testing.T) {
	const raw = `{
		"ntlayout": "1",
		"vars": { "$w": "20ch" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"children": [
				{
					"id": "left",
					"slot": "left",
					"border": "1ch",
					"flex-shrink": 0,
					"flex-basis": "$w"
				},
				{
					"id": "right",
					"slot": "right",
					"border": "1ch",
					"flex-grow": 1
				}
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "L"}
	rightM := &slotRecorderModel{name: "R"}
	ctr.SetSlotModel("left", leftM)
	ctr.SetSlotModel("right", rightM)
	ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$w", Default: "20ch"})

	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if leftM.lastBounds.Outer.Width != 20 || rightM.lastBounds.Outer.Width != 60 {
		t.Fatalf("initial widths: left=%d right=%d, want 20 and 60", leftM.lastBounds.Outer.Width, rightM.lastBounds.Outer.Width)
	}

	// Drag 5 columns right (20ch -> 25ch): must live-update Style.FlexBasis and resize pane.
	ctr.Update(tea.MouseClickMsg{X: 19, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 24, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 24, Y: 10, Button: tea.MouseLeft})
	if got, _ := ctr.Tree().Var("$w"); got != "25ch" {
		t.Fatalf("$w after drag = %q, want 25ch", got)
	}
	if leftM.lastBounds.Outer.Width != 25 || rightM.lastBounds.Outer.Width != 55 {
		t.Fatalf("widths after flex-basis drag: left=%d right=%d, want 25 and 55", leftM.lastBounds.Outer.Width, rightM.lastBounds.Outer.Width)
	}

	// Drag out to 70ch, then shrink viewport to 50 cols -> reclamps $w to 46ch (50 - 4).
	ctr.Update(tea.MouseClickMsg{X: 24, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseMotionMsg{X: 69, Y: 10, Button: tea.MouseLeft})
	ctr.Update(tea.MouseReleaseMsg{X: 69, Y: 10, Button: tea.MouseLeft})
	if leftM.lastBounds.Outer.Width != 70 {
		t.Fatalf("left width at 70ch = %d, want 70", leftM.lastBounds.Outer.Width)
	}

	ctr.Update(tea.WindowSizeMsg{Width: 50, Height: 24})
	if got, _ := ctr.Tree().Var("$w"); got != "46ch" {
		t.Fatalf("reclamped $w = %q, want 46ch", got)
	}
	if leftM.lastBounds.Outer.Width != 46 || rightM.lastBounds.Outer.Width != 4 {
		t.Fatalf("reclamped widths at 50 cols: left=%d right=%d, want 46 and 4", leftM.lastBounds.Outer.Width, rightM.lastBounds.Outer.Width)
	}
}

func TestSplitterFlexBreakpointIdenticalVarValues(t *testing.T) {
	for _, prop := range []string{"width", "flex-basis"} {
		t.Run(prop, func(t *testing.T) {
			raw := fmt.Sprintf(`{
				"ntlayout": "1",
				"vars": { "$w": "20ch", "$small": "20ch" },
				"root": {
					"display": "flex",
					"width": "100%%",
					"height": "100%%",
					"children": [
						{
							"id": "left",
							"slot": "left",
							"border": "1ch",
							"flex-shrink": 0,
							%q: "$w",
							"breakpoints": [
								{ "when": { "max-width": "50ch" }, %q: "$small" }
							]
						},
						{
							"id": "right",
							"slot": "right",
							"border": "1ch",
							"flex-grow": 1
						}
					]
				}
			}`, prop, prop)

			// Case 1: Only $w splitter is bound. At 40 cols (where $small is active and both
			// $w and $small resolve to 20ch), dragging must NOT activate $w or overwrite it.
			t.Run("single-var-disabled-under-breakpoint", func(t *testing.T) {
				doc, err := spec.ParseJSON([]byte(raw))
				if err != nil {
					t.Fatalf("ParseJSON: %v", err)
				}
				ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
				if err != nil {
					t.Fatalf("NewContainerFromSpec: %v", err)
				}
				leftM := &slotRecorderModel{name: "L"}
				ctr.SetSlotModel("left", leftM)
				ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$w"})

				ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
				if leftM.lastBounds.Outer.Width != 20 {
					t.Fatalf("left width at 40 cols = %d, want 20", leftM.lastBounds.Outer.Width)
				}
				ctr.Update(tea.MouseClickMsg{X: 19, Y: 10, Button: tea.MouseLeft})
				if _, active := ctr.ActiveSplitter(); active {
					t.Fatal("expected $w splitter to stay inactive when breakpoint substitutes $small (both 20ch)")
				}
				ctr.Update(tea.MouseMotionMsg{X: 24, Y: 10, Button: tea.MouseLeft})
				ctr.Update(tea.MouseReleaseMsg{X: 24, Y: 10, Button: tea.MouseLeft})
				if got, _ := ctr.Tree().Var("$w"); got != "20ch" {
					t.Fatalf("$w was overwritten to %q, want 20ch", got)
				}

				ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				if leftM.lastBounds.Outer.Width != 20 {
					t.Fatalf("left width at 80 cols = %d, want 20", leftM.lastBounds.Outer.Width)
				}
			})

			// Case 2: Both $w and $small splitters are bound ($w registered first). At 40 cols
			// (both 20ch), dragging must select $small (index 1) and preserve $w untouched.
			t.Run("paired-splitters-select-active-var", func(t *testing.T) {
				doc, err := spec.ParseJSON([]byte(raw))
				if err != nil {
					t.Fatalf("ParseJSON: %v", err)
				}
				ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
				if err != nil {
					t.Fatalf("NewContainerFromSpec: %v", err)
				}
				leftM := &slotRecorderModel{name: "L"}
				ctr.SetSlotModel("left", leftM)
				ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$w"})
				ctr.BindSplitter(term.Splitter{Target: "left", Edge: term.EdgeRight, Var: "$small"})

				ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
				ctr.Update(tea.MouseClickMsg{X: 19, Y: 10, Button: tea.MouseLeft})
				if varName, active := ctr.ActiveSplitter(); !active || varName != "$small" {
					t.Fatalf("active splitter at 40 cols = (%q, %v), want $small", varName, active)
				}
				ctr.Update(tea.MouseMotionMsg{X: 24, Y: 10, Button: tea.MouseLeft})
				ctr.Update(tea.MouseReleaseMsg{X: 24, Y: 10, Button: tea.MouseLeft})
				if leftM.lastBounds.Outer.Width != 25 {
					t.Fatalf("left width under $small drag = %d, want 25", leftM.lastBounds.Outer.Width)
				}
				if gotW, _ := ctr.Tree().Var("$w"); gotW != "20ch" {
					t.Fatalf("$w after $small drag = %q, want 20ch", gotW)
				}
				if gotSmall, _ := ctr.Tree().Var("$small"); gotSmall != "25ch" {
					t.Fatalf("$small after drag = %q, want 25ch", gotSmall)
				}

				// Widen to 80 cols -> $w (still 20ch) takes over; drag $w to 35ch without touching $small.
				ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				if leftM.lastBounds.Outer.Width != 20 {
					t.Fatalf("left width at 80 cols = %d, want 20", leftM.lastBounds.Outer.Width)
				}
				ctr.Update(tea.MouseClickMsg{X: 19, Y: 10, Button: tea.MouseLeft})
				if varName, active := ctr.ActiveSplitter(); !active || varName != "$w" {
					t.Fatalf("active splitter at 80 cols = (%q, %v), want $w", varName, active)
				}
				ctr.Update(tea.MouseMotionMsg{X: 34, Y: 10, Button: tea.MouseLeft})
				ctr.Update(tea.MouseReleaseMsg{X: 34, Y: 10, Button: tea.MouseLeft})
				if leftM.lastBounds.Outer.Width != 35 {
					t.Fatalf("left width after $w drag = %d, want 35", leftM.lastBounds.Outer.Width)
				}
				if gotSmall, _ := ctr.Tree().Var("$small"); gotSmall != "25ch" {
					t.Fatalf("$small after $w drag = %q, want 25ch", gotSmall)
				}

				// Shrink back to 40 cols -> $small (25ch) resumes.
				ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
				if leftM.lastBounds.Outer.Width != 25 {
					t.Fatalf("left width returning to 40 cols = %d, want 25", leftM.lastBounds.Outer.Width)
				}
			})
		})
	}
}

func TestUnitPolicyPreservedAcrossResizeBreakpointsAndSetVar(t *testing.T) {
	const raw = `{
		"ntlayout": "1",
		"vars": { "$pad": "16px", "$w": "160px" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"padding": "16px $pad",
			"breakpoints": [
				{ "when": { "max-width": "320px" }, "padding": "32px $pad" }
			],
			"children": [
				{
					"id": "left",
					"slot": "left",
					"flex-shrink": 0,
					"flex-basis": "$w"
				},
				{
					"id": "right",
					"slot": "right",
					"flex-grow": 1
				}
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	policy := term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8, PxPerRow: 16}
	ctr, err := term.NewContainerFromSpec(doc, policy)
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	leftM := &slotRecorderModel{name: "L"}
	rightM := &slotRecorderModel{name: "R"}
	ctr.SetSlotModel("left", leftM)
	ctr.SetSlotModel("right", rightM)

	// 1. Construction (before any Resize): horizontal padding = 16px / 8 = 2 cells;
	// vertical padding = 16px / 16 = 1 row; left width = 160px / 8 = 20 cells.
	s0 := term.Solve(ctr.Tree(), ctr.Root(), 80, 24)
	rootBox0, _ := s0.Box(ctr.Root())
	if rootBox0.Content.X != 2 || rootBox0.Content.Width != 76 || rootBox0.Content.Y != 1 || rootBox0.Content.Height != 22 {
		t.Fatalf("construction root Content = %+v, want {X:2 Y:1 Width:76 Height:22}", rootBox0.Content)
	}

	// 2. First resize (80x24 > 320px/8=40ch): horizontal padding must stay 2 cells, left width 20 cells.
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	rootBox1, _ := ctr.Solved().Box(ctr.Root())
	if rootBox1.Content.X != 2 || rootBox1.Content.Width != 76 || rootBox1.Content.Y != 1 || rootBox1.Content.Height != 22 {
		t.Fatalf("first resize root Content = %+v, want {X:2 Y:1 Width:76 Height:22}", rootBox1.Content)
	}
	if leftM.lastBounds.Outer.X != 2 || leftM.lastBounds.Outer.Width != 20 {
		t.Fatalf("first resize left Outer = %+v, want X=2 Width=20", leftM.lastBounds.Outer)
	}

	// 3. Set $pad to 24px and $w to 240px: horizontal padding = 24px / 8 = 3 cells, left width = 30 cells.
	if _, err := ctr.SetVar("$pad", "24px"); err != nil {
		t.Fatalf("SetVar($pad=24px): %v", err)
	}
	if _, err := ctr.SetVar("$w", "240px"); err != nil {
		t.Fatalf("SetVar($w=240px): %v", err)
	}
	rootBox2, _ := ctr.Solved().Box(ctr.Root())
	if rootBox2.Content.X != 3 || rootBox2.Content.Width != 74 || rootBox2.Content.Y != 1 || rootBox2.Content.Height != 22 {
		t.Fatalf("after SetVar(24px) root Content = %+v, want {X:3 Y:1 Width:74 Height:22}", rootBox2.Content)
	}
	if leftM.lastBounds.Outer.X != 3 || leftM.lastBounds.Outer.Width != 30 {
		t.Fatalf("after SetVar(240px) left Outer = %+v, want X=3 Width=30", leftM.lastBounds.Outer)
	}

	// 4. Shrink to 40x24 (<= 320px / 8 = 40ch): breakpoint sets "padding": "32px $pad" ->
	// vertical padding = 32px / 16 = 2 rows, horizontal padding = 24px / 8 = 3 cells.
	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	rootBox3, _ := ctr.Solved().Box(ctr.Root())
	if rootBox3.Content.X != 3 || rootBox3.Content.Width != 34 || rootBox3.Content.Y != 2 || rootBox3.Content.Height != 20 {
		t.Fatalf("narrow px-breakpoint root Content = %+v, want {X:3 Y:2 Width:34 Height:20}", rootBox3.Content)
	}

	// 5. DefaultUnitPolicy() must reject SetVar with unconfigured px and keep the previous variable intact.
	defDoc, err := spec.ParseJSON([]byte(`{
		"ntlayout": "1",
		"vars": { "$pad": "2ch" },
		"root": { "display": "flex", "padding": "1row $pad" }
	}`))
	if err != nil {
		t.Fatalf("ParseJSON(defDoc): %v", err)
	}
	defCtr, err := term.NewContainerFromSpec(defDoc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec(defDoc): %v", err)
	}
	if _, err := defCtr.SetVar("$pad", "24px"); err == nil {
		t.Fatal("expected *ntlayout.UnitError when setting px var under DefaultUnitPolicy")
	} else {
		var uerr *ntlayout.UnitError
		if !errors.As(err, &uerr) || uerr.Unit != "px" {
			t.Fatalf("got %T (%v), want *ntlayout.UnitError(px)", err, err)
		}
	}
	if got, _ := defCtr.Tree().Var("$pad"); got != "2ch" {
		t.Fatalf("$pad after rejected SetVar = %q, want 2ch", got)
	}
}

func TestSetVarAtomicRollbackNewAndExistingVars(t *testing.T) {
	t.Run("newly-introduced-invalid-var-deleted", func(t *testing.T) {
		doc, err := spec.ParseJSON([]byte(`{
			"ntlayout": "1",
			"vars": { "$pad": "2ch" },
			"root": {
				"display": "flex",
				"width": "100%",
				"height": "100%",
				"padding": "1row $pad"
			}
		}`))
		if err != nil {
			t.Fatalf("ParseJSON: %v", err)
		}
		ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
		if err != nil {
			t.Fatalf("NewContainerFromSpec: %v", err)
		}
		ctr.Resize(40, 10)

		if _, err := ctr.SetVar("$brand_new", "12pt"); err == nil {
			t.Fatal("expected *ntlayout.UnitError for $brand_new=12pt")
		}
		if _, exists := ctr.Tree().Var("$brand_new"); exists {
			t.Fatal("expected rejected newly introduced $brand_new to be deleted from tree")
		}

		if _, err := ctr.SetVar("not_a_var", "2ch"); err == nil {
			t.Fatal("expected *ntlayout.VarError for invalid variable name")
		}
		if _, exists := ctr.Tree().Var("not_a_var"); exists {
			t.Fatal("expected rejected invalid variable name to be deleted from tree")
		}

		// Subsequent valid update must succeed cleanly.
		if _, err := ctr.SetVar("$pad", "5ch"); err != nil {
			t.Fatalf("subsequent valid SetVar($pad=5ch) failed: %v", err)
		}
		rootBox, _ := ctr.Solved().Box(ctr.Root())
		if rootBox.Content.X != 5 || rootBox.Content.Width != 30 {
			t.Fatalf("root Content after $pad=5ch = %+v, want X=5 Width=30", rootBox.Content)
		}
	})

	t.Run("existing-var-rejected-mid-tree-leaves-zero-partial-updates", func(t *testing.T) {
		negDoc, err := spec.ParseJSON([]byte(`{
			"ntlayout": "1",
			"vars": { "$x": "2ch" },
			"root": {
				"display": "flex",
				"width": "100%",
				"height": "100%",
				"children": [
					{ "id": "first", "slot": "first", "margin": "0 $x", "width": "10ch", "height": "4row" },
					{ "id": "second", "slot": "second", "padding": "0 $x", "width": "10ch", "height": "4row" }
				]
			}
		}`))
		if err != nil {
			t.Fatalf("ParseJSON(negDoc): %v", err)
		}
		ctr, err := term.NewContainerFromSpec(negDoc, term.DefaultUnitPolicy())
		if err != nil {
			t.Fatalf("NewContainerFromSpec: %v", err)
		}
		ctr.Resize(60, 10)
		firstID, _ := ctr.NodeByID("first")

		// "-3ch" is valid in vars and valid on first's margin, and fails on second's padding.
		if _, err := ctr.SetVar("$x", "-3ch"); err == nil {
			t.Fatal("expected error when setting negative $x referenced by padding")
		}
		if got, _ := ctr.Tree().Var("$x"); got != "2ch" {
			t.Fatalf("$x after failed SetVar = %q, want 2ch", got)
		}
		if gotMargin := ctr.Tree().Style(firstID).Margin.Left; gotMargin != ntlayout.Ch(2) {
			t.Fatalf("first.Margin.Left partially mutated to %+v, want 2ch", gotMargin)
		}
		firstBox, _ := ctr.Solved().Box(firstID)
		if firstBox.Outer.X != 2 {
			t.Fatalf("first.Outer.X = %d, want 2", firstBox.Outer.X)
		}

		// Also test asymmetric UnitPolicy (PxPerCol=8, PxPerRow=0) where first ("width": "$x")
		// succeeds scaling "16px" horizontally while second ("height": "$x") rejects "16px" vertically.
		axisDoc, err := spec.ParseJSON([]byte(`{
			"ntlayout": "1",
			"vars": { "$x": "4" },
			"root": {
				"display": "flex",
				"width": "100%",
				"height": "100%",
				"children": [
					{ "id": "first", "slot": "first", "width": "$x", "height": "4row" },
					{ "id": "second", "slot": "second", "width": "10ch", "height": "$x" }
				]
			}
		}`))
		if err != nil {
			t.Fatalf("ParseJSON(axisDoc): %v", err)
		}
		axisCtr, err := term.NewContainerFromSpec(axisDoc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8})
		if err != nil {
			t.Fatalf("NewContainerFromSpec(axisDoc): %v", err)
		}
		axisCtr.Resize(60, 10)
		axisFirstID, _ := axisCtr.NodeByID("first")

		if _, err := axisCtr.SetVar("$x", "24px"); err == nil {
			t.Fatal("expected *ntlayout.UnitError on vertical height=$x with PxPerRow=0")
		}
		if gotW := axisCtr.Tree().Style(axisFirstID).Size.Width; gotW != ntlayout.Length(4) {
			t.Fatalf("axisFirst.Size.Width partially mutated to %+v, want 4", gotW)
		}
		if _, err := axisCtr.SetVar("$x", "6"); err != nil {
			t.Fatalf("subsequent valid SetVar($x=6) failed: %v", err)
		}
		axisFirstBox, _ := axisCtr.Solved().Box(axisFirstID)
		if axisFirstBox.Outer.Width != 6 {
			t.Fatalf("axisFirst.Outer.Width = %d, want 6", axisFirstBox.Outer.Width)
		}
	})
}

func TestFlexBasisLiteralPxRescalesOnParentDirectionBreakpoint(t *testing.T) {
	const raw = `{
		"ntlayout": "1",
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"flex-direction": "row",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "flex-direction": "column" }
			],
			"children": [
				{
					"id": "pane",
					"slot": "pane",
					"flex-shrink": 0,
					"flex-basis": "160px"
				},
				{
					"id": "rest",
					"slot": "rest",
					"flex-grow": 1
				}
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	// 8x16 pixel cells: 160px = 20 columns in row mode, 10 rows in column mode.
	ctr, err := term.NewContainerFromSpec(doc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8, PxPerRow: 16})
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	paneM := &slotRecorderModel{name: "P"}
	ctr.SetSlotModel("pane", paneM)

	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if paneM.lastBounds.Outer.Width != 20 || paneM.lastBounds.Outer.Height != 24 {
		t.Fatalf("row mode pane Outer = %+v, want 20x24", paneM.lastBounds.Outer)
	}

	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if paneM.lastBounds.Outer.Width != 40 || paneM.lastBounds.Outer.Height != 10 {
		t.Fatalf("column mode pane Outer = %+v, want 40x10 (160px / 16px = 10 rows)", paneM.lastBounds.Outer)
	}

	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if paneM.lastBounds.Outer.Width != 20 || paneM.lastBounds.Outer.Height != 24 {
		t.Fatalf("restored row mode pane Outer = %+v, want 20x24", paneM.lastBounds.Outer)
	}

	serialized, err := spec.MarshalTreeJSON(ctr.Tree(), ctr.Root())
	if err != nil {
		t.Fatalf("MarshalTreeJSON: %v", err)
	}
	if !strings.Contains(string(serialized), `"flex-basis": "160px"`) {
		t.Fatalf("expected unscaled BaseStyle 160px preserved in serialized spec, got:\n%s", serialized)
	}
}

func TestSetVarRejectsInvalidValuesReferencedOnlyByInactiveBreakpoints(t *testing.T) {
	const raw = `{
		"ntlayout": "1",
		"vars": { "$pad": "2ch" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{
					"when": { "max-width": "50ch" },
					"flex-direction": "column",
					"padding": "1row $pad"
				}
			],
			"children": [
				{ "id": "top", "slot": "top", "flex-grow": 1 },
				{ "id": "bot", "slot": "bot", "flex-grow": 1 }
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	topM := &slotRecorderModel{name: "T"}
	botM := &slotRecorderModel{name: "B"}
	ctr.SetSlotModel("top", topM)
	ctr.SetSlotModel("bot", botM)

	// Reject before initial Resize (RebindVars path):
	if _, err := ctr.SetVar("$pad", "-3ch"); err == nil {
		t.Fatal("expected SetVar($pad=-3ch) before Resize to fail against dormant padding breakpoint")
	}

	// Wide 80x24 viewport (narrow breakpoint inactive):
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if topM.lastBounds.Outer.Width != 40 || botM.lastBounds.Outer.X != 40 {
		t.Fatalf("wide layout mismatch: top=%+v bot=%+v", topM.lastBounds.Outer, botM.lastBounds.Outer)
	}

	// Reject negative padding and unconfigured px units while breakpoint is inactive:
	if _, err := ctr.SetVar("$pad", "-3ch"); err == nil {
		t.Fatal("expected SetVar($pad=-3ch) at 80 cols to fail against inactive padding breakpoint")
	}
	if _, err := ctr.SetVar("$pad", "16px"); err == nil {
		t.Fatal("expected SetVar($pad=16px) under DefaultUnitPolicy to fail against inactive breakpoint")
	}
	if got, _ := ctr.Tree().Var("$pad"); got != "2ch" {
		t.Fatalf("$pad after rejected updates = %q, want 2ch", got)
	}

	// Shrinking to 40x24 must activate the narrow column + padding layout cleanly:
	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if topM.lastBounds.Outer.X != 2 || topM.lastBounds.Outer.Width != 36 || topM.lastBounds.Outer.Y != 1 {
		t.Fatalf("narrow top bounds = %+v, want X=2 Y=1 Width=36", topM.lastBounds.Outer)
	}
	if botM.lastBounds.Outer.X != 2 || botM.lastBounds.Outer.Y <= topM.lastBounds.Outer.Y {
		t.Fatalf("expected narrow column layout for bot, got top=%+v bot=%+v", topM.lastBounds.Outer, botM.lastBounds.Outer)
	}

	// Also reject horizontal-only px policy when an inactive parent breakpoint flips flex-direction to column.
	axisDoc, err := spec.ParseJSON([]byte(`{
		"ntlayout": "1",
		"vars": { "$b": "4" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "flex-direction": "column" }
			],
			"children": [
				{ "id": "pane", "slot": "pane", "flex-shrink": 0, "flex-basis": "$b" },
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`))
	if err != nil {
		t.Fatalf("ParseJSON(axisDoc): %v", err)
	}
	axisCtr, err := term.NewContainerFromSpec(axisDoc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(axisDoc): %v", err)
	}
	axisCtr.Resize(80, 24)
	if _, err := axisCtr.SetVar("$b", "16px"); err == nil {
		t.Fatal("expected *ntlayout.UnitError when inactive column breakpoint requires vertical PxPerRow")
	}

	// Reverse transition: vertical-only px policy (PxPerRow=16, PxPerCol=0) while the narrow
	// column breakpoint IS active (40x24) must still reject "$b": "16px" because the base row
	// layout requires horizontal PxPerCol, preserving restoration of the base row layout at 80x24.
	revCtr, err := term.NewContainerFromSpec(axisDoc, term.UnitPolicy{CellAspect: 0.5, PxPerRow: 16})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(revCtr): %v", err)
	}
	revPaneM := &slotRecorderModel{name: "P"}
	revCtr.SetSlotModel("pane", revPaneM)
	revCtr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if revPaneM.lastBounds.Outer.Height != 4 || revPaneM.lastBounds.Outer.Width != 40 {
		t.Fatalf("active column pane Outer = %+v, want 40x4", revPaneM.lastBounds.Outer)
	}
	if _, err := revCtr.SetVar("$b", "16px"); err == nil {
		t.Fatal("expected *ntlayout.UnitError when active column breakpoint lacks horizontal PxPerCol for base row layout")
	}
	revCtr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if revPaneM.lastBounds.Outer.Width != 4 || revPaneM.lastBounds.Outer.Height != 24 {
		t.Fatalf("restored base row pane Outer = %+v, want 4x24", revPaneM.lastBounds.Outer)
	}
}

func TestRepeatedValidateAndScaleTreePreservesActiveBreakpoints(t *testing.T) {
	const raw = `{
		"ntlayout": "1",
		"vars": { "$w": "160px", "$small": "80px" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"children": [
				{
					"id": "pane",
					"slot": "pane",
					"flex-shrink": 0,
					"width": "$w",
					"breakpoints": [
						{ "when": { "max-width": "50ch" }, "width": "$small" }
					]
				},
				{
					"id": "rest",
					"slot": "rest",
					"flex-grow": 1
				}
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	policy := term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8, PxPerRow: 16}
	ctr, err := term.NewContainerFromSpec(doc, policy)
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	paneID, _ := ctr.NodeByID("pane")

	// Resize to 40x24 -> narrow breakpoint ($small = 80px / 8 = 10 cells) is active.
	ctr.Resize(40, 24)
	b1, _ := ctr.Solved().Box(paneID)
	if b1.Outer.Width != 10 {
		t.Fatalf("initial narrow pane width = %d, want 10", b1.Outer.Width)
	}
	if got := ctr.Tree().Meta(paneID).ActiveVarRefs["width"]; got != "$small" {
		t.Fatalf("initial ActiveVarRefs[width] = %q, want $small", got)
	}

	// Re-running ValidateAndScaleTree with the same policy must keep the 10-cell narrow
	// breakpoint active rather than restoring base 20-cell dimensions.
	if err := term.ValidateAndScaleTree(ctr.Tree(), ctr.Root(), policy); err != nil {
		t.Fatalf("repeated ValidateAndScaleTree(same policy): %v", err)
	}
	b2, _ := term.Solve(ctr.Tree(), ctr.Root(), 40, 24).Box(paneID)
	if b2.Outer.Width != 10 {
		t.Fatalf("pane width after repeated ValidateAndScaleTree = %d, want 10", b2.Outer.Width)
	}
	if got := ctr.Tree().Meta(paneID).ActiveVarRefs["width"]; got != "$small" {
		t.Fatalf("ActiveVarRefs[width] after repeated ValidateAndScaleTree = %q, want $small", got)
	}

	// Re-running ValidateAndScaleTree with a new policy (16px/col) must re-scale the active
	// narrow breakpoint (80px / 16 = 5 cells) while preserving ActiveVarRefs.
	if err := term.ValidateAndScaleTree(ctr.Tree(), ctr.Root(), term.UnitPolicy{CellAspect: 0.5, PxPerCol: 16, PxPerRow: 16}); err != nil {
		t.Fatalf("ValidateAndScaleTree(16px/col): %v", err)
	}
	b3, _ := term.Solve(ctr.Tree(), ctr.Root(), 40, 24).Box(paneID)
	if b3.Outer.Width != 5 {
		t.Fatalf("pane width after 16px/col re-scale = %d, want 5", b3.Outer.Width)
	}
	if got := ctr.Tree().Meta(paneID).ActiveVarRefs["width"]; got != "$small" {
		t.Fatalf("ActiveVarRefs[width] after 16px/col re-scale = %q, want $small", got)
	}

	// Explicit unitScale callback passed to EvaluateBreakpoints must also survive repeated
	// ValidateAndScaleTree calls (here customScale maps "50ch" -> 75 so 60x24 stays narrow = 10 cells).
	cbTree, cbRoot, cbSlots, err := spec.BuildTree(doc)
	if err != nil {
		t.Fatalf("BuildTree(cbTree): %v", err)
	}
	if err := term.ValidateAndScaleTree(cbTree, cbRoot, policy); err != nil {
		t.Fatalf("initial ValidateAndScaleTree(cbTree): %v", err)
	}
	customScale := func(d ntlayout.Dimension, _ bool) float32 { return d.Value * 1.5 }
	if err := spec.EvaluateBreakpoints(cbTree, cbRoot, ntlayout.NewSize[float32](60, 24), customScale); err != nil {
		t.Fatalf("EvaluateBreakpoints(customScale): %v", err)
	}
	cbPaneID := cbSlots["pane"][0]
	if b, _ := term.Solve(cbTree, cbRoot, 60, 24).Box(cbPaneID); b.Outer.Width != 10 {
		t.Fatalf("pane width with customScale before re-validate = %d, want 10", b.Outer.Width)
	}
	if err := term.ValidateAndScaleTree(cbTree, cbRoot, policy); err != nil {
		t.Fatalf("repeated ValidateAndScaleTree(cbTree): %v", err)
	}
	if b, _ := term.Solve(cbTree, cbRoot, 60, 24).Box(cbPaneID); b.Outer.Width != 10 {
		t.Fatalf("pane width with customScale after repeated ValidateAndScaleTree = %d, want 10", b.Outer.Width)
	}
}

func TestFlexDisplayNoneBreakpointAsymmetricUnitPolicy(t *testing.T) {
	// Horizontal Flex container switching to display:none must not require vertical PxPerRow.
	const horizRaw = `{
		"ntlayout": "1",
		"vars": { "$b": "16px" },
		"root": {
			"display": "flex",
			"flex-direction": "row",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "display": "none" }
			],
			"children": [
				{ "id": "fixed", "slot": "fixed", "flex-shrink": 0, "flex-basis": "16px" },
				{ "id": "dyn", "slot": "dyn", "flex-shrink": 0, "flex-basis": "$b" },
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`
	horizDoc, err := spec.ParseJSON([]byte(horizRaw))
	if err != nil {
		t.Fatalf("ParseJSON(horiz): %v", err)
	}
	horizCtr, err := term.NewContainerFromSpec(horizDoc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(horiz -> display:none with PxPerCol=8): %v", err)
	}
	fixedID, _ := horizCtr.NodeByID("fixed")
	dynID, _ := horizCtr.NodeByID("dyn")

	horizCtr.Resize(80, 24)
	if b, ok := horizCtr.Solved().Box(fixedID); !ok || b.Outer.Width != 2 {
		t.Fatalf("80x24 fixed box = %+v (ok=%v), want visible width 2", b, ok)
	}
	if b, ok := horizCtr.Solved().Box(dynID); !ok || b.Outer.Width != 2 {
		t.Fatalf("80x24 dyn box = %+v (ok=%v), want visible width 2", b, ok)
	}

	horizCtr.Resize(40, 24)
	if b, ok := horizCtr.Solved().Box(dynID); ok {
		t.Fatalf("40x24 dyn box = %+v, want omitted under display:none", b)
	}
	if _, err := horizCtr.SetVar("$b", "24px"); err != nil {
		t.Fatalf("SetVar($b=24px) while display:none active: %v", err)
	}

	horizCtr.Resize(80, 24)
	if b, ok := horizCtr.Solved().Box(dynID); !ok || b.Outer.Width != 3 {
		t.Fatalf("restored 80x24 dyn box = %+v (ok=%v), want visible width 3", b, ok)
	}
	if _, err := horizCtr.SetVar("$b", "32px"); err != nil {
		t.Fatalf("SetVar($b=32px) while flex row active: %v", err)
	}
	if b, ok := horizCtr.Solved().Box(dynID); !ok || b.Outer.Width != 4 {
		t.Fatalf("updated 80x24 dyn box = %+v (ok=%v), want visible width 4", b, ok)
	}

	// Symmetric vertical Flex container switching to display:none must not require horizontal PxPerCol.
	const vertRaw = `{
		"ntlayout": "1",
		"vars": { "$b": "32px" },
		"root": {
			"display": "flex",
			"flex-direction": "column",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "max-width": "50ch" }, "display": "none" }
			],
			"children": [
				{ "id": "fixed", "slot": "fixed", "flex-shrink": 0, "flex-basis": "32px" },
				{ "id": "dyn", "slot": "dyn", "flex-shrink": 0, "flex-basis": "$b" },
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`
	vertDoc, err := spec.ParseJSON([]byte(vertRaw))
	if err != nil {
		t.Fatalf("ParseJSON(vert): %v", err)
	}
	vertCtr, err := term.NewContainerFromSpec(vertDoc, term.UnitPolicy{CellAspect: 0.5, PxPerRow: 16})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(vert -> display:none with PxPerRow=16): %v", err)
	}
	vDynID, _ := vertCtr.NodeByID("dyn")
	vertCtr.Resize(80, 24)
	if b, ok := vertCtr.Solved().Box(vDynID); !ok || b.Outer.Height != 2 {
		t.Fatalf("80x24 vertical dyn box = %+v (ok=%v), want visible height 2", b, ok)
	}
	vertCtr.Resize(40, 24)
	if _, err := vertCtr.SetVar("$b", "48px"); err != nil {
		t.Fatalf("SetVar($b=48px) while vertical container hidden: %v", err)
	}
	vertCtr.Resize(80, 24)
	if b, ok := vertCtr.Solved().Box(vDynID); !ok || b.Outer.Height != 3 {
		t.Fatalf("restored 80x24 vertical dyn box = %+v (ok=%v), want visible height 3", b, ok)
	}
}

func TestOverlappingBreakpointsEffectiveFlexAxisValidation(t *testing.T) {
	// Overlapping breakpoints independently setting display:flex (<=60ch) and
	// flex-direction:column (<=40ch) on a non-flex base style combine into a vertical
	// Flexbox container at <=40ch, so horizontal-only PxPerCol must reject px flex-basis.
	const overlapVarRaw = `{
		"ntlayout": "1",
		"vars": { "$b": "4" },
		"root": {
			"display": "block",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "max-width": "60ch" }, "display": "flex" },
				{ "when": { "max-width": "40ch" }, "flex-direction": "column" }
			],
			"children": [
				{ "id": "pane", "slot": "pane", "flex-shrink": 0, "flex-basis": "$b" },
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`
	overlapDoc, err := spec.ParseJSON([]byte(overlapVarRaw))
	if err != nil {
		t.Fatalf("ParseJSON(overlapVar): %v", err)
	}
	policy := term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8}
	ctr, err := term.NewContainerFromSpec(overlapDoc, policy)
	if err != nil {
		t.Fatalf("NewContainerFromSpec(overlapVar): %v", err)
	}
	paneM := &slotRecorderModel{name: "P"}
	ctr.SetSlotModel("pane", paneM)

	// RebindVars path (before any Resize) must also reject "$b": "16px".
	var unitErr *ntlayout.UnitError
	if _, err := ctr.SetVar("$b", "16px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("pre-resize SetVar($b=16px) err = %v, want *ntlayout.UnitError(px)", err)
	}

	// At 80x24 (both breakpoints inactive, display:block), SetVar("$b", "16px") must fail and roll back.
	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	unitErr = nil
	if _, err := ctr.SetVar("$b", "16px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("80x24 SetVar($b=16px) err = %v, want *ntlayout.UnitError(px)", err)
	}
	if v, _ := ctr.Tree().Var("$b"); v != "4" {
		t.Fatalf("$b after 80x24 rollback = %q, want \"4\"", v)
	}

	// At 50x24 (only display:flex active, row axis), SetVar("$b", "16px") must still fail due to <=40ch overlap.
	ctr.Update(tea.WindowSizeMsg{Width: 50, Height: 24})
	unitErr = nil
	if _, err := ctr.SetVar("$b", "16px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("50x24 SetVar($b=16px) err = %v, want *ntlayout.UnitError(px)", err)
	}

	// Resizing to 30x24 (<=40ch) activates the combined display:flex + flex-direction:column layout cleanly.
	ctr.Update(tea.WindowSizeMsg{Width: 30, Height: 24})
	if paneM.lastBounds.Outer.Width != 30 || paneM.lastBounds.Outer.Height != 4 {
		t.Fatalf("30x24 combined flex-column pane Outer = %+v, want 30x4", paneM.lastBounds.Outer)
	}

	// Reverse breakpoint order with literal px flex-basis must also be rejected at load time.
	const overlapLiteralRaw = `{
		"ntlayout": "1",
		"root": {
			"display": "block",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "max-width": "60ch" }, "flex-direction": "column" },
				{ "when": { "max-width": "40ch" }, "display": "flex" }
			],
			"children": [
				{ "id": "pane", "slot": "pane", "flex-basis": "16px" }
			]
		}
	}`
	litDoc, err := spec.ParseJSON([]byte(overlapLiteralRaw))
	if err != nil {
		t.Fatalf("ParseJSON(overlapLiteral): %v", err)
	}
	unitErr = nil
	if _, err := term.NewContainerFromSpec(litDoc, policy); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("NewContainerFromSpec(overlapLiteral) err = %v, want *ntlayout.UnitError(px)", err)
	}

	// Disjoint breakpoints where display:flex ([50ch, 60ch]) never overlaps flex-direction:column (<=40ch)
	// only ever resolve to horizontal flex, so horizontal-only PxPerCol must succeed.
	const disjointRaw = `{
		"ntlayout": "1",
		"root": {
			"display": "block",
			"width": "100%",
			"height": "100%",
			"breakpoints": [
				{ "when": { "min-width": "50ch", "max-width": "60ch" }, "display": "flex" },
				{ "when": { "max-width": "40ch" }, "flex-direction": "column" }
			],
			"children": [
				{ "id": "pane", "slot": "pane", "flex-shrink": 0, "flex-basis": "16px" }
			]
		}
	}`
	disjointDoc, err := spec.ParseJSON([]byte(disjointRaw))
	if err != nil {
		t.Fatalf("ParseJSON(disjoint): %v", err)
	}
	disjointCtr, err := term.NewContainerFromSpec(disjointDoc, policy)
	if err != nil {
		t.Fatalf("NewContainerFromSpec(disjoint): %v", err)
	}
	dPaneID, _ := disjointCtr.NodeByID("pane")
	disjointCtr.Resize(55, 24)
	if b, _ := disjointCtr.Solved().Box(dPaneID); b.Outer.Width != 2 {
		t.Fatalf("55x24 disjoint flex-row pane width = %d, want 2", b.Outer.Width)
	}
}

func TestActiveBreakpointDoesNotMaskInvalidBaseVarUpdate(t *testing.T) {
	// 1. Base width "$w" overridden by active narrow breakpoint ("10ch"):
	// updating "$w" to unsupported "160px" must be rejected and rolled back so
	// widening the viewport restores 30 columns instead of sticking at 10.
	const widthRaw = `{
		"ntlayout": "1",
		"vars": { "$w": "30ch", "$sw": "1ch" },
		"root": {
			"display": "flex",
			"width": "100%",
			"height": "100%",
			"children": [
				{
					"id": "pane",
					"slot": "pane",
					"flex-shrink": 0,
					"width": "$w",
					"overflow": "scroll",
					"scrollbar-width": "$sw",
					"breakpoints": [
						{
							"when": { "max-width": "50ch" },
							"width": "10ch",
							"scrollbar-width": "0"
						}
					]
				},
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`
	doc, err := spec.ParseJSON([]byte(widthRaw))
	if err != nil {
		t.Fatalf("ParseJSON(widthRaw): %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	paneM := &slotRecorderModel{name: "P"}
	ctr.SetSlotModel("pane", paneM)
	paneID, _ := ctr.NodeByID("pane")

	ctr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if paneM.lastBounds.Outer.Width != 10 {
		t.Fatalf("40x24 narrow pane width = %d, want 10", paneM.lastBounds.Outer.Width)
	}

	var unitErr *ntlayout.UnitError
	if _, err := ctr.SetVar("$w", "160px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("40x24 SetVar($w=160px) err = %v, want *ntlayout.UnitError(px)", err)
	}
	if got, _ := ctr.Tree().Var("$w"); got != "30ch" {
		t.Fatalf("$w after failed SetVar = %q, want \"30ch\"", got)
	}

	unitErr = nil
	if _, err := ctr.SetVar("$sw", "16px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("40x24 SetVar($sw=16px) err = %v, want *ntlayout.UnitError(px)", err)
	}
	if got, _ := ctr.Tree().Var("$sw"); got != "1ch" {
		t.Fatalf("$sw after failed SetVar = %q, want \"1ch\"", got)
	}

	ctr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if paneM.lastBounds.Outer.Width != 30 {
		t.Fatalf("80x24 restored pane width = %d, want 30", paneM.lastBounds.Outer.Width)
	}
	if got := ctr.Tree().Style(paneID).ScrollbarWidth; got != 1 {
		t.Fatalf("80x24 restored ScrollbarWidth = %v, want 1", got)
	}

	// 2. Base flex-basis "$b" overridden by active narrow breakpoint ("10ch") under
	// vertical-only PxPerRow policy on a row Flex container must also reject "160px".
	const basisRaw = `{
		"ntlayout": "1",
		"vars": { "$b": "30ch" },
		"root": {
			"display": "flex",
			"flex-direction": "row",
			"width": "100%",
			"height": "100%",
			"children": [
				{
					"id": "pane",
					"slot": "pane",
					"flex-shrink": 0,
					"flex-basis": "$b",
					"breakpoints": [
						{ "when": { "max-width": "50ch" }, "flex-basis": "10ch" }
					]
				},
				{ "id": "rest", "slot": "rest", "flex-grow": 1 }
			]
		}
	}`
	basisDoc, err := spec.ParseJSON([]byte(basisRaw))
	if err != nil {
		t.Fatalf("ParseJSON(basisRaw): %v", err)
	}
	basisCtr, err := term.NewContainerFromSpec(basisDoc, term.UnitPolicy{CellAspect: 0.5, PxPerRow: 16})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(basis): %v", err)
	}
	basisPaneM := &slotRecorderModel{name: "B"}
	basisCtr.SetSlotModel("pane", basisPaneM)
	basisCtr.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if basisPaneM.lastBounds.Outer.Width != 10 {
		t.Fatalf("40x24 narrow flex-basis pane width = %d, want 10", basisPaneM.lastBounds.Outer.Width)
	}
	unitErr = nil
	if _, err := basisCtr.SetVar("$b", "160px"); !errors.As(err, &unitErr) || unitErr.Unit != "px" {
		t.Fatalf("40x24 SetVar($b=160px) err = %v, want *ntlayout.UnitError(px)", err)
	}
	basisCtr.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if basisPaneM.lastBounds.Outer.Width != 30 {
		t.Fatalf("80x24 restored flex-basis pane width = %d, want 30", basisPaneM.lastBounds.Outer.Width)
	}
}

func build80TwoDimensionalRulesDoc(t testing.TB, childFlexBasis string) *spec.Document {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(`{"ntlayout":"1","root":{"display":"block","width":"100%","height":"100%","breakpoints":[`)
	// Rule 0 sets flex-direction:column in a region [200..210]x[200..210] that no display:flex
	// rule ever overlaps, forcing full non-early-exiting 2D schedule evaluation.
	sb.WriteString(`{"when":{"min-width":"200ch","max-width":"210ch","min-height":"200row","max-height":"210row"},"flex-direction":"column"}`)
	for i := 1; i < 80; i++ {
		minW := i * 2
		maxW := minW + 15
		minH := i
		maxH := minH + 12
		disp := "flex"
		if i%3 == 0 {
			disp = "none"
		}
		fmt.Fprintf(&sb, `,{"when":{"min-width":"%dch","max-width":"%dch","min-height":"%drow","max-height":"%drow"},"display":%q}`, minW, maxW, minH, maxH, disp)
	}
	fmt.Fprintf(&sb, `],"children":[{"id":"pane","slot":"pane","flex-shrink":0,"flex-basis":%q},{"id":"rest","slot":"rest","flex-grow":1}]}}`, childFlexBasis)
	doc, err := spec.ParseJSON([]byte(sb.String()))
	if err != nil {
		t.Fatalf("ParseJSON(80 2D rules): %v", err)
	}
	return doc
}

func TestBreakpointScheduleScalingLinearCallbackBudget(t *testing.T) {
	const numRules = 80
	rules := make([]ntlayout.FlexAxisRule, numRules)
	rules[0] = ntlayout.FlexAxisRule{
		When: ntlayout.When{
			MinWidth:  ntlayout.Some(ntlayout.Ch(200)),
			MaxWidth:  ntlayout.Some(ntlayout.Ch(210)),
			MinHeight: ntlayout.Some(ntlayout.Row(200)),
			MaxHeight: ntlayout.Some(ntlayout.Row(210)),
		},
		SetsDir: true,
		Dir:     ntlayout.FlexColumn,
	}
	for i := 1; i < numRules; i++ {
		minW := float32(i * 2)
		minH := float32(i)
		disp := ntlayout.DisplayFlex
		if i%3 == 0 {
			disp = ntlayout.DisplayNone
		}
		rules[i] = ntlayout.FlexAxisRule{
			When: ntlayout.When{
				MinWidth:  ntlayout.Some(ntlayout.Ch(minW)),
				MaxWidth:  ntlayout.Some(ntlayout.Ch(minW + 15)),
				MinHeight: ntlayout.Some(ntlayout.Row(minH)),
				MaxHeight: ntlayout.Some(ntlayout.Row(minH + 12)),
			},
			SetsDisplay: true,
			Display:     disp,
		}
	}

	scaleCalls := 0
	scaleFn := func(d ntlayout.Dimension, _ bool) float32 {
		scaleCalls++
		return d.Value
	}
	axes := ntlayout.ComputeEffectiveFlexAxes(ntlayout.DisplayBlock, ntlayout.FlexRow, rules, scaleFn)
	if !axes.Horiz || axes.Vert {
		t.Fatalf("ComputeEffectiveFlexAxes = %+v, want {Horiz:true Vert:false}", axes)
	}
	// Each 2D rule has 4 bounds -> at most 4*numRules = 320 scaleFn calls (down from 11.4M).
	if scaleCalls > 4*numRules {
		t.Fatalf("ComputeEffectiveFlexAxes scaleFn calls = %d, want <= %d", scaleCalls, 4*numRules)
	}

	// End-to-end EvaluateBreakpoints with 80 2D rules and asymmetric px flex-basis child
	// must also stay within a linear O(R) UnitScaler / unitScale callback budget.
	doc := build80TwoDimensionalRulesDoc(t, "16px")
	ctr, err := term.NewContainerFromSpec(doc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8})
	if err != nil {
		t.Fatalf("NewContainerFromSpec(80 2D rules, PxPerCol=8): %v", err)
	}
	evalScaleCalls := 0
	evalScaleFn := func(d ntlayout.Dimension, _ bool) float32 {
		evalScaleCalls++
		return d.Value
	}
	if err := spec.EvaluateBreakpoints(ctr.Tree(), ctr.Root(), ntlayout.NewSize[float32](40, 20), evalScaleFn); err != nil {
		t.Fatalf("EvaluateBreakpoints(80 2D rules): %v", err)
	}
	// WhenMatches (~4*R) + schedule compilation (4*R) <= 8*R calls total.
	if evalScaleCalls > 8*numRules {
		t.Fatalf("EvaluateBreakpoints unitScale calls = %d, want <= %d", evalScaleCalls, 8*numRules)
	}
}

func BenchmarkBreakpointSchedule80Rules2D(b *testing.B) {
	doc := build80TwoDimensionalRulesDoc(b, "16px")
	ctr, err := term.NewContainerFromSpec(doc, term.UnitPolicy{CellAspect: 0.5, PxPerCol: 8})
	if err != nil {
		b.Fatalf("NewContainerFromSpec: %v", err)
	}
	vp := ntlayout.NewSize[float32](40, 20)
	b.ReportAllocs()
	for b.Loop() {
		if err := spec.EvaluateBreakpoints(ctr.Tree(), ctr.Root(), vp); err != nil {
			b.Fatal(err)
		}
	}
}
