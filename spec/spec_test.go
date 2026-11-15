// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

func TestSpecMarkdownExamplesValidateAndRoundTrip(t *testing.T) {
	mdBytes, err := os.ReadFile("../SPEC.md")
	if err != nil {
		t.Fatalf("ReadFile(../SPEC.md): %v", err)
	}
	lines := strings.Split(string(mdBytes), "\n")
	var blocks []string
	var cur []string
	inJSON := false
	for _, ln := range lines {
		if strings.HasPrefix(ln, "```json") {
			inJSON = true
			cur = nil
			continue
		}
		if inJSON && strings.HasPrefix(ln, "```") {
			inJSON = false
			block := strings.Join(cur, "\n")
			if strings.Contains(block, `"ntlayout"`) {
				blocks = append(blocks, block)
			}
			continue
		}
		if inJSON {
			cur = append(cur, ln)
		}
	}
	if len(blocks) < 2 {
		t.Fatalf("expected at least 2 full ntlayout JSON examples in SPEC.md, got %d", len(blocks))
	}

	for i, blk := range blocks {
		tree1, root1, slots1, err := spec.LoadTreeJSON([]byte(blk))
		if err != nil {
			t.Fatalf("SPEC.md example #%d LoadTreeJSON failed: %v", i, err)
		}
		if len(slots1) == 0 {
			t.Fatalf("SPEC.md example #%d produced 0 slots", i)
		}

		canon1, err := spec.MarshalTreeJSON(tree1, root1)
		if err != nil {
			t.Fatalf("SPEC.md example #%d MarshalTreeJSON failed: %v", i, err)
		}

		tree2, root2, _, err := spec.LoadTreeJSON(canon1)
		if err != nil {
			t.Fatalf("SPEC.md example #%d reload canonical JSON failed: %v\ncanonical:\n%s", i, err, canon1)
		}
		canon2, err := spec.MarshalTreeJSON(tree2, root2)
		if err != nil {
			t.Fatalf("SPEC.md example #%d second MarshalTreeJSON failed: %v", i, err)
		}
		if !bytes.Equal(canon1, canon2) {
			t.Fatalf("SPEC.md example #%d canonical round-trip mismatch:\n--- canon1 ---\n%s\n--- canon2 ---\n%s", i, canon1, canon2)
		}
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
