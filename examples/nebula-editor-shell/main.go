// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Command nebula-editor-shell demonstrates Nebula Studio's responsive IDE shell
// chrome built on ntlayout/spec + ntlayout/term, including the <76ch single-pane
// breakpoint, mouse-draggable $right-pane splitter, A/B output split, and
// collapsible parameter dock.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/examples/internal/demohelp"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

const shellSpecJSON = `{
  "ntlayout": "1",
  "id": "nebula-studio-shell",
  "vars": {
    "$right-pane": "minmax(32ch, 40%)"
  },
  "root": {
    "id": "shell",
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
          { "id": "editor", "slot": "editor", "overflow": { "x": "clip", "y": "clip" } },
          {
            "id": "splitter",
            "slot": "splitter",
            "breakpoints": [
              { "when": { "max-width": "75ch" }, "display": "none" }
            ]
          },
          {
            "id": "viewer",
            "display": "flex",
            "flex-direction": "column",
            "breakpoints": [
              { "when": { "max-width": "75ch" }, "display": "none" }
            ],
            "children": [
              { "id": "viewer-header", "slot": "viewer-header", "height": "1row" },
              {
                "id": "output",
                "display": "grid",
                "flex-grow": 1,
                "min-height": "6row",
                "columns": "1fr",
                "column-gap": "1ch",
                "children": [
                  { "id": "output-a", "slot": "output-a", "border": "1ch", "padding": "0 1ch" },
                  { "id": "output-b", "slot": "output-b", "display": "none", "border": "1ch", "padding": "0 1ch" }
                ]
              },
              { "id": "params-dock", "slot": "params-dock", "height": "7row", "border": "1ch", "padding": "0 1ch" },
              { "id": "telemetry", "slot": "telemetry", "height": "3row", "padding": "0 1ch" }
            ]
          }
        ]
      }
    ]
  }
}`

type shellApp struct {
	ctr            *term.Container
	cols           int
	rows           int
	rightCols      int
	dragging       bool
	abCompare      bool
	showDock       bool
	outputNode     ntlayout.NodeID
	outputBNode    ntlayout.NodeID
	paramsDockNode ntlayout.NodeID
	splitterNode   ntlayout.NodeID
}

func newShellApp() (*shellApp, error) {
	doc, err := spec.ParseJSON([]byte(shellSpecJSON))
	if err != nil {
		return nil, err
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		return nil, err
	}
	ctr.SetBorderOptions(
		term.BorderRounded,
		lipgloss.NewStyle().Foreground(lipgloss.Color("#334155")),
		false,
	)
	ctr.SetViewOptions(true, tea.MouseModeCellMotion)

	app := &shellApp{
		ctr:      ctr,
		showDock: true,
	}
	tree := ctr.Tree()
	for i := range tree.Len() {
		id := ntlayout.NodeID(i)
		switch tree.Meta(id).ID {
		case "output":
			app.outputNode = id
		case "output-b":
			app.outputBNode = id
		case "params-dock":
			app.paramsDockNode = id
		case "splitter":
			app.splitterNode = id
		}
	}

	pill := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#020617")).Background(lipgloss.Color("#38BDF8")).Padding(0, 1)
	barBg := lipgloss.NewStyle().Foreground(lipgloss.Color("#CBD5E1")).Background(lipgloss.Color("#0F172A"))
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F8FAFC"))
	accent := lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8"))
	ok := lipgloss.NewStyle().Foreground(lipgloss.Color("#4ADE80"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))

	ctr.SetSlotRenderer("topbar", func(r term.CellRect) string {
		status := fmt.Sprintf(" [b] A/B:%v  [d] Dock:%v  [[/]] Split  [r] Reset  [q] Quit  (%dx%d)",
			app.abCompare, app.showDock, app.cols, app.rows)
		return pill.Render("NEBULA STUDIO") + barBg.Width(max(0, r.Width-15)).Render(status)
	})

	ctr.SetSlotRenderer("splitter", func(r term.CellRect) string {
		glyph := "│"
		col := "#334155"
		if app.dragging {
			glyph = "┃"
			col = "#38BDF8"
		}
		st := lipgloss.NewStyle().Foreground(lipgloss.Color(col))
		lines := make([]string, r.Height)
		for i := range lines {
			lines[i] = st.Render(glyph)
		}
		return strings.Join(lines, "\n")
	})

	ctr.SetSlotRenderer("editor", func(r term.CellRect) string {
		return strings.Join([]string{
			bold.Render(fmt.Sprintf("DAG CANVAS SLOT (%dx%d)", r.Width, r.Height)),
			muted.Render("ScreenOffset=(0,1) synced via term.BoundsMsg"),
			"",
			"  ┌──────────────┐      ┌──────────────────┐",
			"  │ source/tick  ├─────►│ surface/layout@1 │",
			"  └──────────────┘      └──────────────────┘",
			"",
			muted.Render("Drag │ splitter or resize < 76 cols for single-pane collapse."),
		}, "\n")
	})

	ctr.SetSlotRenderer("viewer-header", func(r term.CellRect) string {
		return lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#38BDF8")).
			Background(lipgloss.Color("#1E293B")).
			Width(r.Width).
			Render(fmt.Sprintf(" LIVE OUTPUT (%dc)", r.Width))
	})

	ctr.SetSlotRenderer("output-a", func(r term.CellRect) string {
		return fmt.Sprintf("%s\n%s\n%s",
			bold.Render("TAP A • surface/ntcharts@1"),
			accent.Render(fmt.Sprintf("viewport: %dx%d", r.Width, r.Height)),
			ok.Render("▂▃▄▆▇▆▄▃▂▄▆█▇▅▃"),
		)
	})

	ctr.SetSlotRenderer("output-b", func(r term.CellRect) string {
		return fmt.Sprintf("%s\n%s\n%s",
			bold.Render("TAP B • baseline"),
			accent.Render(fmt.Sprintf("viewport: %dx%d", r.Width, r.Height)),
			muted.Render("▁▂▃▄▄▃▂▁▂▃▄▅▄▃▂"),
		)
	})

	ctr.SetSlotRenderer("params-dock", func(r term.CellRect) string {
		return strings.Join([]string{
			bold.Render("PARAMS DOCK (ntimgui)"),
			"fps        [======----] 60",
			"gain       [====------] 1.25",
			"palette    [ neon-cyan ▾ ]",
		}, "\n")
	})

	ctr.SetSlotRenderer("telemetry", func(r term.CellRect) string {
		return strings.Join([]string{
			ok.Render("● ENGINE RUNNING  60.0 Hz"),
			muted.Render("frame: 0.42ms │ layout cache: 94% hit"),
		}, "\n")
	})

	return app, nil
}

