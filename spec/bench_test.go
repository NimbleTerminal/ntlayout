// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec_test

import (
	"testing"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

var benchSink any

const benchStudioSpecYAML = `ntlayout: "1"
id: studio-cockpit
vars:
  $sidebar: 28ch
  $inspector: 38ch
  $dock-h: 10row
  $gap: 1ch
root:
  id: shell
  display: grid
  width: 100%
  height: 100%
  rows: 1row 1fr 1row
  children:
    - id: topbar
      display: flex
      justify-content: space-between
      children:
        - id: brand
          slot: brand
          width: 20ch
        - id: tabs
          slot: tabs
          flex-grow: 1
        - id: clock
          slot: clock
          width: 16ch
    - id: workspace
      display: grid
      columns: $sidebar 1fr 1ch $inspector
      gap: $gap
      breakpoints:
        - when:
            max-width: 110ch
          columns: $sidebar 1fr
        - when:
            max-width: 72ch
          columns: 1fr
      children:
        - id: explorer
          slot: explorer
          border: 1ch
          overflow:
            x: clip
            y: scroll
          breakpoints:
            - when:
                max-width: 72ch
              display: none
        - id: center-stack
          display: grid
          rows: 1fr $dock-h
          children:
            - id: editor-a
              slot: editor-a
              border: 1ch
            - id: terminal-dock
              slot: terminal-dock
              border: 1ch
        - id: gutter
          slot: gutter
          breakpoints:
            - when:
                max-width: 110ch
              display: none
        - id: inspector
          slot: inspector
          border: 1ch
          breakpoints:
            - when:
                max-width: 110ch
              display: none
    - id: statusbar
      slot: statusbar
`

func canonStudioJSON(tb testing.TB) []byte {
	tb.Helper()
	doc, err := spec.ParseYAML([]byte(benchStudioSpecYAML))
	if err != nil {
		tb.Fatal(err)
	}
	raw, err := spec.MarshalJSON(doc)
	if err != nil {
		tb.Fatal(err)
	}
	return raw
}

func BenchmarkParseJSON(b *testing.B) {
	raw := canonStudioJSON(b)
	var doc *spec.Document
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		var err error
		doc, err = spec.ParseJSON(raw)
		if err != nil {
			b.Fatal(err)
		}
	}
	benchSink = doc
}

func BenchmarkParseYAML(b *testing.B) {
	raw := []byte(benchStudioSpecYAML)
	var doc *spec.Document
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		var err error
		doc, err = spec.ParseYAML(raw)
		if err != nil {
			b.Fatal(err)
		}
	}
	benchSink = doc
}

func BenchmarkBuildTree(b *testing.B) {
	doc, err := spec.ParseYAML([]byte(benchStudioSpecYAML))
	if err != nil {
		b.Fatal(err)
	}
	var tree *ntlayout.ArenaTree
	b.ReportAllocs()
	for b.Loop() {
		tree, _, _, err = spec.BuildTree(doc)
		if err != nil {
			b.Fatal(err)
		}
	}
	benchSink = tree
}

func BenchmarkEvaluateBreakpoints(b *testing.B) {
	doc, err := spec.ParseYAML([]byte(benchStudioSpecYAML))
	if err != nil {
		b.Fatal(err)
	}
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		b.Fatal(err)
	}
	wide := ntlayout.NewSize[float32](140, 42)
	narrow := ntlayout.NewSize[float32](64, 24)
	flip := false
	b.ReportAllocs()
	for b.Loop() {
		flip = !flip
		vp := wide
		if flip {
			vp = narrow
		}
		if err := spec.EvaluateBreakpoints(tree, root, vp); err != nil {
			b.Fatal(err)
		}
	}
	benchSink = tree.Style(root)
}

func BenchmarkMarshalTreeJSON(b *testing.B) {
	doc, err := spec.ParseYAML([]byte(benchStudioSpecYAML))
	if err != nil {
		b.Fatal(err)
	}
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		b.Fatal(err)
	}
	var out []byte
	b.ReportAllocs()
	for b.Loop() {
		out, err = spec.MarshalTreeJSON(tree, root)
		if err != nil {
			b.Fatal(err)
		}
	}
	b.SetBytes(int64(len(out)))
	benchSink = out
}
