// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Command stickers-parity demonstrates classic 76creates/stickers multi-row
// Flexbox ratio layouts rebuilt on ntlayout + ntlayout/term with zero-gap
// cumulative cell rounding and live toggles for ratio presets and collapsed
// Unicode box-drawing junctions.
package main

import (
	"flag"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/examples/internal/demohelp"
	"nimbleterminal.dev/ntlayout/term"
)

type ratioPreset struct {
	name string
	top  [3]float32
	mid  [3]float32
}

var (
	stickersPresets = []ratioPreset{
		{name: "classic", top: [3]float32{1, 2, 1}, mid: [3]float32{2, 3, 2}},
		{name: "golden", top: [3]float32{1, 3, 1}, mid: [3]float32{1, 2, 1}},
		{name: "asymmetric", top: [3]float32{2, 3, 1}, mid: [3]float32{3, 4, 2}},
	}
	stickersBorders = []struct {
		name   string
		glyphs term.BorderGlyphs
	}{
		{"rounded", term.BorderRounded},
		{"light", term.BorderLight},
		{"heavy", term.BorderHeavy},
	}
)

type appModel struct {
	ctr       *term.Container
	topNodes  [3]ntlayout.NodeID
	midNodes  [3]ntlayout.NodeID
	presetIdx int
	borderIdx int
	merge     bool
}

func newStickersApp() *appModel {
	tree := ntlayout.NewTree()

	rootStyle := ntlayout.DefaultStyle()
	rootStyle.Display = ntlayout.DisplayFlex
	rootStyle.FlexDirection = ntlayout.FlexColumn
	rootStyle.Size = ntlayout.NewSize(ntlayout.Percent(100), ntlayout.Percent(100))
	root := tree.NewNode(rootStyle)

	addFlexRow := func(grow float32, fixedRows float32) ntlayout.NodeID {
		rs := ntlayout.DefaultStyle()
		rs.Display = ntlayout.DisplayFlex
		rs.FlexDirection = ntlayout.FlexRow
		if fixedRows > 0 {
			rs.Size.Height = ntlayout.Row(fixedRows)
		} else {
			rs.FlexGrow = grow
		}
		id := tree.NewNode(rs)
		tree.AppendChild(root, id)
		return id
	}

	addCell := func(parent ntlayout.NodeID, slot string, ratio float32) ntlayout.NodeID {
		cs := ntlayout.DefaultStyle()
		cs.FlexGrow = ratio
		cs.FlexBasis = ntlayout.Zero()
		cs.Border = ntlayout.EdgesAll(ntlayout.Ch(1))
		cs.Padding = ntlayout.EdgeDims{
			Left:  ntlayout.Ch(1),
			Right: ntlayout.Ch(1),
		}
		cs.Overflow = ntlayout.NewSize(ntlayout.OverflowClip, ntlayout.OverflowClip)
		id := tree.NewNode(cs)
		*tree.Meta(id) = ntlayout.NodeMeta{ID: slot, Slot: slot}
		tree.AppendChild(parent, id)
		return id
	}

	p := stickersPresets[0]
	row1 := addFlexRow(0, 4)
	top0 := addCell(row1, "brand", p.top[0])
	top1 := addCell(row1, "summary", p.top[1])
	top2 := addCell(row1, "clock", p.top[2])

	row2 := addFlexRow(2, 0)
	mid0 := addCell(row2, "nav", p.mid[0])
	mid1 := addCell(row2, "feed", p.mid[1])
	mid2 := addCell(row2, "inspector", p.mid[2])

	row3 := addFlexRow(0, 4)
	addCell(row3, "cpu", 1)
	addCell(row3, "mem", 1)
	addCell(row3, "net", 1)
	addCell(row3, "disk", 1)

	ctr := term.NewContainer(tree, root)
	ctr.SetViewOptions(true, tea.MouseModeCellMotion)

	app := &appModel{
		ctr:      ctr,
		topNodes: [3]ntlayout.NodeID{top0, top1, top2},
		midNodes: [3]ntlayout.NodeID{mid0, mid1, mid2},
		merge:    true,
	}
	app.syncBorderOptions()

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F8FAFC"))
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38BDF8"))
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#4ADE80"))

	ctr.SetSlotRenderer("brand", func(r term.CellRect) string {
		cur := stickersPresets[app.presetIdx]
		return fmt.Sprintf("%s %s\n%s",
			titleStyle.Render("NTLAYOUT FLEX"),
			accentStyle.Render(fmt.Sprintf("(%dx%d)", r.Width, r.Height)),
			mutedStyle.Render(fmt.Sprintf("preset: %s (%.0f:%.0f:%.0f)", cur.name, cur.top[0], cur.top[1], cur.top[2])),
		)
	})
	ctr.SetSlotRenderer("summary", func(r term.CellRect) string {
		return fmt.Sprintf("%s %s\n%s",
			titleStyle.Render("Stickers Parity: 3 Flex Rows × Ratio Cells"),
			accentStyle.Render(fmt.Sprintf("(%dx%d)", r.Width, r.Height)),
			mutedStyle.Render(fmt.Sprintf("[p] Ratios  [b] Border:%s  [m] Merge:%t  [q] Quit", stickersBorders[app.borderIdx].name, app.merge)),
		)
	})

	staticLabels := map[string][2]string{
		"clock":     {"UTC 14:32:08", "round.ToGrid(step=1)"},
		"nav":       {"Navigation", "• Overview\n• Pipelines\n• Surfaces\n• Telemetry\n• Settings"},
		"feed":      {"Activity Stream", "[14:32:01] Grid tracks sized\n[14:32:03] Flex freeze converged\n[14:32:05] Borders merged (┬┼┴)\n[14:32:08] Zero gaps across resize"},
		"inspector": {"Inspector", "display: flex\nbox-sizing: border-box\nflex-basis: 0\noverflow: clip"},
		"cpu":       {"CPU", "18.4%  ▂▃▄▃▂"},
		"mem":       {"MEM", "1.42 GB  ▃▃▄"},
		"net":       {"NET", "412 Mb/s ▄▆▇"},
		"disk":      {"IO", "0.4 ms   ▁▂▁"},
	}

	for slot, pair := range staticLabels {
		hdr, body := pair[0], pair[1]
		ctr.SetSlotRenderer(slot, func(r term.CellRect) string {
			var b strings.Builder
			b.WriteString(titleStyle.Render(hdr))
			b.WriteString(" ")
			b.WriteString(accentStyle.Render(fmt.Sprintf("(%dx%d)", r.Width, r.Height)))
			if r.Height > 1 {
				b.WriteByte('\n')
				if strings.HasPrefix(body, "[") || strings.Contains(body, "%") || strings.Contains(body, "GB") {
					b.WriteString(okStyle.Render(body))
				} else {
					b.WriteString(mutedStyle.Render(body))
				}
			}
			return b.String()
		})
	}
	return app
}