func (a *shellApp) ContextID() string { return "ntlayout-nebula-shell" }

func (a *shellApp) Help() []key.Binding {
	return []key.Binding{
		demohelp.Key("A/B Split", "b"),
		demohelp.Key("Dock", "d"),
		demohelp.Key("Widen", "["),
		demohelp.Key("Narrow", "]"),
		demohelp.Key("Reset", "r"),
		demohelp.Key("Quit", "q"),
	}
}

func (a *shellApp) Summary() string {
	return fmt.Sprintf("Shell: ab=%t dock=%t right=%d cols=%d",
		a.abCompare, a.showDock, a.rightCols, a.cols)
}

func (a *shellApp) setRightCols(cols int) tea.Cmd {
	if a.cols < 76 {
		return nil
	}
	clamped := max(28, min(a.cols-44, cols))
	a.rightCols = clamped
	cmd, _ := a.ctr.SetVar("$right-pane", fmt.Sprintf("%dch", clamped))
	return cmd
}

func (a *shellApp) resetSplit() tea.Cmd {
	a.rightCols = 0
	cmd, _ := a.ctr.SetVar("$right-pane", "minmax(32ch, 40%)")
	return cmd
}

func (a *shellApp) toggleAB() {
	a.abCompare = !a.abCompare
	tree := a.ctr.Tree()
	outStyle := *tree.Style(a.outputNode)
	bStyle := *tree.Style(a.outputBNode)
	if a.abCompare {
		outStyle.GridTemplateColumns, _ = ntlayout.ParseGridTemplate("repeat(2, 1fr)", nil)
		bStyle.Display = ntlayout.DisplayBlock
	} else {
		outStyle.GridTemplateColumns, _ = ntlayout.ParseGridTemplate("1fr", nil)
		bStyle.Display = ntlayout.DisplayNone
	}
	a.ctr.SetNodeBaseStyle(a.outputNode, outStyle)
	a.ctr.SetNodeBaseStyle(a.outputBNode, bStyle)
}

func (a *shellApp) toggleDock() {
	a.showDock = !a.showDock
	tree := a.ctr.Tree()
	ds := *tree.Style(a.paramsDockNode)
	if a.showDock {
		ds.Display = ntlayout.DisplayBlock
	} else {
		ds.Display = ntlayout.DisplayNone
	}
	a.ctr.SetNodeBaseStyle(a.paramsDockNode, ds)
}

func (a *shellApp) Init() tea.Cmd { return a.ctr.Init() }

func (a *shellApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.cols = m.Width
		a.rows = m.Height
		if a.rightCols > 0 && a.cols >= 76 {
			_ = a.setRightCols(a.rightCols)
		}
		return a, a.ctr.Resize(m.Width, m.Height)

	case tea.MouseClickMsg:
		hits := a.ctr.Solved().HitTest(m.X, m.Y)
		if len(hits) > 0 && hits[0] == a.splitterNode {
			a.dragging = true
			return a, nil
		}

	case tea.MouseMotionMsg:
		if a.dragging && a.cols >= 76 {
			return a, a.setRightCols(a.cols - m.X - 1)
		}

	case tea.MouseReleaseMsg:
		if a.dragging {
			a.dragging = false
			return a, nil
		}

	case tea.KeyPressMsg:
		switch m.String() {
		case "q", "ctrl+c", "esc":
			return a, tea.Quit
		case "b":
			a.toggleAB()
			return a, nil
		case "d":
			a.toggleDock()
			return a, nil
		case "r":
			return a, a.resetSplit()
		case "[":
			cur := a.rightCols
			if cur == 0 {
				cur = max(32, min(58, (a.cols*2)/5))
			}
			return a, a.setRightCols(cur + 4)
		case "]":
			cur := a.rightCols
			if cur == 0 {
				cur = max(32, min(58, (a.cols*2)/5))
			}
			return a, a.setRightCols(cur - 4)
		}
	}
	_, cmd := a.ctr.Update(msg)
	return a, cmd
}

func (a *shellApp) View() tea.View { return a.ctr.View() }

func main() {
	once := flag.Bool("once", false, "render a single headless snapshot and exit")
	cols := flag.Int("cols", 120, "snapshot width in columns")
	rows := flag.Int("rows", 30, "snapshot height in rows")
	flag.Parse()

	app, err := newShellApp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nebula-editor-shell: %v\n", err)
		os.Exit(1)
	}
	if *once {
		app.cols = *cols
		app.rows = *rows
		app.ctr.Resize(*cols, *rows)
		fmt.Println(app.ctr.RenderString())
		return
	}
	demohelp.Main(app)
}
