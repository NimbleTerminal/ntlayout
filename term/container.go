// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term

import (
	"image"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

// BoundsMsg is sent by [Container] to child [tea.Model]s whenever a slot's
// solved terminal cell geometry or visibility changes.
//
// In addition to standard [tea.WindowSizeMsg] (which carries Content.Width and
// Content.Height), BoundsMsg provides absolute terminal screen coordinates
// (Content.X, Content.Y) and Visible so Kitty graphics models (such as
// ntpicture.Picture and ntnodegraph/editor) can call SetScreenOffset, SetSize,
// and SetVisible accurately.
type BoundsMsg struct {
	Slot    string
	Node    ntlayout.NodeID
	Outer   CellRect
	Content CellRect
	Visible bool
}

// SlotRenderer renders styled ANSI text for a given solved content [CellRect].
type SlotRenderer func(rect CellRect) string

// Container is a Bubble Tea v2 [tea.Model] that manages a solved [ntlayout.ArenaTree],
// evaluates responsive viewport breakpoints and live `$vars`, dispatches
// [tea.WindowSizeMsg] and [BoundsMsg] to child models, routes mouse and keyboard
// input, and composites child views onto a Lip Gloss v2 canvas.
type Container struct {
	tree       *ntlayout.ArenaTree
	root       ntlayout.NodeID
	slotToNode map[string]ntlayout.NodeID
	idToNode   map[string]ntlayout.NodeID
	nodeToSlot map[ntlayout.NodeID]string
	slotOrder  []string

	models    map[string]tea.Model
	renderers map[string]SlotRenderer
	scroll    map[ntlayout.NodeID]image.Point
	applied   map[string]BoundsMsg

	focusedSlot       string
	capturedMouseSlot string
	cols              int
	rows              int
	hasSize           bool
	dirtySolve        bool
	solved            Solved
	borderGlyphs      BorderGlyphs
	borderStyle       lipgloss.Style
	mergeBorders      bool
	altScreen         bool
	mouseMode         tea.MouseMode

	splitters           []Splitter
	splitterOverrides   map[string]bool
	activeSplitter      int
	hoveredSplitter     int
	dragStartMouse      image.Point
	dragStartCells      int
	dragLastCells       int
	lastSplitClickIdx   int
	lastSplitClickTime  time.Time
	splitterHoverStyle  lipgloss.Style
	splitterActiveStyle lipgloss.Style
}

// NewContainer constructs a [Container] around an existing [ntlayout.ArenaTree].
func NewContainer(tree *ntlayout.ArenaTree, root ntlayout.NodeID) *Container {
	c := &Container{
		tree:                tree,
		root:                root,
		slotToNode:          make(map[string]ntlayout.NodeID),
		idToNode:            make(map[string]ntlayout.NodeID),
		nodeToSlot:          make(map[ntlayout.NodeID]string),
		models:              make(map[string]tea.Model),
		renderers:           make(map[string]SlotRenderer),
		scroll:              make(map[ntlayout.NodeID]image.Point),
		applied:             make(map[string]BoundsMsg),
		splitterOverrides:   make(map[string]bool),
		dirtySolve:          true,
		borderGlyphs:        BorderLight,
		mouseMode:           tea.MouseModeCellMotion,
		activeSplitter:      -1,
		hoveredSplitter:     -1,
		lastSplitClickIdx:   -1,
		splitterHoverStyle:  lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")),
		splitterActiveStyle: lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Bold(true),
	}
	c.indexSlots()
	return c
}

// NewContainerFromSpec builds a [Container] from a validated [spec.Document] and
// validates its unit hints against policy.
func NewContainerFromSpec(doc *spec.Document, policy UnitPolicy) (*Container, error) {
	tree, root, _, err := spec.BuildTree(doc)
	if err != nil {
		return nil, err
	}
	if err := ValidateAndScaleTree(tree, root, policy); err != nil {
		return nil, err
	}
	return NewContainer(tree, root), nil
}

func (c *Container) indexSlots() {
	c.slotToNode = make(map[string]ntlayout.NodeID)
	c.idToNode = make(map[string]ntlayout.NodeID)
	c.nodeToSlot = make(map[ntlayout.NodeID]string)
	c.slotOrder = c.slotOrder[:0]
	if c.tree == nil || !c.tree.Valid(c.root) {
		return
	}
	var walk func(id ntlayout.NodeID)
	walk = func(id ntlayout.NodeID) {
		meta := c.tree.Meta(id)
		if meta.ID != "" {
			if _, exists := c.idToNode[meta.ID]; !exists {
				c.idToNode[meta.ID] = id
			}
		}
		slot := meta.Slot
		if slot == "" && meta.ID != "" && len(c.tree.Children(id)) == 0 {
			slot = meta.ID
		}
		if slot != "" {
			if _, exists := c.slotToNode[slot]; !exists {
				c.slotToNode[slot] = id
				c.nodeToSlot[id] = slot
				c.slotOrder = append(c.slotOrder, slot)
			}
		}
		for _, ch := range c.tree.Children(id) {
			walk(ch)
		}
	}
	walk(c.root)
	if c.focusedSlot == "" && len(c.slotOrder) > 0 {
		c.focusedSlot = c.slotOrder[0]
	}
}

// Tree returns the underlying [ntlayout.ArenaTree].
func (c *Container) Tree() *ntlayout.ArenaTree { return c.tree }

// Root returns the root [ntlayout.NodeID].
func (c *Container) Root() ntlayout.NodeID { return c.root }

// Solved returns the most recently solved cell geometry.
func (c *Container) Solved() Solved {
	c.ensureSolved()
	return c.solved
}

// NodeForSlot looks up the [ntlayout.NodeID] bound to slot.
func (c *Container) NodeForSlot(slot string) (ntlayout.NodeID, bool) {
	id, ok := c.slotToNode[slot]
	return id, ok
}

// SetBorderOptions configures border glyph style and junction collapsing.
func (c *Container) SetBorderOptions(glyphs BorderGlyphs, style lipgloss.Style, merge bool) {
	c.borderGlyphs = glyphs
	c.borderStyle = style
	c.mergeBorders = merge
}

// SetViewOptions configures alt-screen and mouse mode on returned [tea.View]s.
func (c *Container) SetViewOptions(altScreen bool, mouseMode tea.MouseMode) {
	c.altScreen = altScreen
	c.mouseMode = mouseMode
}

// SetSlotModel attaches a child [tea.Model] to slot.
func (c *Container) SetSlotModel(slot string, m tea.Model) {
	if m == nil {
		delete(c.models, slot)
		delete(c.applied, slot)
		return
	}
	c.models[slot] = m
	delete(c.applied, slot)
	if c.focusedSlot == "" {
		c.focusedSlot = slot
	}
}

// SlotModel returns the child [tea.Model] attached to slot, if any.
func (c *Container) SlotModel(slot string) tea.Model {
	return c.models[slot]
}

// SetSlotRenderer attaches a stateless render callback to slot.
func (c *Container) SetSlotRenderer(slot string, fn SlotRenderer) {
	if fn == nil {
		delete(c.renderers, slot)
		return
	}
	c.renderers[slot] = fn
}

// SetFocus sets the keyboard-focused slot name.
func (c *Container) SetFocus(slot string) {
	c.focusedSlot = slot
}

// FocusedSlot returns the currently focused slot name.
func (c *Container) FocusedSlot() string {
	return c.focusedSlot
}

// SetScroll sets the cell scroll offset (scrollX, scrollY) for slot.
func (c *Container) SetScroll(slot string, scrollX, scrollY int) {
	if id, ok := c.slotToNode[slot]; ok {
		c.scroll[id] = image.Point{X: max(0, scrollX), Y: max(0, scrollY)}
	}
}

// SetNodeBaseStyle updates id's style (and declarative BaseStyle if present so
// subsequent breakpoint evaluations preserve the change), marks the layout
// dirty, and syncs child model bounds.
func (c *Container) SetNodeBaseStyle(id ntlayout.NodeID, s ntlayout.Style) tea.Cmd {
	if c.tree == nil || !c.tree.Valid(id) {
		return nil
	}
	c.tree.SetBaseStyle(id, s)
	if scaler := c.tree.UnitScaler(); scaler != nil {
		flexHoriz := s.FlexDirection.IsRow()
		if pid, ok := c.tree.Parent(id); ok && pid != ntlayout.NoNode {
			if ps := c.tree.Style(pid); ps != nil && ps.Display == ntlayout.DisplayFlex {
				flexHoriz = ps.FlexDirection.IsRow()
			}
		}
		if scaled, err := ntlayout.ScaleStyle(s, flexHoriz, scaler); err == nil {
			c.tree.SetStyle(id, scaled)
		}
	}
	c.dirtySolve = true
	if c.hasSize {
		_ = spec.EvaluateBreakpoints(c.tree, c.root, ntlayout.NewSize(float32(c.cols), float32(c.rows)))
	}
	return c.syncChildBounds()
}

// SetVar updates a `$var` on the underlying tree (for example `$right-pane`),
// re-evaluates breakpoints/variables, re-solves layout, and dispatches updated
// [tea.WindowSizeMsg] and [BoundsMsg] to affected child models.
func (c *Container) SetVar(name, val string) (tea.Cmd, error) {
	if c.tree == nil {
		return nil, nil
	}
	prev, hadPrev := c.tree.Var(name)
	c.tree.SetVar(name, val)
	var evalErr error
	if c.hasSize {
		evalErr = spec.EvaluateBreakpoints(c.tree, c.root, ntlayout.NewSize(float32(c.cols), float32(c.rows)))
	} else {
		evalErr = spec.RebindVars(c.tree, c.root)
	}
	if evalErr != nil {
		if hadPrev {
			c.tree.SetVar(name, prev)
		} else {
			c.tree.DeleteVar(name)
		}
		return nil, evalErr
	}
	if c.hasSplitterForVar(name) {
		c.splitterOverrides[name] = true
	}
	c.dirtySolve = true
	return c.syncChildBounds(), nil
}

// Resize updates the container's terminal dimensions (cols, rows), evaluates
// breakpoints, solves cell layout, and dispatches [tea.WindowSizeMsg] and
// [BoundsMsg] to affected child models.
func (c *Container) Resize(cols, rows int) tea.Cmd {
	c.cols = max(0, cols)
	c.rows = max(0, rows)
	c.hasSize = true
	c.activeSplitter = -1
	c.hoveredSplitter = -1
	c.lastSplitClickIdx = -1
	c.dirtySolve = true
	if c.tree != nil && c.tree.Valid(c.root) {
		_ = spec.EvaluateBreakpoints(c.tree, c.root, ntlayout.NewSize(float32(c.cols), float32(c.rows)))
	}
	reclampCmds := c.reclampSplitters()
	boundsCmd := c.syncChildBounds()
	if len(reclampCmds) == 0 {
		return boundsCmd
	}
	return tea.Batch(append(reclampCmds, boundsCmd)...)
}

// Init implements [tea.Model].
func (c *Container) Init() tea.Cmd {
	var cmds []tea.Cmd
	for _, slot := range c.sortedModelSlots() {
		if cmd := c.models[slot].Init(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if c.cols > 0 && c.rows > 0 {
		if bcmd := c.syncChildBounds(); bcmd != nil {
			cmds = append(cmds, bcmd)
		}
	}
	return tea.Batch(cmds...)
}

// Update implements [tea.Model].
func (c *Container) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		cmd := c.Resize(m.Width, m.Height)
		return c, cmd

	case tea.MouseMsg:
		c.ensureSolved()
		if len(c.splitters) > 0 {
			if handled, scmd := c.handleSplitterMouse(m); handled {
				return c, scmd
			}
		}

		if c.capturedMouseSlot != "" {
			slot := c.capturedMouseSlot
			if _, isRelease := m.(tea.MouseReleaseMsg); isRelease {
				c.capturedMouseSlot = ""
			}
			if child, hasModel := c.models[slot]; hasModel {
				if id, ok := c.slotToNode[slot]; ok {
					content, _ := c.solved.ContentRect(id)
					localMsg := TranslateMouse(m, -content.X, -content.Y)
					next, cmd := child.Update(localMsg)
					c.models[slot] = next
					return c, cmd
				}
			}
			c.capturedMouseSlot = ""
		}

		ev := m.Mouse()
		hits := c.solved.HitTest(ev.X, ev.Y)
		for _, id := range hits {
			slot, ok := c.nodeToSlot[id]
			if !ok {
				continue
			}
			child, hasModel := c.models[slot]
			if !hasModel {
				continue
			}
			if _, isClick := m.(tea.MouseClickMsg); isClick {
				c.focusedSlot = slot
				if ev.Button == tea.MouseLeft {
					c.capturedMouseSlot = slot
				}
			}
			content, _ := c.solved.ContentRect(id)
			localMsg := TranslateMouse(m, -content.X, -content.Y)
			next, cmd := child.Update(localMsg)
			c.models[slot] = next
			return c, cmd
		}
		return c, nil

	case tea.KeyMsg:
		if child, ok := c.models[c.focusedSlot]; ok {
			next, cmd := child.Update(msg)
			c.models[c.focusedSlot] = next
			return c, cmd
		}
		return c, nil
	}

	// Broadcast custom / async messages to all child models in deterministic slot order.
	var cmds []tea.Cmd
	for _, slot := range c.sortedModelSlots() {
		next, cmd := c.models[slot].Update(msg)
		c.models[slot] = next
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return c, tea.Batch(cmds...)
}

// RenderString renders the composed terminal frame as a plain string.
func (c *Container) RenderString() string {
	c.ensureSolved()
	views := make(map[ntlayout.NodeID]string, len(c.models)+len(c.renderers))
	for _, box := range c.solved.Order {
		slot, ok := c.nodeToSlot[box.ID]
		if !ok {
			continue
		}
		vis := box.Content.Intersect(box.Clip)
		if vis.Empty() {
			continue
		}
		if fn, hasFn := c.renderers[slot]; hasFn {
			views[box.ID] = fn(box.Content)
			continue
		}
		if m, hasM := c.models[slot]; hasM {
			views[box.ID] = m.View().Content
		}
	}
	return Render(c.solved, RenderOptions{
		Views:        views,
		Scroll:       c.scroll,
		BorderGlyphs: c.borderGlyphs,
		BorderStyle:  c.borderStyle,
		MergeBorders: c.mergeBorders,
		Highlights:   c.splitterHighlights(),
	})
}

// View implements [tea.Model].
func (c *Container) View() tea.View {
	v := tea.NewView(c.RenderString())
	v.AltScreen = c.altScreen
	v.MouseMode = c.mouseMode
	return v
}

func (c *Container) ensureSolved() {
	if !c.dirtySolve {
		return
	}
	c.solved = Solve(c.tree, c.root, c.cols, c.rows)
	c.dirtySolve = false
}

func (c *Container) syncChildBounds() tea.Cmd {
	c.ensureSolved()
	var cmds []tea.Cmd
	for _, slot := range c.sortedModelSlots() {
		id, ok := c.slotToNode[slot]
		var nextBounds BoundsMsg
		nextBounds.Slot = slot
		nextBounds.Node = id
		if ok {
			if box, visible := c.solved.Box(id); visible {
				vis := box.Content.Intersect(box.Clip)
				nextBounds.Outer = box.Outer
				nextBounds.Content = box.Content
				nextBounds.Visible = !vis.Empty()
			}
		}

		prev, hadPrev := c.applied[slot]
		if hadPrev && prev == nextBounds {
			continue
		}
		c.applied[slot] = nextBounds

		child := c.models[slot]
		if nextBounds.Visible && (!hadPrev || prev.Content.Width != nextBounds.Content.Width || prev.Content.Height != nextBounds.Content.Height || !prev.Visible) {
			var wcmd tea.Cmd
			child, wcmd = child.Update(tea.WindowSizeMsg{
				Width:  nextBounds.Content.Width,
				Height: nextBounds.Content.Height,
			})
			if wcmd != nil {
				cmds = append(cmds, wcmd)
			}
		}
		var bcmd tea.Cmd
		child, bcmd = child.Update(nextBounds)
		if bcmd != nil {
			cmds = append(cmds, bcmd)
		}
		c.models[slot] = child
	}
	return tea.Batch(cmds...)
}

func (c *Container) sortedModelSlots() []string {
	slots := make([]string, 0, len(c.models))
	for s := range c.models {
		slots = append(slots, s)
	}
	slices.Sort(slots)
	return slots
}

// TranslateMouse offsets a Bubble Tea v2 [tea.MouseMsg] by (dx, dy) cells while
// preserving its concrete message type (click, release, wheel, or motion).
func TranslateMouse(msg tea.MouseMsg, dx, dy int) tea.MouseMsg {
	switch m := msg.(type) {
	case tea.MouseClickMsg:
		m.X += dx
		m.Y += dy
		return m
	case tea.MouseReleaseMsg:
		m.X += dx
		m.Y += dy
		return m
	case tea.MouseWheelMsg:
		m.X += dx
		m.Y += dy
		return m
	case tea.MouseMotionMsg:
		m.X += dx
		m.Y += dy
		return m
	default:
		return msg
	}
}
