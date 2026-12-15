// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec_test

import (
	"bytes"
	"errors"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

func TestSchemaStructuralRejections(t *testing.T) {
	invalid := []struct {
		name string
		json string
	}{
		{"array_root", `[]`},
		{"missing_version", `{"root":{"display":"block"}}`},
		{"bad_version", `{"ntlayout":"2","root":{"display":"block"}}`},
		{"missing_root", `{"ntlayout":"1"}`},
		{"unknown_root_key", `{"ntlayout":"1","extra":true,"root":{"display":"block"}}`},
		{"bad_doc_id", `{"ntlayout":"1","id":"bad id","root":{"display":"block"}}`},
		{"unknown_node_key", `{"ntlayout":"1","root":{"display":"block","unknown":1}}`},
		{"slot_with_children", `{"ntlayout":"1","root":{"slot":"leaf","children":[{"display":"block"}]}}`},
		{"missing_when", `{"ntlayout":"1","root":{"display":"block","breakpoints":[{"display":"none"}]}}`},
		{"empty_when", `{"ntlayout":"1","root":{"display":"block","breakpoints":[{"when":{},"display":"none"}]}}`},
		{"unknown_when_key", `{"ntlayout":"1","root":{"display":"block","breakpoints":[{"when":{"orientation":"landscape"},"display":"none"}]}}`},
		{"zero_aspect_ratio", `{"ntlayout":"1","root":{"display":"block","aspect-ratio":0}}`},
		{"non_int_order", `{"ntlayout":"1","root":{"display":"block","order":1.5}}`},
		{"neg_flex_grow", `{"ntlayout":"1","root":{"display":"block","flex-grow":-1}}`},
		{"bad_edges_key", `{"ntlayout":"1","root":{"display":"block","padding":{"top":4,"middle":2}}}`},
		{"bad_overflow_key", `{"ntlayout":"1","root":{"display":"block","overflow":{"x":"clip","z":"scroll"}}}`},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := spec.ParseJSON([]byte(tc.json)); err == nil {
				t.Fatalf("expected ParseJSON(%s) to fail", tc.name)
			}
		})
	}
}

func TestUnitErrorAndVarErrorRejection(t *testing.T) {
	badUnits := []struct {
		name string
		json string
		unit string
	}{
		{
			name: "pt_width",
			json: `{"ntlayout":"1","root":{"display":"block","width":"12pt"}}`,
			unit: "pt",
		},
		{
			name: "em_track",
			json: `{"ntlayout":"1","root":{"display":"grid","columns":"2em 1fr"}}`,
			unit: "em",
		},
		{
			name: "vw_breakpoint",
			json: `{"ntlayout":"1","root":{"display":"block","breakpoints":[{"when":{"max-width":"50vw"},"display":"none"}]}}`,
			unit: "vw",
		},
	}
	for _, tc := range badUnits {
		t.Run(tc.name, func(t *testing.T) {
			_, err := spec.ParseJSON([]byte(tc.json))
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			var ue *spec.UnitError
			if !errors.As(err, &ue) {
				t.Fatalf("expected *spec.UnitError, got %T (%v)", err, err)
			}
			if ue.Unit != tc.unit {
				t.Fatalf("UnitError.Unit = %q, want %q", ue.Unit, tc.unit)
			}
		})
	}

	t.Run("undefined_var", func(t *testing.T) {
		_, err := spec.ParseJSON([]byte(`{"ntlayout":"1","root":{"display":"grid","columns":"$missing 1fr"}}`))
		var ve *spec.VarError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *spec.VarError, got %T (%v)", err, err)
		}
	})

	t.Run("recursive_var", func(t *testing.T) {
		_, err := spec.ParseJSON([]byte(`{"ntlayout":"1","vars":{"$a":"10ch","$b":"$a"},"root":{"display":"block"}}`))
		var ve *spec.VarError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *spec.VarError, got %T (%v)", err, err)
		}
	})
}

