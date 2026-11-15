// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"image/color"
	"path/filepath"
	"testing"
)

func TestWallOfScreensLoadsUnmodifiedDashboardSpec(t *testing.T) {
	specPath := filepath.Join("..", "trading-dashboard", "dashboard.ntlayout.json")
	rgba, placements, err := renderWallOfScreens(context.Background(), specPath, 480, 270)
	if err != nil {
		t.Fatalf("renderWallOfScreens: %v", err)
	}
	if len(placements) != 7 {
		t.Fatalf("got %d projected panels, want all 7 dashboard areas", len(placements))
	}
	bg := color.RGBA{R: 6, G: 10, B: 20, A: 255}
	nonBg := 0
	b := rgba.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if rgba.RGBAAt(x, y) != bg {
				nonBg++
			}
		}
	}
	if nonBg < 2000 {
		t.Fatalf("expected textured 3D cylinder panels in rendered frame, got only %d non-bg pixels", nonBg)
	}
}
