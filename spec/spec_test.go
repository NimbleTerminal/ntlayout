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

func TestFlexBasisLiveVarRebindAndActiveVarProvenance(t *testing.T) {
	flexSpec := `{
  "ntlayout": "1",
  "id": "flex-split",
  "vars": {
    "$gap": "1ch",
    "$small": "20ch",
    "$w": "20ch"
  },
  "root": {
    "display": "flex",
    "width": "100%",
    "height": "100%",
    "gap": "$gap",
    "children": [
      {
        "id": "left",
        "slot": "left",
        "flex-shrink": 0,
        "flex-basis": "$w",
        "breakpoints": [
          { "when": { "max-width": "50ch" }, "flex-basis": "$small" }
        ]
      },
      {
        "id": "right",
        "slot": "right",
        "flex-grow": 1
      }
    ]
  }
}`
	tree, root, slots, err := spec.LoadTreeJSON([]byte(flexSpec))
	if err != nil {
		t.Fatalf("LoadTreeJSON: %v", err)
	}
	beforeCanon, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON: %v", err)
	}

	leftID := slots["left"][0]
	rightID := slots["right"][0]
	if got := tree.Meta(leftID).ActiveVarRefs["flex-basis"]; got != "$w" {
		t.Fatalf("initial ActiveVarRefs[flex-basis] = %q, want $w", got)
	}

	// Live-update $w and $gap via SetVar + EvaluateBreakpoints at 80x24:
	tree.SetVar("$w", "25ch")
	tree.SetVar("$gap", "2ch")
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](80, 24)); err != nil {
		t.Fatalf("EvaluateBreakpoints(80x24): %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(80), ntlayout.Definite(24)))
	if got := tree.Layout(leftID).Size.Width; got != 25 {
		t.Fatalf("left width after $w=25ch = %v, want 25", got)
	}
	if got := tree.Layout(rightID).Size.Width; got != 53 {
		t.Fatalf("right width after $w=25ch,$gap=2ch = %v, want 53", got)
	}
	if got := tree.Meta(leftID).ActiveVarRefs["flex-basis"]; got != "$w" {
		t.Fatalf("wide ActiveVarRefs[flex-basis] = %q, want $w", got)
	}

	// Set $w back to 20ch so $w and $small have identical resolved dimensions (20ch),
	// then evaluate at 40x24 (<= 50ch): ActiveVarRefs must distinguish "$small" from "$w",
	// while base VarRefs preserves "$w" for canonical spec serialization.
	tree.SetVar("$w", "20ch")
	tree.SetVar("$gap", "1ch")
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](40, 24)); err != nil {
		t.Fatalf("EvaluateBreakpoints(40x24): %v", err)
	}
	if got := tree.Meta(leftID).ActiveVarRefs["flex-basis"]; got != "$small" {
		t.Fatalf("narrow ActiveVarRefs[flex-basis] = %q, want $small", got)
	}
	if got := tree.Meta(leftID).VarRefs["flex-basis"]; got != "$w" {
		t.Fatalf("base VarRefs[flex-basis] = %q, want $w", got)
	}

	afterCanon, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON after breakpoints: %v", err)
	}
	if !bytes.Equal(beforeCanon, afterCanon) {
		t.Fatalf("MarshalTreeJSON mutated:\n--- before ---\n%s\n--- after ---\n%s", beforeCanon, afterCanon)
	}
}

