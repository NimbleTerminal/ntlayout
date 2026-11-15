// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestNebulaEditorShellResponsiveAndSplitter(t *testing.T) {
	app, err := newShellApp()
	if err != nil {
		t.Fatalf("newShellApp: %v", err)
	}
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	widePlain := ansi.Strip(app.ctr.RenderString())
	if !strings.Contains(widePlain, "DAG CANVAS SLOT") || !strings.Contains(widePlain, "LIVE OUTPUT") {
		t.Fatalf("expected both panes in 120x30 shell:\n%s", widePlain)
	}

	// Toggle A/B compare ('b') -> TAP B becomes visible!
	app.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	abPlain := ansi.Strip(app.ctr.RenderString())
	if !strings.Contains(abPlain, "TAP B") {
		t.Fatalf("expected TAP B after A/B toggle:\n%s", abPlain)
	}

	// Resize below 76ch -> viewer collapses, editor fills width!
	app.Update(tea.WindowSizeMsg{Width: 70, Height: 24})
	narrowPlain := ansi.Strip(app.ctr.RenderString())
	if strings.Contains(narrowPlain, "LIVE OUTPUT") {
		t.Fatalf("expected viewer collapsed below 76ch:\n%s", narrowPlain)
	}
}
