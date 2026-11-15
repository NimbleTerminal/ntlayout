// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestStickersParitySnapshot(t *testing.T) {
	ctr := buildStickersContainer()
	for _, vp := range [][2]int{{100, 24}, {60, 18}, {1, 1}} {
		ctr.Resize(vp[0], vp[1])
		out := ctr.RenderString()
		if out == "" {
			t.Fatalf("empty render at %dx%d", vp[0], vp[1])
		}
		if vp[0] >= 100 {
			plain := ansi.Strip(out)
			if !strings.Contains(plain, "Stickers Parity") || !strings.Contains(plain, "┼") {
				t.Fatalf("expected title and collapsed border junctions in 100x24 output:\n%s", plain)
			}
		}
	}
}
