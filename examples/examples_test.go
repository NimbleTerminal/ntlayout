// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package examples_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/examples/internal/dashspec"
	"nimbleterminal.dev/ntlayout/px"
	"nimbleterminal.dev/ntlayout/spatial"
	"nimbleterminal.dev/ntlayout/spec"
	"nimbleterminal.dev/ntlayout/term"
)

func TestDashboardSpecSharedAcross2DAnd3D(t *testing.T) {
	diskBytes, err := os.ReadFile(filepath.Join("trading-dashboard", "dashboard.ntlayout.json"))
	if err != nil {
		t.Fatalf("ReadFile(dashboard.ntlayout.json): %v", err)
	}
	embedded := dashspec.DashboardJSON()
	if !bytes.Equal(diskBytes, embedded) {
		t.Fatal("trading-dashboard/dashboard.ntlayout.json and internal/dashspec/dashboard.ntlayout.json drifted")
	}

	doc, err := spec.ParseJSON(embedded)
	if err != nil {
		t.Fatalf("ParseJSON: %v", err)
	}
	ctr, err := term.NewContainerFromSpec(doc, term.DefaultUnitPolicy())
	if err != nil {
		t.Fatalf("NewContainerFromSpec: %v", err)
	}
	ctr.Resize(120, 32)
	if out := ctr.RenderString(); out == "" {
		t.Fatal("expected non-empty 2D terminal dashboard render")
	}

	// Verify 3D spatial projection on the exact same spec.
	tree, root, slotMap, err := spec.BuildTree(doc)
	if err != nil {
		t.Fatalf("BuildTree: %v", err)
	}
	if err := px.ValidateAndScaleTree(tree, root, px.UnitPolicy{PxPerCh: 10, PxPerRow: 20}); err != nil {
		t.Fatalf("ValidateAndScaleTree: %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(1600), ntlayout.Definite(880)))

	nodeToSlot := make(map[ntlayout.NodeID]string, len(slotMap))
	for s, ids := range slotMap {
		for _, id := range ids {
			nodeToSlot[id] = s
		}
	}
	placements := spatial.ProjectSlots(tree, root, spatial.Cylinder{Radius: 3.0, Concave: true}, nodeToSlot)
	if len(placements) != 7 {
		t.Fatalf("projected %d panels, want 7", len(placements))
	}
}
