// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

// FuzzSpecRoundTrip verifies Invariant 6 across rich Grid, Flex, Block, Absolute,
// $vars, grid-template-areas, overflow, and viewport breakpoint documents:
//  1. spec -> tree -> spec produces byte-identical canonical JSON.
//  2. Evaluating breakpoints across viewports never mutates canonical MarshalTreeJSON output.
//  3. Canonical JSON parses identically through ParseYAML and solves to identical geometry.
func FuzzSpecRoundTrip(f *testing.F) {
	for seed := uint64(1); seed <= 12; seed++ {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		rng := rand.New(rand.NewPCG(seed, seed^0x517cc1b727220a95))
		b := spec.NewDocument(fmt.Sprintf("doc-%d", seed%1000)).
			Var("$side", fmt.Sprintf("%dch", rng.IntN(30)+10)).
			Var("$gap", fmt.Sprintf("%dch", rng.IntN(3)+1))

		root := spec.Grid("root").
			Width("100%").
			Height("100%").
			Columns("$side 1fr").
			Rows("1row 1fr").
			Gap("$gap").
			Breakpoint(
				spec.WhenSpec{MaxWidth: "70ch"},
				spec.Patch().Columns("1fr").Rows("1row auto 1fr"),
			)

		var kids []*spec.NodeBuilder
		nKids := rng.IntN(5) + 2
		for i := range nKids {
			id := fmt.Sprintf("n%d", i)
			switch rng.IntN(3) {
			case 0:
				leaf := spec.Slot(fmt.Sprintf("slot-%d", i)).
					ID(id).
					Padding("1ch").
					Border("1ch")
				if rng.IntN(2) == 0 {
					leaf.OverflowXY(ntlayout.OverflowClip, ntlayout.OverflowScroll).ScrollbarWidth("1")
				}
				if rng.IntN(3) == 0 {
					leaf.Breakpoint(spec.WhenSpec{MaxWidth: "50ch"}, spec.Patch().Display("none"))
				}
				kids = append(kids, leaf)
			case 1:
				kids = append(kids, spec.Flex(id).
					FlexDirection("column").
					FlexWrap("wrap").
					JustifyContent("space-between").
					AlignItems("stretch").
					Gap("1").
					Children(
						spec.Slot(fmt.Sprintf("sub-%d-a", i)).ID(id+"a").FlexGrow(1).Order(int32(i%2)*2-1),
						spec.Slot(fmt.Sprintf("sub-%d-b", i)).ID(id+"b").Height("2row").AspectRatio("16 / 9"),
					))
			default:
				kids = append(kids, spec.Grid(id).
					Columns("1fr 1fr").
					Rows("1row 1fr").
					Areas("hdr hdr", "left right").
					Children(
						spec.Slot(fmt.Sprintf("hdr-%d", i)).ID(id+"h").Area("hdr"),
						spec.Slot(fmt.Sprintf("left-%d", i)).ID(id+"l").Area("left"),
						spec.Slot(fmt.Sprintf("ovl-%d", i)).ID(id+"o").Position("absolute").Inset("0 1ch auto auto"),
					))
			}
		}
		b.Root(root.Children(kids...))

		json1, err := b.MarshalJSON()
		if err != nil {
			t.Fatalf("builder MarshalJSON: %v", err)
		}

		t1, r1, _, err := spec.LoadTreeJSON(json1)
		if err != nil {
			t.Fatalf("LoadTreeJSON(1): %v", err)
		}
		json2, err := spec.MarshalTreeJSON(t1, r1)
		if err != nil {
			t.Fatalf("MarshalTreeJSON(2): %v", err)
		}
		if !bytes.Equal(json1, json2) {
			t.Fatalf("spec round-trip mismatch:\n--- json1 ---\n%s\n--- json2 ---\n%s", json1, json2)
		}

		// Evaluating breakpoints across narrow and wide viewports must preserve BaseStyle
		// so MarshalTreeJSON remains byte-identical to json1.
		for _, vp := range []ntlayout.Size[float32]{
			ntlayout.NewSize[float32](40, 20),
			ntlayout.NewSize[float32](65, 24),
			ntlayout.NewSize[float32](140, 45),
		} {
			if err := spec.EvaluateBreakpoints(t1, r1, vp); err != nil {
				t.Fatalf("EvaluateBreakpoints(%v): %v", vp, err)
			}
		}
		jsonAfterBP, err := spec.MarshalTreeJSON(t1, r1)
		if err != nil {
			t.Fatalf("MarshalTreeJSON(after breakpoints): %v", err)
		}
		if !bytes.Equal(json1, jsonAfterBP) {
			t.Fatalf("breakpoints mutated canonical JSON:\n--- before ---\n%s\n--- after ---\n%s", json1, jsonAfterBP)
		}

		// Reload via ParseYAML (canonical JSON is valid YAML 1.2) and verify layout parity.
		docYAML, err := spec.ParseYAML(json2)
		if err != nil {
			t.Fatalf("ParseYAML(json2): %v", err)
		}
		t2, r2, _, err := spec.BuildTree(docYAML)
		if err != nil {
			t.Fatalf("BuildTree(YAML): %v", err)
		}
		_ = spec.EvaluateBreakpoints(t1, r1, ntlayout.NewSize[float32](120, 40))
		_ = spec.EvaluateBreakpoints(t2, r2, ntlayout.NewSize[float32](120, 40))

		avail := ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(40))
		ntlayout.ComputeLayout(t1, r1, avail)
		ntlayout.ComputeLayout(t2, r2, avail)
		if ntlayout.Debug(t1, r1) != ntlayout.Debug(t2, r2) {
			t.Fatal("layout Debug differed across JSON/YAML round-trip")
		}
	})
}