func TestGapLonghandOverridePreservedOnVarRebindAndSerialization(t *testing.T) {
	raw := `{
  "ntlayout": "1",
  "vars": { "$g": "2ch" },
  "root": {
    "display": "grid",
    "width": "100%",
    "height": "100%",
    "columns": "1fr 1fr",
    "rows": "1fr 1fr",
    "gap": "$g",
    "column-gap": "7ch",
    "children": [
      { "id": "a", "slot": "a" },
      { "id": "b", "slot": "b" },
      { "id": "c", "slot": "c" },
      { "id": "d", "slot": "d" }
    ]
  }
}`
	tree, root, slots, err := spec.LoadTreeJSON([]byte(raw))
	if err != nil {
		t.Fatalf("LoadTreeJSON: %v", err)
	}

	// Initial solve at 27x22: column-gap=7ch -> cols of width 10 at X=0 and X=17;
	// row-gap=$g (2ch) -> rows of height 10 at Y=0 and Y=12.
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](27, 22)); err != nil {
		t.Fatalf("EvaluateBreakpoints initial: %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(27), ntlayout.Definite(22)))
	if gotX := tree.Layout(slots["b"][0]).Location.X; gotX != 17 {
		t.Fatalf("b.X initial = %v, want 17 (column-gap 7ch)", gotX)
	}
	if gotY := tree.Layout(slots["c"][0]).Location.Y; gotY != 12 {
		t.Fatalf("c.Y initial = %v, want 12 (row-gap 2ch)", gotY)
	}

	// Rebind $g -> 6ch: row-gap must update to 6ch while column-gap remains 7ch.
	tree.SetVar("$g", "6ch")
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](27, 26)); err != nil {
		t.Fatalf("EvaluateBreakpoints after SetVar: %v", err)
	}
	ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(27), ntlayout.Definite(26)))
	if gotX := tree.Layout(slots["b"][0]).Location.X; gotX != 17 {
		t.Fatalf("b.X after $g=6ch = %v, want 17 (column-gap 7ch preserved)", gotX)
	}
	if gotY := tree.Layout(slots["c"][0]).Location.Y; gotY != 16 {
		t.Fatalf("c.Y after $g=6ch = %v, want 16 (row-gap 6ch)", gotY)
	}

	// Serialize and reload: both the 7ch column-gap override and live $g row-gap binding must survive.
	serialized, err := spec.MarshalTreeJSON(tree, root)
	if err != nil {
		t.Fatalf("MarshalTreeJSON: %v", err)
	}
	tree2, root2, slots2, err := spec.LoadTreeJSON(serialized)
	if err != nil {
		t.Fatalf("LoadTreeJSON(serialized): %v\n%s", err, serialized)
	}
	tree2.SetVar("$g", "4ch")
	if err := spec.EvaluateBreakpoints(tree2, root2, ntlayout.NewSize[float32](27, 24)); err != nil {
		t.Fatalf("EvaluateBreakpoints(reloaded): %v", err)
	}
	ntlayout.ComputeLayout(tree2, root2, ntlayout.NewSize(ntlayout.Definite(27), ntlayout.Definite(24)))
	if gotX := tree2.Layout(slots2["b"][0]).Location.X; gotX != 17 {
		t.Fatalf("reloaded b.X = %v, want 17 (column-gap 7ch preserved)", gotX)
	}
	if gotY := tree2.Layout(slots2["c"][0]).Location.Y; gotY != 14 {
		t.Fatalf("reloaded c.Y = %v, want 14 (row-gap 4ch)", gotY)
	}
}

