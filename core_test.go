// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestDimensionCompactnessAndResolution(t *testing.T) {
	if got := reflect.TypeFor[Dimension]().Size(); got != 8 {
		t.Fatalf("sizeof(Dimension) = %d, want 8 bytes", got)
	}
	if got := (Dimension{}); !got.IsAuto() {
		t.Fatalf("zero-value Dimension should be Auto, got %+v", got)
	}
	if got := Ch(28); got.Value != 28 || got.Unit != UnitCh || got.Kind != DimLength {
		t.Fatalf("Ch(28) = %+v", got)
	}
	if got, ok := Percent(25).Resolve(Some[float32](200)).Unwrap(); !ok || got != 50 {
		t.Fatalf("Percent(25).Resolve(200) = (%v, %v), want (50, true)", got, ok)
	}
	if got := Percent(25).Resolve(None[float32]()); got.IsSome() {
		t.Fatalf("Percent(25).Resolve(None) = %+v, want None", got)
	}
	if _, ok := ParseUnit("em"); ok {
		t.Fatal("expected unknown unit 'em' to be rejected")
	}
}

func TestDefaultStyleInvariants(t *testing.T) {
	s := DefaultStyle()
	if s.BoxSizing != BoxSizingBorderBox {
		t.Fatalf("BoxSizing = %v, want BoxSizingBorderBox", s.BoxSizing)
	}
	if s.Display != DisplayBlock {
		t.Fatalf("Display = %v, want DisplayBlock", s.Display)
	}
	if s.FlexShrink != 1 {
		t.Fatalf("FlexShrink = %v, want 1", s.FlexShrink)
	}
	if !s.Size.Width.IsAuto() || !s.Size.Height.IsAuto() {
		t.Fatalf("Size = %+v, want Auto x Auto", s.Size)
	}
	if s.Margin.Left.Kind != DimLength || s.Margin.Left.Value != 0 {
		t.Fatalf("Margin.Left = %+v, want zero length", s.Margin.Left)
	}
}

func TestCacheSlotIndexCoversAllNineSlots(t *testing.T) {
	some := Some[float32](100)
	none := None[float32]()
	def := Definite(200)
	minC := AvailMin()
	maxC := AvailMax()

	cases := []struct {
		known Size[Option[float32]]
		avail Size[AvailableSpace]
		want  int
	}{
		{NewSize(some, some), NewSize(def, def), 0},
		{NewSize(some, none), NewSize(def, def), 1},
		{NewSize(some, none), NewSize(def, maxC), 1},
		{NewSize(some, none), NewSize(def, minC), 2},
		{NewSize(none, some), NewSize(def, def), 3},
		{NewSize(none, some), NewSize(minC, def), 4},
		{NewSize(none, none), NewSize(def, def), 5},
		{NewSize(none, none), NewSize(maxC, minC), 6},
		{NewSize(none, none), NewSize(minC, def), 7},
		{NewSize(none, none), NewSize(minC, minC), 8},
	}
	seen := make(map[int]bool)
	for _, tc := range cases {
		got := CacheSlotIndex(tc.known, tc.avail)
		if got != tc.want {
			t.Errorf("CacheSlotIndex(%v, %v) = %d, want %d", tc.known, tc.avail, got, tc.want)
		}
		seen[got] = true
	}
	if len(seen) != NumCacheSlots {
		t.Fatalf("covered %d slots, want %d", len(seen), NumCacheSlots)
	}
}

