// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTradingDashboardWideAndCompactBreakpoints(t *testing.T) {
	ctr, err := buildDashboard(embeddedSpec)
	if err != nil {
		t.Fatalf("buildDashboard: %v", err)
	}
	ctr.Resize(120, 32)
	widePlain := ansi.Strip(ctr.RenderString())
	for _, want := range []string{"NIMBLE MARKETS", "WATCHLIST", "ORDER BOOK"} {
		if !strings.Contains(widePlain, want) {
			t.Fatalf("missing %q in wide 120x32 dashboard:\n%s", want, widePlain)
		}
	}

	// Below 88ch breakpoint, watchlist collapses cleanly via display: none!
	ctr.Resize(80, 28)
	compactPlain := ansi.Strip(ctr.RenderString())
	if strings.Contains(compactPlain, "WATCHLIST") {
		t.Fatalf("expected WATCHLIST hidden below 88ch breakpoint:\n%s", compactPlain)
	}
	if !strings.Contains(compactPlain, "ORDER BOOK") {
		t.Fatalf("expected ORDER BOOK visible in compact dashboard:\n%s", compactPlain)
	}
}