func TestMixedShorthandVarRebindAndRoundTrip(t *testing.T) {
	t.Run("padding-and-edge-shorthands", func(t *testing.T) {
		raw := `{
  "ntlayout": "1",
  "vars": { "$g": "2ch" },
  "root": {
    "display": "flex",
    "width": "100%",
    "height": "100%",
    "padding": "1ch $g",
    "border": "0 $g",
    "children": [
      {
        "id": "child",
        "slot": "child",
        "flex-grow": 1,
        "margin": "1ch $g 3ch"
      }
    ]
  }
}`
		tree, root, slots, err := spec.LoadTreeJSON([]byte(raw))
		if err != nil {
			t.Fatalf("LoadTreeJSON: %v", err)
		}
		beforeCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON: %v", err)
		}

		childID := slots["child"][0]
		// At 40x20 with $g=2ch:
		// root padding=(1,2,1,2), border=(0,2,0,2) -> inner box X=4..36 (W=32), Y=1..19 (H=18).
		// child margin=(1,2,3,2) -> child X=4+2=6, W=32-4=28; Y=1+1=2, H=18-4=14.
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(40), ntlayout.Definite(20)))
		got := tree.Layout(childID)
		if got.Location.X != 6 || got.Size.Width != 28 || got.Location.Y != 2 || got.Size.Height != 14 {
			t.Fatalf("initial child layout = %+v, want loc=(6,2) size=(28,14)", got)
		}

		// Update $g -> 5ch: horizontal padding/border/margin update to 5ch while vertical literals stay 1ch/0/3ch.
		// root inner X=10..30 (W=20), child margin L/R=5 -> child X=15, W=10; Y=2, H=14.
		tree.SetVar("$g", "5ch")
		if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](40, 20)); err != nil {
			t.Fatalf("EvaluateBreakpoints: %v", err)
		}
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(40), ntlayout.Definite(20)))
		got = tree.Layout(childID)
		if got.Location.X != 15 || got.Size.Width != 10 || got.Location.Y != 2 || got.Size.Height != 14 {
			t.Fatalf("updated child layout = %+v, want loc=(15,2) size=(10,14)", got)
		}

		tree.SetVar("$g", "2ch")
		afterCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON after rebind: %v", err)
		}
		if !bytes.Equal(beforeCanon, afterCanon) {
			t.Fatalf("canonical JSON mismatch:\n--- before ---\n%s\n--- after ---\n%s", beforeCanon, afterCanon)
		}
	})

	t.Run("mixed-gap-shorthand", func(t *testing.T) {
		raw := `{
  "ntlayout": "1",
  "vars": { "$g": "2ch" },
  "root": {
    "display": "grid",
    "width": "100%",
    "height": "100%",
    "columns": "1fr 1fr",
    "rows": "1fr 1fr",
    "gap": "1ch $g",
    "children": [
      { "id": "a", "slot": "a" },
      { "id": "b", "slot": "b" },
      { "id": "c", "slot": "c" },
      { "id": "d", "slot": "d" }
    ]
  }
}`
		tree, root, slots, err := spec.LoadTreeJSON([]byte(raw))
		if err != nil {
			t.Fatalf("LoadTreeJSON: %v", err)
		}
		beforeCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON: %v", err)
		}

		// Initial $g=2ch at 22x21: col-gap=2 -> col0=10, b.X=12; row-gap=1 -> row0=10, c.Y=11.
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(22), ntlayout.Definite(21)))
		if tree.Layout(slots["b"][0]).Location.X != 12 || tree.Layout(slots["c"][0]).Location.Y != 11 {
			t.Fatalf("initial b.X=%v c.Y=%v, want 12 and 11", tree.Layout(slots["b"][0]).Location.X, tree.Layout(slots["c"][0]).Location.Y)
		}

		// Update $g -> 6ch at 26x21: col-gap=6 -> b.X=16; row-gap stays 1 -> c.Y=11.
		tree.SetVar("$g", "6ch")
		if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](26, 21)); err != nil {
			t.Fatalf("EvaluateBreakpoints: %v", err)
		}
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(26), ntlayout.Definite(21)))
		if gotX := tree.Layout(slots["b"][0]).Location.X; gotX != 16 {
			t.Fatalf("updated b.X = %v, want 16 (column-gap 6ch)", gotX)
		}
		if gotY := tree.Layout(slots["c"][0]).Location.Y; gotY != 11 {
			t.Fatalf("updated c.Y = %v, want 11 (row-gap 1ch preserved)", gotY)
		}

		tree.SetVar("$g", "2ch")
		afterCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON after rebind: %v", err)
		}
		if !bytes.Equal(beforeCanon, afterCanon) {
			t.Fatalf("canonical JSON mismatch:\n--- before ---\n%s\n--- after ---\n%s", beforeCanon, afterCanon)
		}
	})

	t.Run("auto-tracks-and-repeat-vars", func(t *testing.T) {
		raw := `{
  "ntlayout": "1",
  "vars": { "$a": "10ch", "$b": "12ch", "$r": "4row" },
  "root": {
    "display": "grid",
    "width": "100%",
    "height": "100%",
    "columns": "$a repeat(2, $b)",
    "auto-rows": "2row $r",
    "children": [
      { "id": "c1", "slot": "c1" },
      { "id": "c2", "slot": "c2" },
      { "id": "c3", "slot": "c3" },
      { "id": "c4", "slot": "c4" }
    ]
  }
}`
		tree, root, slots, err := spec.LoadTreeJSON([]byte(raw))
		if err != nil {
			t.Fatalf("LoadTreeJSON: %v", err)
		}
		beforeCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON: %v", err)
		}

		tree.SetVar("$b", "15ch")
		tree.SetVar("$r", "7row")
		if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](60, 24)); err != nil {
			t.Fatalf("EvaluateBreakpoints: %v", err)
		}
		ntlayout.ComputeLayout(tree, root, ntlayout.NewSize(ntlayout.Definite(60), ntlayout.Definite(24)))
		if gotW := tree.Layout(slots["c2"][0]).Size.Width; gotW != 15 {
			t.Fatalf("c2 width after $b=15ch = %v, want 15", gotW)
		}
		if gotH := tree.Layout(slots["c4"][0]).Size.Height; gotH != 7 {
			t.Fatalf("c4 height after $r=7row = %v, want 7", gotH)
		}

		tree.SetVar("$b", "12ch")
		tree.SetVar("$r", "4row")
		afterCanon, err := spec.MarshalTreeJSON(tree, root)
		if err != nil {
			t.Fatalf("MarshalTreeJSON after rebind: %v", err)
		}
		if !bytes.Equal(beforeCanon, afterCanon) {
			t.Fatalf("canonical JSON mismatch:\n--- before ---\n%s\n--- after ---\n%s", beforeCanon, afterCanon)
		}
	})
}