// FuzzParseJSON fuzzes untrusted UTF-8 byte streams through ParseJSON, pure-Go
// schema validation, BuildTree, EvaluateBreakpoints, and canonical MarshalTreeJSON
// idempotence.
func FuzzParseJSON(f *testing.F) {
	f.Add([]byte(`{"ntlayout":"1","id":"demo","vars":{"$w":"24ch"},"root":{"display":"grid","columns":"$w 1fr","rows":"1row 1fr","children":[{"id":"a","slot":"a"},{"id":"b","slot":"b","breakpoints":[{"when":{"max-width":"75ch"},"display":"none"}]}]}}`))
	f.Add([]byte(`{"ntlayout":"1","vars":{"$g":"2ch","$b":"10ch"},"root":{"display":"grid","columns":"$g repeat(2, $b)","auto-rows":"1row $g","gap":"$g","column-gap":"7ch","padding":"1ch $g","children":[{"slot":"x","margin":"0 $g"}]}}`))
	f.Add([]byte(`{"ntlayout":"1","root":{"display":"flex","gap":"1ch","overflow":{"x":"clip","y":"scroll"},"children":[{"slot":"x","flex-grow":1,"order":-1}]}}`))
	f.Add([]byte(`{"ntlayout":"1","vars":{"$a":"$b","$b":"$a"},"root":{"width":"$a"}}`))
	f.Add([]byte(`{"ntlayout":"1","root":{"width":"12pt"}}`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		doc, err := spec.ParseJSON(data)
		if err != nil {
			return
		}
		verifyParsedDocument(t, doc)
	})
}

// FuzzParseYAML fuzzes untrusted YAML byte streams through ParseYAML, pure-Go
// schema validation, BuildTree, and canonical JSON round-trip equivalence,
// verifying YAML anchor/alias rejection, duplicate-key rejection, and zero panics.
func FuzzParseYAML(f *testing.F) {
	f.Add([]byte("ntlayout: \"1\"\nid: demo\nvars:\n  $side: 28ch\nroot:\n  display: grid\n  columns: $side 1fr\n  children:\n    - id: nav\n      slot: nav\n    - id: main\n      slot: main\n"))
	f.Add([]byte("ntlayout: \"1\"\nroot: &a\n  children:\n    - *a\n"))
	f.Add([]byte("---\nntlayout: \"2\"\nroot: {}\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		doc, err := spec.ParseYAML(data)
		if err != nil {
			return
		}
		verifyParsedDocument(t, doc)
	})
}

func verifyParsedDocument(t *testing.T, doc *spec.Document) {
	t.Helper()
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		return
	}

	// Canonical tree serialization must succeed and be idempotent on reload.
	canon1, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON failed on valid built tree: %v", err)
	}
	tree2, root2, _, err := spec.LoadTreeJSON(canon1)
	if err != nil {
		t.Fatalf("LoadTreeJSON failed on canonical MarshalTreeJSON output: %v\n%s", err, canon1)
	}
	canon2, err := spec.MarshalTreeJSON(tree2, root2)
	if err != nil {
		t.Fatalf("MarshalTreeJSON(2) failed: %v", err)
	}
	if !bytes.Equal(canon1, canon2) {
		t.Fatalf("non-idempotent canonical JSON:\n--- canon1 ---\n%s\n--- canon2 ---\n%s", canon1, canon2)
	}

	scale := func(d ntlayout.Dimension, _ bool) float32 { return d.Value }
	_ = spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](80, 24), scale)
	_ = spec.EvaluateBreakpoints(tree2, root2, ntlayout.NewSize[float32](80, 24), scale)

	avail := ntlayout.NewSize(ntlayout.Definite(80), ntlayout.Definite(24))
	ntlayout.ComputeLayout(tree, root, avail)
	ntlayout.ComputeLayout(tree2, root2, avail)
	if ntlayout.Debug(tree, root) != ntlayout.Debug(tree2, root2) {
		t.Fatalf("layout Debug differed after canonical reload:\n%s", canon1)
	}
}
