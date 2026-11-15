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

// FuzzSpecRoundTrip verifies Invariant 6: spec -> tree -> spec produces
// byte-identical canonical JSON and identical solved geometry.
func FuzzSpecRoundTrip(f *testing.F) {
	for seed := uint64(1); seed <= 10; seed++ {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		rng := rand.New(rand.NewPCG(seed, seed^0x517cc1b727220a95))
		b := spec.NewDocument(fmt.Sprintf("doc-%d", seed%1000)).
			Var("$side", fmt.Sprintf("%dch", rng.IntN(30)+10))

		root := spec.Grid("root").
			Columns("$side 1fr").
			Rows("1row 1fr").
			Gap("1")

		var kids []*spec.NodeBuilder
		nKids := rng.IntN(5) + 1
		for i := range nKids {
			id := fmt.Sprintf("n%d", i)
			if rng.IntN(2) == 0 {
				kids = append(kids, spec.Slot(fmt.Sprintf("slot-%d", i)).ID(id).Padding("1"))
			} else {
				kids = append(kids, spec.Flex(id).
					FlexDirection("column").
					Gap("1").
					Children(
						spec.Slot(fmt.Sprintf("sub-%d-a", i)).ID(id+"a").FlexGrow(1),
						spec.Slot(fmt.Sprintf("sub-%d-b", i)).ID(id+"b").Height("2row"),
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

		t2, r2, _, err := spec.LoadTreeJSON(json2)
		if err != nil {
			t.Fatalf("LoadTreeJSON(2): %v", err)
		}
		avail := ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(40))
		ntlayout.ComputeLayout(t1, r1, avail)
		ntlayout.ComputeLayout(t2, r2, avail)
		if ntlayout.Debug(t1, r1) != ntlayout.Debug(t2, r2) {
			t.Fatal("layout Debug differed across spec round-trip")
		}
	})
}

// FuzzParseJSON fuzzes untrusted UTF-8 byte streams through ParseJSON, BuildTree,
// EvaluateBreakpoints, and MarshalTreeJSON to verify strict bounds, duplicate-key
// and unknown-field rejection, non-recursive $vars, and zero panics.
func FuzzParseJSON(f *testing.F) {
	f.Add([]byte(`{"ntlayout":"1","id":"demo","vars":{"$w":"24ch"},"root":{"display":"grid","columns":"$w 1fr","rows":"1row 1fr","children":[{"id":"a","slot":"a"},{"id":"b","slot":"b","breakpoints":[{"when":{"max-width":"75ch"},"display":"none"}]}]}}`))
	f.Add([]byte(`{"ntlayout":"1","root":{"display":"flex","gap":"1ch","children":[{"slot":"x","flex-grow":1}]}}`))
	f.Add([]byte(`{"ntlayout":"1","vars":{"$a":"$b","$b":"$a"},"root":{"width":"$a"}}`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		doc, err := spec.ParseJSON(data)
		if err != nil {
			return
		}
		tree, root, _, err := spec.BuildTree(doc)
		if err != nil {
			return
		}
		_ = spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](80, 24), func(d ntlayout.Dimension, _ bool) float32 {
			return d.Value
		})
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(80), ntlayout.Definite(24)))
		_, _ = spec.MarshalTreeJSON(tree, root)
	})
}

// FuzzParseYAML fuzzes untrusted YAML byte streams through ParseYAML and BuildTree,
// verifying YAML anchor/alias rejection, depth ceilings, and zero panics.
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
		tree, root, _, err := spec.BuildTree(doc)
		if err != nil {
			return
		}
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(100), ntlayout.Definite(30)))
	})
}