func TestRebindVarsResetsActiveVarRefsAndIsAtomic(t *testing.T) {
	raw := `{
  "ntlayout": "1",
  "vars": {
    "$small": "12ch",
    "$w": "20ch"
  },
  "root": {
    "display": "flex",
    "width": "100%",
    "height": "100%",
    "children": [
      {
        "id": "first",
        "slot": "first",
        "margin": "0 $w"
      },
      {
        "id": "pane",
        "slot": "pane",
        "width": "$w",
        "padding": "0 $w",
        "breakpoints": [
          { "when": { "max-width": "50ch" }, "width": "$small" }
        ]
      }
    ]
  }
}`
	tree, root, slots, err := spec.LoadTreeJSON([]byte(raw))
	if err != nil {
		t.Fatalf("LoadTreeJSON: %v", err)
	}
	firstID := slots["first"][0]
	paneID := slots["pane"][0]

	// Activate narrow breakpoint (<= 50ch): width becomes $small (12ch).
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](40, 24)); err != nil {
		t.Fatalf("EvaluateBreakpoints(40x24): %v", err)
	}
	if got := tree.Style(paneID).Size.Width; got != ntlayout.Ch(12) {
		t.Fatalf("narrow pane width = %+v, want 12ch", got)
	}
	if got := tree.Meta(paneID).ActiveVarRefs["width"]; got != "$small" {
		t.Fatalf("narrow ActiveVarRefs[width] = %q, want $small", got)
	}

	// RebindVars restores base styles without breakpoints and must synchronize ActiveVarRefs
	// back to "$w" (20ch) instead of leaving stale "$small" (12ch).
	if err := spec.RebindVars(tree, root); err != nil {
		t.Fatalf("RebindVars: %v", err)
	}
	if got := tree.Style(paneID).Size.Width; got != ntlayout.Ch(20) {
		t.Fatalf("rebound pane width = %+v, want 20ch", got)
	}
	if got := tree.Meta(paneID).ActiveVarRefs["width"]; got != "$w" {
		t.Fatalf("rebound ActiveVarRefs[width] = %q, want $w", got)
	}

	// Verify atomicity on error: setting $w="-3ch" passes first.margin ("0 $w") and fails
	// pane.padding ("0 $w"), so neither first.Margin nor pane.ActiveVarRefs may mutate.
	tree.SetVar("$w", "-3ch")
	if err := spec.RebindVars(tree, root); err == nil {
		t.Fatal("expected RebindVars error for negative padding var")
	}
	if got := tree.Style(firstID).Margin.Left; got != ntlayout.Ch(20) {
		t.Fatalf("first.Margin.Left partially mutated on failed RebindVars: %+v, want 20ch", got)
	}
	if err := spec.EvaluateBreakpoints(tree, root, ntlayout.NewSize[float32](40, 24)); err == nil {
		t.Fatal("expected EvaluateBreakpoints error for negative padding var")
	}
	if got := tree.Style(firstID).Margin.Left; got != ntlayout.Ch(20) {
		t.Fatalf("first.Margin.Left partially mutated on failed EvaluateBreakpoints: %+v, want 20ch", got)
	}
	if got := tree.Meta(paneID).ActiveVarRefs["width"]; got != "$w" {
		t.Fatalf("pane.ActiveVarRefs[width] mutated on failed EvaluateBreakpoints: %q, want $w", got)
	}
}