func buildStickersContainer() *term.Container {
	return newStickersApp().ctr
}

func (m *appModel) syncBorderOptions() {
	m.ctr.SetBorderOptions(
		stickersBorders[m.borderIdx].glyphs,
		lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")),
		m.merge,
	)
}

func (m *appModel) applyPreset() {
	p := stickersPresets[m.presetIdx]
	tree := m.ctr.Tree()
	for i, id := range m.topNodes {
		s := *tree.Style(id)
		s.FlexGrow = p.top[i]
		m.ctr.SetNodeBaseStyle(id, s)
	}
	for i, id := range m.midNodes {
		s := *tree.Style(id)
		s.FlexGrow = p.mid[i]
		m.ctr.SetNodeBaseStyle(id, s)
	}
}

func (m *appModel) ContextID() string { return "ntlayout-stickers-parity" }

func (m *appModel) Help() []key.Binding {
	return []key.Binding{
		demohelp.Key("Ratios", "p"),
		demohelp.Key("Border", "b"),
		demohelp.Key("Merge", "m"),
		demohelp.Key("Quit", "q"),
	}
}

func (m *appModel) Summary() string {
	return fmt.Sprintf("Stickers: preset=%s border=%s merge=%t",
		stickersPresets[m.presetIdx].name, stickersBorders[m.borderIdx].name, m.merge)
}

func (m *appModel) Init() tea.Cmd { return m.ctr.Init() }

func (m *appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "p":
			m.presetIdx = (m.presetIdx + 1) % len(stickersPresets)
			m.applyPreset()
			return m, nil
		case "b":
			m.borderIdx = (m.borderIdx + 1) % len(stickersBorders)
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

func (m *appModel) View() tea.View { return m.ctr.View() }

func main() {
	once := flag.Bool("once", false, "render a single headless snapshot and exit")
	cols := flag.Int("cols", 100, "snapshot width in columns")
	rows := flag.Int("rows", 24, "snapshot height in rows")
	flag.Parse()

	app := newStickersApp()
	if *once {
		app.ctr.Resize(*cols, *rows)
		fmt.Println(app.ctr.RenderString())
		return
	}
	demohelp.Main(app)
}