func TestYAMLLoaderAndAnchorDuplicateRejection(t *testing.T) {
	validYAML := `
ntlayout: "1"
id: yaml-demo
vars:
  $sidebar: 28ch
root:
  id: shell
  display: grid
  columns: $sidebar 1fr
  rows: 1row 1fr
  grid-template-areas:
    - "header header"
    - "nav main"
  children:
    - id: hdr
      slot: header
      grid-area: header
    - id: nav
      slot: nav
      grid-area: nav
    - id: main
      slot: main
      grid-area: main
`
	tree, root, slots, err := spec.LoadTreeYAML([]byte(validYAML))
	if err != nil {
		t.Fatalf("LoadTreeYAML failed: %v", err)
	}
	if len(slots) != 3 {
		t.Fatalf("expected 3 slots, got %d", len(slots))
	}

	// Verify Go builder produces byte-for-byte identical canonical JSON!
	builtJSON, err := spec.NewDocument("yaml-demo").
		Var("$sidebar", "28ch").
		Root(
			spec.Grid("shell").
				Columns("$sidebar 1fr").
				Rows("1row 1fr").
				Areas("header header", "nav main").
				Children(
					spec.Slot("header").ID("hdr").Area("header"),
					spec.Slot("nav").ID("nav").Area("nav"),
					spec.Slot("main").ID("main").Area("main"),
				),
		).
		MarshalJSON()
	if err != nil {
		t.Fatalf("DocumentBuilder.MarshalJSON: %v", err)
	}
	yamlJSON, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON: %v", err)
	}
	if !bytes.Equal(builtJSON, yamlJSON) {
		t.Fatalf("Go builder vs YAML canonical JSON mismatch:\n--- builder ---\n%s\n--- yaml ---\n%s", builtJSON, yamlJSON)
	}

	// Reject YAML anchors:
	anchorYAML := `
ntlayout: "1"
root: &r
  display: block
`
	if _, err := spec.ParseYAML([]byte(anchorYAML)); err == nil {
		t.Fatal("expected YAML anchor to be rejected")
	}

	// Reject duplicate YAML keys:
	dupYAML := `
ntlayout: "1"
root:
  display: block
  display: flex
`
	if _, err := spec.ParseYAML([]byte(dupYAML)); err == nil {
		t.Fatal("expected duplicate YAML key to be rejected")
	}
}

func TestBreakpointsAndLiveVarSplitterResize(t *testing.T) {
	studioSpec := `{
  "ntlayout": "1",
  "id": "studio",
  "vars": { "$right-pane": "40ch" },
  "root": {
    "id": "shell",
    "display": "grid",
    "columns": "1fr 1ch $right-pane",
    "rows": "1row 1fr",
    "grid-template-areas": ["bar bar bar", "ed div vw"],
    "breakpoints": [
      {
        "when": { "max-width": "75ch" },
        "columns": "1fr",
        "grid-template-areas": ["bar", "ed"]
      }
    ],
    "children": [
      { "id": "bar", "slot": "bar", "grid-area": "bar" },
      { "id": "ed", "slot": "editor", "grid-area": "ed" },
      { "id": "div", "slot": "divider", "grid-area": "div", "breakpoints": [{ "when": { "max-width": "75ch" }, "display": "none" }] },
      { "id": "vw", "slot": "viewer", "grid-area": "vw", "breakpoints": [{ "when": { "max-width": "75ch" }, "display": "none" }] }
    ]
  }
}`
	tree, root, slots, err := spec.LoadTreeJSON([]byte(studioSpec))
	if err != nil {
		t.Fatalf("LoadTreeJSON: %v", err)
	}
	beforeCanon, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON: %v", err)
	}

	// Solve at 120x30 wide viewport:
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](120, 30)); err != nil {
		t.Fatalf("EvaluateBreakpoints(120x30): %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(30)))
	if got := tree.Layout(slots["viewer"][0]).Size.Width; got != 40 {
		t.Fatalf("viewer width at 120x30 = %v, want 40", got)
	}
	if got := tree.Layout(slots["editor"][0]).Size.Width; got != 79 {
		t.Fatalf("editor width at 120x30 = %v, want 79", got)
	}

	// Simulate dragging splitter: $right-pane = 50ch:
	tree.SetVar("$right-pane", "50ch")
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](120, 30)); err != nil {
		t.Fatalf("EvaluateBreakpoints after SetVar: %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(120), ntlayout.Definite(30)))
	if got := tree.Layout(slots["viewer"][0]).Size.Width; got != 50 {
		t.Fatalf("viewer width after splitter drag = %v, want 50", got)
	}

	// Collapse below 76ch (e.g. 70x24):
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](70, 24)); err != nil {
		t.Fatalf("EvaluateBreakpoints(70x24): %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(70), ntlayout.Definite(24)))
	if got := tree.Layout(slots["viewer"][0]).Size.Width; got != 0 {
		t.Fatalf("viewer width at 70x24 = %v, want 0 (display:none)", got)
	}
	if got := tree.Layout(slots["editor"][0]).Size.Width; got != 70 {
		t.Fatalf("editor width at 70x24 = %v, want 70", got)
	}

	// Restore $right-pane = 40ch and verify MarshalTreeJSON STILL matches beforeCanon byte-for-byte!
	tree.SetVar("$right-pane", "40ch")
	afterCanon, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON after breakpoints: %v", err)
	}
	if !bytes.Equal(beforeCanon, afterCanon) {
		t.Fatalf("MarshalTreeJSON mutated after breakpoint evaluation:\n--- before ---\n%s\n--- after ---\n%s", beforeCanon, afterCanon)
	}
}
