// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec

import (
	"nimbleterminal.dev/ntlayout"
)

// DocumentBuilder constructs a declarative [Document] or [*ntlayout.ArenaTree]
// programmatically with full 1:1 round-trip parity with JSON/YAML specs.
type DocumentBuilder struct {
	doc Document
}

// NewDocument starts building a v1 "ntlayout" Document with optional document id.
func NewDocument(id string) *DocumentBuilder {
	return &DocumentBuilder{
		doc: Document{
			Version: SchemaVersion,
			ID:      id,
		},
	}
}

// Var registers a "$name" variable on the document.
func (b *DocumentBuilder) Var(name, value string) *DocumentBuilder {
	if b.doc.Vars == nil {
		b.doc.Vars = make(map[string]string)
	}
	b.doc.Vars[name] = value
	return b
}

// Root sets the root node of the document.
func (b *DocumentBuilder) Root(root *NodeBuilder) *DocumentBuilder {
	if root != nil {
		b.doc.Root = root.spec
	}
	return b
}

// Document validates via round-trip JSON and returns the constructed *Document.
func (b *DocumentBuilder) Document() (*Document, error) {
	raw, err := MarshalJSON(&b.doc)
	if err != nil {
		return nil, err
	}
	return ParseJSON(raw)
}

// BuildTree validates and constructs an *ntlayout.ArenaTree, root NodeID, and slot index.
func (b *DocumentBuilder) BuildTree() (*ntlayout.ArenaTree, ntlayout.NodeID, map[string][]ntlayout.NodeID, error) {
	doc, err := b.Document()
	if err != nil {
		return nil, 0, nil, err
	}
	return BuildTree(doc)
}

// MarshalJSON validates and serializes the builder into canonical UTF-8 JSON.
func (b *DocumentBuilder) MarshalJSON() ([]byte, error) {
	doc, err := b.Document()
	if err != nil {
		return nil, err
	}
	return MarshalJSON(doc)
}

// NodeBuilder fluently configures a single container or slot leaf node.
type NodeBuilder struct {
	spec NodeSpec
}

// Grid creates a container NodeBuilder with display: "grid".
func Grid(id string) *NodeBuilder {
	return &NodeBuilder{spec: NodeSpec{ID: id, Style: StylePatch{Display: "grid"}}}
}

// Flex creates a container NodeBuilder with display: "flex".
func Flex(id string) *NodeBuilder {
	return &NodeBuilder{spec: NodeSpec{ID: id, Style: StylePatch{Display: "flex"}}}
}

// Block creates a container NodeBuilder with display: "block".
func Block(id string) *NodeBuilder {
	return &NodeBuilder{spec: NodeSpec{ID: id}}
}

// Slot creates a leaf NodeBuilder bound to slotName.
func Slot(slotName string) *NodeBuilder {
	return &NodeBuilder{spec: NodeSpec{Slot: slotName}}
}

// Patch starts a standalone NodeBuilder used to express shallow style overrides inside Breakpoint().
func Patch() *NodeBuilder {
	return &NodeBuilder{}
}