func TestArenaTreeDirtyPropagationAndAbsoluteLayout(t *testing.T) {
	tree := NewTree()
	rootStyle := DefaultStyle()
	rootStyle.Display = DisplayGrid

	flexStyle := DefaultStyle()
	flexStyle.Display = DisplayFlex

	leaf := tree.NewLeaf(DefaultStyle(), func(known Size[Option[float32]], avail Size[AvailableSpace]) Size[float32] {
		return NewSize[float32](24, 3)
	})
	tree.Meta(leaf).Slot = "price-chart"

	panel := tree.NewNode(flexStyle, leaf)
	tree.Meta(panel).ID = "viewer"
	root := tree.NewNode(rootStyle, panel)
	tree.Meta(root).ID = "studio-root"

	// Simulate solved positions and clean state.
	for _, id := range []NodeID{root, panel, leaf} {
		st := tree.NodeState(id)
		st.Dirty = false
		st.Cache.Empty = false
		st.Cache.Final.Valid = true
	}
	tree.NodeState(root).Final = Layout{Location: Point{X: 0, Y: 0}, Size: NewSize[float32](120, 40)}
	tree.NodeState(panel).Final = Layout{Location: Point{X: 72, Y: 1}, Size: NewSize[float32](48, 39)}
	tree.NodeState(leaf).Final = Layout{
		Location: Point{X: 2, Y: 1},
		Size:     NewSize[float32](44, 20),
		Content:  NewSize[float32](44, 20),
		Padding:  Edges{Top: 1, Right: 1, Bottom: 1, Left: 1},
	}

	absLeaf := tree.AbsoluteLayout(leaf)
	if absLeaf.Location != (Point{X: 74, Y: 2}) {
		t.Fatalf("AbsoluteLayout(leaf).Location = %+v, want {74 2}", absLeaf.Location)
	}
	walkLeaf, ok := AbsoluteLayoutFrom(tree, root, leaf)
	if !ok || walkLeaf.Location != absLeaf.Location {
		t.Fatalf("AbsoluteLayoutFrom = (%+v, %v), want %+v", walkLeaf.Location, ok, absLeaf.Location)
	}

	// MarkDirty on leaf must propagate Dirty and clear caches up through panel and root.
	tree.MarkDirty(leaf)
	for _, id := range []NodeID{leaf, panel, root} {
		st := tree.NodeState(id)
		if !st.Dirty {
			t.Errorf("node %d should be marked Dirty", id)
		}
		if st.Cache.Final.Valid {
			t.Errorf("node %d cache should be invalidated", id)
		}
	}

	dbg := Debug(tree, root)
	wantLines := []string{
		`GRID#2 #studio-root [x:0 y:0 w:120 h:40 content:0x0]`,
		`  FLEX#1 #viewer [x:72 y:1 w:48 h:39 content:0x0]`,
		`    LEAF#0 slot="price-chart" [x:2 y:1 w:44 h:20 content:44x20 pad:1,1,1,1]`,
	}
	want := strings.Join(wantLines, "\n") + "\n"
	if dbg != want {
		t.Fatalf("Debug mismatch:\ngot:\n%s\nwant:\n%s", dbg, want)
	}
}

func TestSanitizeAvailableSpace(t *testing.T) {
	if got := SanitizeAvailableSpace(Definite(float32(math.NaN()))); got != Definite(0) {
		t.Fatalf("NaN -> %+v, want Definite(0)", got)
	}
	if got := SanitizeAvailableSpace(Definite(-42)); got != Definite(0) {
		t.Fatalf("-42 -> %+v, want Definite(0)", got)
	}
	if got := SanitizeAvailableSpace(Definite(float32(math.Inf(1)))); got != AvailMax() {
		t.Fatalf("+Inf -> %+v, want AvailMax", got)
	}
}

func TestJSONSchemaFileIsValidJSON(t *testing.T) {
	raw, err := os.ReadFile("spec/ntlayout.schema.json")
	if err != nil {
		t.Fatalf("ReadFile(spec/ntlayout.schema.json): %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid JSON in spec/ntlayout.schema.json: %v", err)
	}
	if parsed["$id"] != "https://nimbleterminal.dev/ntlayout/v1/ntlayout.schema.json" {
		t.Fatalf("unexpected $id: %v", parsed["$id"])
	}
}

func TestSpecMarkdownJSONExamplesParse(t *testing.T) {
	raw, err := os.ReadFile("SPEC.md")
	if err != nil {
		t.Fatalf("ReadFile(SPEC.md): %v", err)
	}
	lines := strings.Split(string(raw), "\n")
	inJSON := false
	var buf strings.Builder
	blocks := 0
	for i, line := range lines {
		if !inJSON && strings.TrimSpace(line) == "```json" {
			inJSON = true
			buf.Reset()
			continue
		}
		if inJSON && strings.TrimSpace(line) == "```" {
			inJSON = false
			blocks++
			var v map[string]any
			if err := json.Unmarshal([]byte(buf.String()), &v); err != nil {
				t.Fatalf("SPEC.md JSON block #%d ending at line %d failed to parse: %v", blocks, i+1, err)
			}
			continue
		}
		if inJSON {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	if blocks < 3 {
		t.Fatalf("expected at least 3 JSON blocks in SPEC.md, found %d", blocks)
	}
}
