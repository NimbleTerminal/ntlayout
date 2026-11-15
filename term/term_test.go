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