func (n *NodeBuilder) ID(id string) *NodeBuilder          { n.spec.ID = id; return n }
func (n *NodeBuilder) Display(d string) *NodeBuilder      { n.spec.Style.Display = d; return n }
func (n *NodeBuilder) Direction(d string) *NodeBuilder    { n.spec.Style.Direction = d; return n }
func (n *NodeBuilder) BoxSizing(bs string) *NodeBuilder   { n.spec.Style.BoxSizing = bs; return n }
func (n *NodeBuilder) Position(p string) *NodeBuilder     { n.spec.Style.Position = p; return n }
func (n *NodeBuilder) Inset(in string) *NodeBuilder       { n.spec.Style.Inset = in; return n }
func (n *NodeBuilder) Width(w string) *NodeBuilder        { n.spec.Style.Width = w; return n }
func (n *NodeBuilder) Height(h string) *NodeBuilder       { n.spec.Style.Height = h; return n }
func (n *NodeBuilder) MinWidth(w string) *NodeBuilder     { n.spec.Style.MinWidth = w; return n }
func (n *NodeBuilder) MinHeight(h string) *NodeBuilder    { n.spec.Style.MinHeight = h; return n }
func (n *NodeBuilder) MaxWidth(w string) *NodeBuilder     { n.spec.Style.MaxWidth = w; return n }
func (n *NodeBuilder) MaxHeight(h string) *NodeBuilder    { n.spec.Style.MaxHeight = h; return n }
func (n *NodeBuilder) AspectRatio(ar string) *NodeBuilder { n.spec.Style.AspectRatio = ar; return n }
func (n *NodeBuilder) Padding(p string) *NodeBuilder      { n.spec.Style.Padding = p; return n }
func (n *NodeBuilder) Border(b string) *NodeBuilder       { n.spec.Style.Border = b; return n }
func (n *NodeBuilder) Margin(m string) *NodeBuilder       { n.spec.Style.Margin = m; return n }
func (n *NodeBuilder) ScrollbarWidth(sw string) *NodeBuilder {
	n.spec.Style.ScrollbarWidth = sw
	return n
}
func (n *NodeBuilder) Columns(cols string) *NodeBuilder { n.spec.Style.Columns = cols; return n }
func (n *NodeBuilder) Rows(rows string) *NodeBuilder    { n.spec.Style.Rows = rows; return n }
func (n *NodeBuilder) Areas(rows ...string) *NodeBuilder {
	n.spec.Style.GridTemplateAreas = append([]string(nil), rows...)
	return n
}
func (n *NodeBuilder) AutoColumns(ac string) *NodeBuilder { n.spec.Style.AutoColumns = ac; return n }
func (n *NodeBuilder) AutoRows(ar string) *NodeBuilder    { n.spec.Style.AutoRows = ar; return n }
func (n *NodeBuilder) AutoFlow(af string) *NodeBuilder    { n.spec.Style.AutoFlow = af; return n }
func (n *NodeBuilder) Gap(g string) *NodeBuilder          { n.spec.Style.Gap = g; return n }
func (n *NodeBuilder) RowGap(rg string) *NodeBuilder      { n.spec.Style.RowGap = rg; return n }
func (n *NodeBuilder) ColumnGap(cg string) *NodeBuilder   { n.spec.Style.ColumnGap = cg; return n }
func (n *NodeBuilder) Area(a string) *NodeBuilder         { n.spec.Style.GridArea = a; return n }
func (n *NodeBuilder) GridRow(r string) *NodeBuilder      { n.spec.Style.GridRow = r; return n }
func (n *NodeBuilder) GridColumn(c string) *NodeBuilder   { n.spec.Style.GridColumn = c; return n }
func (n *NodeBuilder) FlexDirection(fd string) *NodeBuilder {
	n.spec.Style.FlexDirection = fd
	return n
}
func (n *NodeBuilder) FlexWrap(fw string) *NodeBuilder  { n.spec.Style.FlexWrap = fw; return n }
func (n *NodeBuilder) FlexBasis(fb string) *NodeBuilder { n.spec.Style.FlexBasis = fb; return n }
func (n *NodeBuilder) JustifyContent(jc string) *NodeBuilder {
	n.spec.Style.JustifyContent = jc
	return n
}
func (n *NodeBuilder) AlignContent(ac string) *NodeBuilder { n.spec.Style.AlignContent = ac; return n }
func (n *NodeBuilder) JustifyItems(ji string) *NodeBuilder { n.spec.Style.JustifyItems = ji; return n }
func (n *NodeBuilder) AlignItems(ai string) *NodeBuilder   { n.spec.Style.AlignItems = ai; return n }
func (n *NodeBuilder) JustifySelf(js string) *NodeBuilder  { n.spec.Style.JustifySelf = js; return n }
func (n *NodeBuilder) AlignSelf(as string) *NodeBuilder    { n.spec.Style.AlignSelf = as; return n }

func (n *NodeBuilder) Overflow(o ntlayout.Overflow) *NodeBuilder {
	n.spec.Style.Overflow = &OverflowSpec{X: o, Y: o}
	return n
}

func (n *NodeBuilder) OverflowXY(x, y ntlayout.Overflow) *NodeBuilder {
	n.spec.Style.Overflow = &OverflowSpec{X: x, Y: y}
	return n
}

func (n *NodeBuilder) FlexGrow(g float32) *NodeBuilder {
	n.spec.Style.FlexGrow = &g
	return n
}

func (n *NodeBuilder) FlexShrink(s float32) *NodeBuilder {
	n.spec.Style.FlexShrink = &s
	return n
}

func (n *NodeBuilder) Order(ord int32) *NodeBuilder {
	n.spec.Style.Order = &ord
	return n
}

// Breakpoint appends a viewport-conditional shallow style patch to this node.
func (n *NodeBuilder) Breakpoint(when WhenSpec, patch *NodeBuilder) *NodeBuilder {
	var p StylePatch
	if patch != nil {
		p = patch.spec.Style
	}
	n.spec.Breakpoints = append(n.spec.Breakpoints, BreakpointSpec{
		When:  when,
		Props: p,
	})
	return n
}

// Children attaches child NodeBuilders in order.
func (n *NodeBuilder) Children(children ...*NodeBuilder) *NodeBuilder {
	for _, ch := range children {
		if ch != nil {
			n.spec.Children = append(n.spec.Children, ch.spec)
		}
	}
	return n
}
