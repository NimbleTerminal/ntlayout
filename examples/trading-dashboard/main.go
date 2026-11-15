// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Command trading-dashboard renders an interactive multi-panel CSS Grid trading
// cockpit defined in dashboard.ntlayout.json with live ntcharts/v2 charts,
// runtime $sidebar variable adjustments, and collapsed box-drawing junctions.
// The exact same dashboard.ntlayout.json file is loaded unmodified by
// ../wall-of-screens to project the 7 panels onto a curved 3D cylinder.
package main

import (
	_ "embed"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/NimbleMarkets/ntcharts/v2/canvas/runes"
	"github.com/NimbleMarkets/ntcharts/v2/linechart/streamlinechart"

	"nimbleterminal.dev/ntlayout/examples/internal/demohelp"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

//go:embed dashboard.ntlayout.json
var embeddedSpec []byte

type dashApp struct {
	ctr        *term.Container
	tick       int
	borderIdx  int
	sidebarIdx int
	merge      bool
}

var (
	dashBorderSets = []struct {
		name   string
		glyphs term.BorderGlyphs
	}{
		{"rounded", term.BorderRounded},
		{"light", term.BorderLight},
		{"heavy", term.BorderHeavy},
	}
	dashSidebars = []string{"24ch", "32ch", "18ch"}
)

func newDashApp(specBytes []byte) (*dashApp, error) {
	doc, err := spec.ParseJSON(specBytes)
	if err != nil {
		return nil, err
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		return nil, err
	}
	ctr.SetViewOptions(true, tea.MouseModeCellMotion)

	app := &dashApp{
		ctr:   ctr,
		merge: true,
	}
	app.syncBorderOptions()

	hdrTitle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38BDF8"))
	green := lipgloss.NewStyle().Foreground(lipgloss.Color("#4ADE80"))
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171"))
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	bold := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F8FAFC"))

	ctr.SetSlotRenderer("header", func(r term.CellRect) string {
		px := 98420.50 + float64(app.tick)*42.25*math.Cos(float64(app.tick)*0.45)
		delta := 2.84 + 0.14*math.Sin(float64(app.tick)*0.6)
		deltaStyle := green
		sign := "+"
		if delta < 0 {
			deltaStyle = red
			sign = ""
		}
		return fmt.Sprintf("%s  %s  %s  %s",
			hdrTitle.Render("NIMBLE MARKETS // NTLAYOUT GRID"),
			bold.Render(fmt.Sprintf("BTC-USD  %.2f", px)),
			deltaStyle.Render(fmt.Sprintf("%s%.2f%%", sign, delta)),
			muted.Render(fmt.Sprintf("$sidebar=%s  border=%s", dashSidebars[app.sidebarIdx], dashBorderSets[app.borderIdx].name)),
		)
	})

	ctr.SetSlotRenderer("watchlist", func(r term.CellRect) string {
		drift := float64(app.tick) * 0.11
		rows := []string{
			bold.Render("WATCHLIST"),
			fmt.Sprintf("BTC-USD %s", green.Render(fmt.Sprintf("%+.2f%%", 2.84+0.2*math.Sin(drift)))),
			fmt.Sprintf("ETH-USD %s", green.Render(fmt.Sprintf("%+.2f%%", 1.92+0.3*math.Cos(drift)))),
			fmt.Sprintf("SOL-USD %s", green.Render(fmt.Sprintf("%+.2f%%", 5.41+0.4*math.Sin(drift*1.3)))),
			fmt.Sprintf("NVDA    %s", green.Render("+3.15%")),
			fmt.Sprintf("AAPL    %s", red.Render("-0.42%")),
			fmt.Sprintf("MSFT    %s", green.Render("+0.88%")),
			fmt.Sprintf("EUR-USD %s", red.Render("-0.19%")),
		}
		return strings.Join(rows, "\n")
	})

	ctr.SetSlotRenderer("price-chart", func(r term.CellRect) string {
		if r.Width < 10 || r.Height < 4 {
			return bold.Render("BTC-USD")
		}
		ch := streamlinechart.New(r.Width, max(3, r.Height-1),
			streamlinechart.WithAxesStyles(
				lipgloss.NewStyle().Foreground(lipgloss.Color("#475569")),
				lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8")),
			),
		)
		ch.SetStyles(runes.ArcLineStyle, lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")))
		for i := range max(24, r.Width) {
			t := float64(i+app.tick*3) * 0.22
			price := 97800.0 + 480.0*math.Sin(t) + 210.0*math.Cos(t*1.9) + float64(i)*8.5
			ch.Push(price)
		}
		ch.Draw()
		return bold.Render(fmt.Sprintf("BTC-USD PERP • 1m Stream (tick #%d)", app.tick)) + "\n" + ch.View()
	})

	ctr.SetSlotRenderer("depth", func(r term.CellRect) string {
		if r.Width < 10 || r.Height < 4 {
			return bold.Render("DEPTH")
		}
		ch := streamlinechart.New(r.Width, max(3, r.Height-1),
			streamlinechart.WithAxesStyles(
				lipgloss.NewStyle().Foreground(lipgloss.Color("#475569")),
				lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8")),
			),
		)
		ch.SetDataSetStyles("bids", runes.ArcLineStyle, green)
		ch.SetDataSetStyles("asks", runes.ArcLineStyle, red)
		n := max(16, r.Width)
		mid := n/2 + (app.tick%3 - 1)
		for i := range n {
			if i <= mid {
				ch.PushDataSet("bids", float64((mid-i)*(mid-i)+15))
				ch.PushDataSet("asks", 0)
			} else {
				ch.PushDataSet("bids", 0)
				ch.PushDataSet("asks", float64((i-mid)*(i-mid)+12))
			}
		}
		ch.Draw()
		return bold.Render("AGGREGATE BOOK DEPTH") + "\n" + ch.View()
	})

	ctr.SetSlotRenderer("orderbook", func(r term.CellRect) string {
		base := 98420.5 + float64(app.tick%5)*1.5
		lines := []string{
			bold.Render("ORDER BOOK (L2)"),
			red.Render(fmt.Sprintf("%.1f  1.420  ██████", base+4.5)),
			red.Render(fmt.Sprintf("%.1f  0.850  ████", base+3.0)),
			red.Render(fmt.Sprintf("%.1f  0.410  ██", base+1.0)),
			muted.Render("── spread 1.00 (0.1bp) ──"),
			green.Render(fmt.Sprintf("%.1f  0.920  ████", base)),
			green.Render(fmt.Sprintf("%.1f  1.680  ███████", base-1.5)),
			green.Render(fmt.Sprintf("%.1f  2.310  █████████", base-3.5)),
		}
		return strings.Join(lines, "\n")
	})

	ctr.SetSlotRenderer("positions", func(r term.CellRect) string {
		pnl := 2265.75 + float64(app.tick)*34.50
		lines := []string{
			bold.Render("OPEN POSITIONS"),
			"BTC +1.50 @ 96,910",
			green.Render(fmt.Sprintf("uPnL +$%.2f", pnl)),
			"SOL +80.0 @ 184.20",
			green.Render("uPnL +$412.00"),
		}
		return strings.Join(lines, "\n")
	})

	ctr.SetSlotRenderer("statusbar", func(r term.CellRect) string {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("#CBD5E1")).
			Background(lipgloss.Color("#0F172A")).
			Width(r.Width).
			Render(fmt.Sprintf(" [t] Tick  [w] $sidebar  [b] Border  [m] Merge:%t  [q] Quit │ %dx%d", app.merge, r.Width+2, r.Height))
	})

	return app, nil
}

func buildDashboard(specBytes []byte) (*term.Container, error) {
	app, err := newDashApp(specBytes)
	if err != nil {
		return nil, err
	}
	return app.ctr, nil
}

func (m *dashApp) syncBorderOptions() {
	m.ctr.SetBorderOptions(
		dashBorderSets[m.borderIdx].glyphs,
		lipgloss.NewStyle().Foreground(lipgloss.Color("#334155")),
		m.merge,
	)
}

func (m *dashApp) ContextID() string { return "ntlayout-trading-dashboard" }

func (m *dashApp) Help() []key.Binding {
	return []key.Binding{
		demohelp.Key("Tick", "t"),
		demohelp.Key("Sidebar", "w"),
		demohelp.Key("Border", "b"),
		demohelp.Key("Merge", "m"),
		demohelp.Key("Quit", "q"),
	}
}

func (m *dashApp) Summary() string {
	return fmt.Sprintf("Dashboard: tick=%d sidebar=%s border=%s merge=%t",
		m.tick, dashSidebars[m.sidebarIdx], dashBorderSets[m.borderIdx].name, m.merge)
}

func (m *dashApp) Init() tea.Cmd { return m.ctr.Init() }

func (m *dashApp) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "t", "space":
			m.tick++
			return m, nil
		case "w":
			m.sidebarIdx = (m.sidebarIdx + 1) % len(dashSidebars)
			cmd, _ := m.ctr.SetVar("$sidebar", dashSidebars[m.sidebarIdx])
			return m, cmd
		case "b":
			m.borderIdx = (m.borderIdx + 1) % len(dashBorderSets)
			m.syncBorderOptions()
			return m, nil
		case "m":
			m.merge = !m.merge
			m.syncBorderOptions()
			return m, nil
		}
	}
	_, cmd := m.ctr.Update(msg)
	return m, cmd
}

func (m *dashApp) View() tea.View { return m.ctr.View() }

func main() {
	once := flag.Bool("once", false, "render a single headless snapshot and exit")
	cols := flag.Int("cols", 120, "snapshot width in columns")
	rows := flag.Int("rows", 32, "snapshot height in rows")
	specPath := flag.String("spec", "", "optional path to dashboard.ntlayout.json")
	flag.Parse()

	raw := embeddedSpec
	if *specPath != "" {
		var err error
		raw, err = os.ReadFile(*specPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read spec: %v\n", err)
			os.Exit(1)
		}
	}
	app, err := newDashApp(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "trading-dashboard: %v\n", err)
		os.Exit(1)
	}
	if *once {
		app.ctr.Resize(*cols, *rows)
		fmt.Println(app.ctr.RenderString())
		return
	}
	demohelp.Main(app)
}
