// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package term

import (
	"fmt"
	"image"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"nimbleterminal.dev/ntlayout"
	"nimbleterminal.dev/ntlayout/spec"
)

// SplitterEdge identifies which border edge of Target acts as the mouse drag
// handle, or EdgeGutter when Target itself is a dedicated gutter node/slot.
type SplitterEdge uint8

const (
	EdgeGutter SplitterEdge = iota // Entire Outer rect of Target acts as the drag handle
	EdgeRight                      // Right border column of Target (grows rightward)
	EdgeLeft                       // Left border column of Target (grows leftward)
	EdgeBottom                     // Bottom border row of Target (grows downward)
	EdgeTop                        // Top border row of Target (grows upward)
)

// Axis identifies a horizontal (column width, `ch`) or vertical (row height, `row`) resize axis.
type Axis uint8

const (
	AxisHorizontal Axis = iota // Resizes column width (`%dch`) via mouse X
	AxisVertical               // Resizes row height (`%drow`) via mouse Y
)

// Splitter binds a node border edge or dedicated gutter slot to a `$var` track
// variable on [Container], enabling mouse click-drag resizing, hover/active
// visual highlighting, responsive breakpoint auto-disabling, and double-click
// reset to default.
type Splitter struct {
	// Target is the slot name or node ID whose edge (or full box when Edge == EdgeGutter)
	// acts as the mouse drag handle.
	Target string
	// Edge selects which edge of Target is draggable (EdgeRight, EdgeLeft,
	// EdgeBottom, EdgeTop, or EdgeGutter).
	Edge SplitterEdge
	// Var is the "$name" variable updated during dragging (for example "$map-width").
	Var string
	// Measure optionally names the slot or node ID whose Outer width/height is
	// controlled by Var when Edge == EdgeGutter (defaults to Target).
	Measure string
	// Axis selects horizontal (`ch`) vs vertical (`row`) sizing when Edge == EdgeGutter.
	// Ignored for EdgeRight/EdgeLeft (always AxisHorizontal) and EdgeBottom/EdgeTop (always AxisVertical).
	Axis Axis
	// Invert reverses drag direction when Edge == EdgeGutter (true when Var sizes
	// the pane to the right of or below the gutter, such as "$right-pane").
	// EdgeLeft and EdgeTop automatically invert drag direction.
	Invert bool
	// MinCells is the minimum allowed track size in cells (columns or rows). Defaults to 4 if <= 0.
	MinCells int
	// MaxCells is an optional hard upper bound in cells (0 means unbounded beyond MaxReserve).
	MaxCells int
	// MaxReserve is the minimum number of cells reserved for sibling tracks inside
	// the measured node's parent Content box. Defaults to 4 if <= 0.
	MaxReserve int
	// Default is the CSS/ntlayout track expression restored on double-click or
	// ResetSplitter (defaults to tree.Var(Var) at BindSplitter time).
	Default string
}

// SplitterChangedMsg is emitted by [Container.Update] whenever an interactive
// splitter drag or double-click reset updates a `$var`.
type SplitterChangedMsg struct {
	Var   string
	Value string
	Cells int
	Reset bool
}

// NodeByID looks up a [ntlayout.NodeID] by slot name or declarative node ID.
func (c *Container) NodeByID(name string) (ntlayout.NodeID, bool) {
	if id, ok := c.slotToNode[name]; ok {
		return id, true
	}
	id, ok := c.idToNode[name]
	return id, ok
}

// BindSplitter registers an interactive mouse splitter on c. If s.Default is
// empty and c.tree currently defines s.Var, that initial expression is recorded
// as the double-click / [Container.ResetSplitter] restore value.
func (c *Container) BindSplitter(s Splitter) {
	if s.Default == "" && c.tree != nil && s.Var != "" {
		if cur, ok := c.tree.Var(s.Var); ok {
			s.Default = cur
		}
	}
	c.splitters = append(c.splitters, s)
}

// ClearSplitters removes all bound splitters and clears any active drag state.
func (c *Container) ClearSplitters() {
	c.splitters = nil
	clear(c.splitterOverrides)
	c.activeSplitter = -1
	c.hoveredSplitter = -1
	c.lastSplitClickIdx = -1
}

// SetSplitterStyles customizes the border highlight styles used when hovering
// over or actively dragging a bound splitter.
func (c *Container) SetSplitterStyles(hover, active lipgloss.Style) {
	c.splitterHoverStyle = hover
	c.splitterActiveStyle = active
}

// ActiveSplitter returns the `$var` name of the splitter currently being dragged,
// if any.
func (c *Container) ActiveSplitter() (string, bool) {
	if c.activeSplitter < 0 || c.activeSplitter >= len(c.splitters) {
		return "", false
	}
	return c.splitters[c.activeSplitter].Var, true
}

// ResetSplitter restores the default `$var` expression for varName and returns
// the resulting child-bounds and [SplitterChangedMsg] command batch.
func (c *Container) ResetSplitter(varName string) (tea.Cmd, error) {
	for _, s := range c.splitters {
		if s.Var == varName && s.Default != "" {
			vcmd, err := c.SetVar(s.Var, s.Default)
			if err != nil {
				return nil, err
			}
			delete(c.splitterOverrides, s.Var)
			defVal := s.Default
			vName := s.Var
			notify := func() tea.Msg {
				return SplitterChangedMsg{Var: vName, Value: defVal, Reset: true}
			}
			return tea.Batch(vcmd, notify), nil
		}
	}
	return nil, nil
}

type evaledSplitter struct {
	hitRect  CellRect
	drawRect CellRect
	axis     Axis
	invert   bool
	curCells int
	minCells int
	maxCells int
}

func (c *Container) hasSplitterForVar(varName string) bool {
	if varName == "" {
		return false
	}
	for _, s := range c.splitters {
		if s.Var == varName {
			return true
		}
	}
	return false
}

func slotPaddingRect(box NodeBox) CellRect {
	bLeft := max(0, int(math.Round(float64(box.Border.Left))))
	bTop := max(0, int(math.Round(float64(box.Border.Top))))
	bRight := max(0, int(math.Round(float64(box.Border.Right))))
	bBottom := max(0, int(math.Round(float64(box.Border.Bottom))))
	w := box.Outer.Width - bLeft - bRight
	h := box.Outer.Height - bTop - bBottom
	if w <= 0 || h <= 0 {
		return CellRect{}
	}
	return CellRect{
		X:      box.Outer.X + bLeft,
		Y:      box.Outer.Y + bTop,
		Width:  w,
		Height: h,
	}
}

func (c *Container) isOtherSlotInteriorCell(excludeID ntlayout.NodeID, col, row int) bool {
	for _, slot := range c.slotOrder {
		id, ok := c.slotToNode[slot]
		if !ok || id == excludeID {
			continue
		}
		box, visOK := c.solved.Box(id)
		if !visOK {
			continue
		}
		if box.Content.Intersect(box.Clip).Contains(col, row) {
			return true
		}
		if slotPaddingRect(box).Intersect(box.Clip).Contains(col, row) {
			return true
		}
	}
	return false
}

func (c *Container) evalSplitter(idx int) (evaledSplitter, bool) {
	if idx < 0 || idx >= len(c.splitters) || c.tree == nil {
		return evaledSplitter{}, false
	}
	s := c.splitters[idx]
	targetID, ok := c.NodeByID(s.Target)
	if !ok {
		return evaledSplitter{}, false
	}
	measureName := s.Measure
	if measureName == "" {
		measureName = s.Target
	}
	measureID, ok := c.NodeByID(measureName)
	if !ok || !c.isSplitterVarActive(s, splitterAxis(s), measureID) {
		return evaledSplitter{}, false
	}

	targetBox, ok := c.solved.Box(targetID)
	if !ok || targetBox.Outer.Intersect(targetBox.Clip).Empty() {
		return evaledSplitter{}, false
	}
	measureBox, ok := c.solved.Box(measureID)
	if !ok || measureBox.Outer.Intersect(measureBox.Clip).Empty() {
		return evaledSplitter{}, false
	}

	parentID, parentRect, targetParentRect := c.parentAndTargetRects(targetID, measureID)

	var out evaledSplitter
	switch s.Edge {
	case EdgeGutter:
		out.axis = s.Axis
		out.invert = s.Invert
		vis := targetBox.Outer.Intersect(targetBox.Clip)
		out.drawRect = vis
		out.hitRect = vis

	case EdgeRight:
		out.axis = AxisHorizontal
		out.invert = false
		if targetBox.Outer.X+targetBox.Outer.Width >= targetParentRect.X+targetParentRect.Width {
			return evaledSplitter{}, false
		}
		x0 := targetBox.Outer.X + targetBox.Outer.Width - 1
		y0, h := trimAxisEnds(targetBox.Outer.Y, targetBox.Outer.Height)
		draw := CellRect{X: x0, Y: y0, Width: 1, Height: h}.Intersect(targetBox.Clip)
		if draw.Empty() {
			return evaledSplitter{}, false
		}
		out.drawRect = draw
		out.hitRect = draw
		if x0+1 < targetParentRect.X+targetParentRect.Width {
			out.hitRect.Width = 2
		}

	case EdgeLeft:
		out.axis = AxisHorizontal
		out.invert = true
		if targetBox.Outer.X <= targetParentRect.X {
			return evaledSplitter{}, false
		}
		x0 := targetBox.Outer.X
		y0, h := trimAxisEnds(targetBox.Outer.Y, targetBox.Outer.Height)
		draw := CellRect{X: x0, Y: y0, Width: 1, Height: h}.Intersect(targetBox.Clip)
		if draw.Empty() {
			return evaledSplitter{}, false
		}
		out.drawRect = draw
		out.hitRect = draw
		if x0-1 >= targetParentRect.X {
			out.hitRect.X = x0 - 1
			out.hitRect.Width = 2
		}

	case EdgeBottom:
		out.axis = AxisVertical
		out.invert = false
		if targetBox.Outer.Y+targetBox.Outer.Height >= targetParentRect.Y+targetParentRect.Height {
			return evaledSplitter{}, false
		}
		y0 := targetBox.Outer.Y + targetBox.Outer.Height - 1
		x0, w := trimAxisEnds(targetBox.Outer.X, targetBox.Outer.Width)
		draw := CellRect{X: x0, Y: y0, Width: w, Height: 1}.Intersect(targetBox.Clip)
		if draw.Empty() {
			return evaledSplitter{}, false
		}
		out.drawRect = draw
		out.hitRect = draw
		if y0+1 < targetParentRect.Y+targetParentRect.Height {
			out.hitRect.Height = 2
		}

	case EdgeTop:
		out.axis = AxisVertical
		out.invert = true
		if targetBox.Outer.Y <= targetParentRect.Y {
			return evaledSplitter{}, false
		}
		y0 := targetBox.Outer.Y
		x0, w := trimAxisEnds(targetBox.Outer.X, targetBox.Outer.Width)
		draw := CellRect{X: x0, Y: y0, Width: w, Height: 1}.Intersect(targetBox.Clip)
		if draw.Empty() {
			return evaledSplitter{}, false
		}
		out.drawRect = draw
		out.hitRect = draw
		if y0-1 >= targetParentRect.Y {
			out.hitRect.Y = y0 - 1
			out.hitRect.Height = 2
		}

	default:
		return evaledSplitter{}, false
	}

	var boundsOK bool
	out.curCells, out.minCells, out.maxCells, boundsOK = c.computeSplitterLimits(
		s, out.axis, out.invert, targetBox, measureBox, parentID, parentRect, targetParentRect,
	)
	if !boundsOK {
		return evaledSplitter{}, false
	}
	return out, true
}

func (c *Container) parentAndTargetRects(targetID, measureID ntlayout.NodeID) (parentID ntlayout.NodeID, parentRect, targetParentRect CellRect) {
	parentID = ntlayout.NoNode
	parentRect = CellRect{X: 0, Y: 0, Width: c.cols, Height: c.rows}
	if pid, hasParent := c.tree.Parent(measureID); hasParent && pid != ntlayout.NoNode {
		parentID = pid
		if pbox, pok := c.solved.Box(pid); pok {
			parentRect = pbox.Content
		}
	}
	targetParentRect = parentRect
	if pid, hasParent := c.tree.Parent(targetID); hasParent && pid != ntlayout.NoNode {
		if pbox, pok := c.solved.Box(pid); pok {
			targetParentRect = pbox.Content
		}
	}
	return parentID, parentRect, targetParentRect
}

func (c *Container) bandOverflow(parentID ntlayout.NodeID, parentRect CellRect, measureBox NodeBox, axis Axis) int {
	if axis == AxisHorizontal {
		parentEnd := parentRect.X + parentRect.Width
		maxEnd := measureBox.Outer.X + measureBox.Outer.Width
		if parentID != ntlayout.NoNode && c.tree != nil && c.tree.Valid(parentID) {
			mTop := measureBox.Outer.Y
			mBot := mTop + measureBox.Outer.Height
			for _, cid := range c.tree.Children(parentID) {
				cbox, ok := c.solved.Box(cid)
				if !ok || cbox.Absolute {
					continue
				}
				cTop := cbox.Outer.Y
				cBot := cTop + cbox.Outer.Height
				if cid == measureBox.ID || min(mBot, cBot) > max(mTop, cTop) || (mTop == mBot && cTop == mTop) {
					maxEnd = max(maxEnd, cbox.Outer.X+cbox.Outer.Width)
				}
			}
		}
		return max(0, maxEnd-parentEnd)
	}

	parentEnd := parentRect.Y + parentRect.Height
	maxEnd := measureBox.Outer.Y + measureBox.Outer.Height
	if parentID != ntlayout.NoNode && c.tree != nil && c.tree.Valid(parentID) {
		mLeft := measureBox.Outer.X
		mRight := mLeft + measureBox.Outer.Width
		for _, cid := range c.tree.Children(parentID) {
			cbox, ok := c.solved.Box(cid)
			if !ok || cbox.Absolute {
				continue
			}
			cLeft := cbox.Outer.X
			cRight := cLeft + cbox.Outer.Width
			if cid == measureBox.ID || min(mRight, cRight) > max(mLeft, cLeft) || (mLeft == mRight && cLeft == mLeft) {
				maxEnd = max(maxEnd, cbox.Outer.Y+cbox.Outer.Height)
			}
		}
	}
	return max(0, maxEnd-parentEnd)
}

func (c *Container) computeSplitterLimits(
	s Splitter,
	axis Axis,
	invert bool,
	targetBox, measureBox NodeBox,
	parentID ntlayout.NodeID,
	parentRect, targetParentRect CellRect,
) (curCells, minCells, maxCells int, ok bool) {
	parentSpan := parentRect.Width
	targetParentSpan := targetParentRect.Width
	curCells = measureBox.Outer.Width
	if axis == AxisVertical {
		parentSpan = parentRect.Height
		targetParentSpan = targetParentRect.Height
		curCells = measureBox.Outer.Height
	}
	if parentSpan <= 1 || targetParentSpan <= 1 {
		return 0, 0, 0, false
	}

	reserve := splitterReserve(s)
	var hardMaxDelta, softMaxDelta int

	switch s.Edge {
	case EdgeRight:
		rightEdge := targetBox.Outer.X + targetBox.Outer.Width
		hardLimit := min(targetParentRect.X+targetParentRect.Width-1, targetBox.Clip.X+targetBox.Clip.Width)
		softLimit := min(targetParentRect.X+targetParentRect.Width-reserve, targetBox.Clip.X+targetBox.Clip.Width)
		hardMaxDelta = hardLimit - rightEdge
		softMaxDelta = softLimit - rightEdge

	case EdgeLeft:
		overflow := c.bandOverflow(parentID, parentRect, measureBox, axis)
		floorX := targetParentRect.X
		if overflow > 0 && targetBox.Outer.X > floorX {
			floorX = targetBox.Outer.X
		}
		leftEdge := targetBox.Outer.X
		hardLimit := max(floorX+1, targetBox.Clip.X)
		softLimit := max(floorX+reserve, targetBox.Clip.X)
		hardMaxDelta = (leftEdge - hardLimit) - overflow
		softMaxDelta = (leftEdge - softLimit) - overflow

	case EdgeBottom:
		bottomEdge := targetBox.Outer.Y + targetBox.Outer.Height
		hardLimit := min(targetParentRect.Y+targetParentRect.Height-1, targetBox.Clip.Y+targetBox.Clip.Height)
		softLimit := min(targetParentRect.Y+targetParentRect.Height-reserve, targetBox.Clip.Y+targetBox.Clip.Height)
		hardMaxDelta = hardLimit - bottomEdge
		softMaxDelta = softLimit - bottomEdge

	case EdgeTop:
		overflow := c.bandOverflow(parentID, parentRect, measureBox, axis)
		floorY := targetParentRect.Y
		if overflow > 0 && targetBox.Outer.Y > floorY {
			floorY = targetBox.Outer.Y
		}
		topEdge := targetBox.Outer.Y
		hardLimit := max(floorY+1, targetBox.Clip.Y)
		softLimit := max(floorY+reserve, targetBox.Clip.Y)
		hardMaxDelta = (topEdge - hardLimit) - overflow
		softMaxDelta = (topEdge - softLimit) - overflow

	case EdgeGutter:
		if axis == AxisHorizontal {
			if invert {
				overflow := c.bandOverflow(parentID, parentRect, measureBox, axis)
				floorX := targetParentRect.X
				if overflow > 0 && targetBox.Outer.X > floorX {
					floorX = targetBox.Outer.X
				}
				boundLeft := max(floorX, targetBox.Clip.X)
				hardMaxDelta = (targetBox.Outer.X - boundLeft) - overflow
				softMaxDelta = ((targetBox.Outer.X + targetBox.Outer.Width) - (floorX + reserve)) - overflow
			} else {
				boundRight := min(targetParentRect.X+targetParentRect.Width, targetBox.Clip.X+targetBox.Clip.Width)
				hardMaxDelta = (boundRight - 1) - targetBox.Outer.X
				if full := boundRight - (targetBox.Outer.X + targetBox.Outer.Width); curCells+full >= 1 {
					hardMaxDelta = full
				}
				softMaxDelta = (targetParentRect.X + targetParentRect.Width - reserve) - targetBox.Outer.X
			}
		} else {
			if invert {
				overflow := c.bandOverflow(parentID, parentRect, measureBox, axis)
				floorY := targetParentRect.Y
				if overflow > 0 && targetBox.Outer.Y > floorY {
					floorY = targetBox.Outer.Y
				}
				boundTop := max(floorY, targetBox.Clip.Y)
				hardMaxDelta = (targetBox.Outer.Y - boundTop) - overflow
				softMaxDelta = ((targetBox.Outer.Y + targetBox.Outer.Height) - (floorY + reserve)) - overflow
			} else {
				boundBottom := min(targetParentRect.Y+targetParentRect.Height, targetBox.Clip.Y+targetBox.Clip.Height)
				hardMaxDelta = (boundBottom - 1) - targetBox.Outer.Y
				if full := boundBottom - (targetBox.Outer.Y + targetBox.Outer.Height); curCells+full >= 1 {
					hardMaxDelta = full
				}
				softMaxDelta = (targetParentRect.Y + targetParentRect.Height - reserve) - targetBox.Outer.Y
			}
		}

	default:
		return 0, 0, 0, false
	}

	minCells, maxCells, ok = resolveSplitterBounds(s, parentSpan-reserve, curCells+hardMaxDelta, curCells+softMaxDelta)
	return curCells, minCells, maxCells, ok
}

func splitterReserve(s Splitter) int {
	if s.MaxReserve > 0 {
		return s.MaxReserve
	}
	return 4
}

func splitterAxis(s Splitter) Axis {
	switch s.Edge {
	case EdgeRight, EdgeLeft:
		return AxisHorizontal
	case EdgeBottom, EdgeTop:
		return AxisVertical
	default:
		return s.Axis
	}
}

func resolveSplitterBounds(s Splitter, parentCap, hardMax, softCap int) (minCells, maxCells int, ok bool) {
	effectiveHardMax := hardMax
	if s.MaxCells > 0 && s.MaxCells < effectiveHardMax {
		effectiveHardMax = s.MaxCells
	}
	if effectiveHardMax < 1 {
		return 0, 0, false
	}

	minCells = s.MinCells
	if minCells <= 0 {
		minCells = 4
	}
	if minCells > effectiveHardMax {
		minCells = effectiveHardMax
	}

	maxCells = min(parentCap, softCap)
	if maxCells > effectiveHardMax {
		maxCells = effectiveHardMax
	}
	if maxCells < minCells {
		maxCells = minCells
	}
	return minCells, maxCells, true
}

func splitterInvert(s Splitter) bool {
	switch s.Edge {
	case EdgeLeft, EdgeTop:
		return true
	case EdgeRight, EdgeBottom:
		return false
	default:
		return s.Invert
	}
}

func isVarIdentChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func containsVarToken(expr, varName string) bool {
	if varName == "" || len(expr) < len(varName) {
		return false
	}
	for i := 0; i+len(varName) <= len(expr); i++ {
		if expr[i] != '$' {
			continue
		}
		end := i + 1
		for end < len(expr) && isVarIdentChar(expr[end]) {
			end++
		}
		if expr[i:end] == varName {
			return true
		}
		i = end - 1
	}
	return false
}

func (c *Container) isSplitterVarActive(s Splitter, axis Axis, measureID ntlayout.NodeID) bool {
	if s.Var == "" || c.tree == nil || !c.tree.Valid(measureID) {
		return false
	}
	var pStyle *ntlayout.Style
	if pid, hasParent := c.tree.Parent(measureID); hasParent && pid != ntlayout.NoNode {
		pStyle = c.tree.Style(pid)
		if pStyle != nil {
			tpl := pStyle.GridTemplateColumns
			if axis == AxisVertical {
				tpl = pStyle.GridTemplateRows
			}
			for _, td := range tpl.Tracks {
				if td.Var == s.Var {
					return true
				}
			}
			if containsVarToken(ntlayout.FormatGridTemplate(tpl), s.Var) {
				return true
			}
		}
	}
	meta := c.tree.Meta(measureID)
	if meta == nil {
		return false
	}
	activeRefs := meta.ActiveVarRefs
	if activeRefs == nil && len(meta.Breakpoints) == 0 {
		activeRefs = meta.VarRefs
	}
	if len(activeRefs) == 0 {
		return false
	}
	prop := "width"
	if axis == AxisVertical {
		prop = "height"
	}
	isFlexMainAxis := pStyle != nil && pStyle.Display == ntlayout.DisplayFlex &&
		((axis == AxisHorizontal && pStyle.FlexDirection.IsRow()) ||
			(axis == AxisVertical && pStyle.FlexDirection.IsColumn()))
	if isFlexMainAxis {
		if activeRefs["flex-basis"] == s.Var {
			return true
		}
		mStyle := c.tree.Style(measureID)
		return (mStyle == nil || mStyle.FlexBasis.Kind == ntlayout.DimAuto) && activeRefs[prop] == s.Var
	}
	return activeRefs[prop] == s.Var
}

func (c *Container) reclampSplitters() []tea.Cmd {
	if c.cols <= 0 || c.rows <= 0 || len(c.splitters) == 0 || c.tree == nil || !c.tree.Valid(c.root) {
		return nil
	}
	c.ensureSolved()

	var cmds []tea.Cmd
	for i, s := range c.splitters {
		if s.Var == "" || !c.splitterOverrides[s.Var] {
			continue
		}
		axis := splitterAxis(s)
		invert := splitterInvert(s)
		targetID, ok := c.NodeByID(s.Target)
		if !ok {
			continue
		}
		measureName := s.Measure
		if measureName == "" {
			measureName = s.Target
		}
		measureID, ok := c.NodeByID(measureName)
		if !ok || !c.isSplitterVarActive(s, axis, measureID) {
			continue
		}
		targetBox, ok1 := c.solved.Box(targetID)
		measureBox, ok2 := c.solved.Box(measureID)
		if !ok1 || !ok2 {
			continue
		}

		parentID, parentRect, targetParentRect := c.parentAndTargetRects(targetID, measureID)
		curCells, minCells, maxCells, boundsOK := c.computeSplitterLimits(
			s, axis, invert, targetBox, measureBox, parentID, parentRect, targetParentRect,
		)
		if !boundsOK {
			continue
		}

		nextCells := max(minCells, min(maxCells, curCells))
		if nextCells == curCells {
			continue
		}
		unit := "ch"
		if axis == AxisVertical {
			unit = "row"
		}
		valStr := fmt.Sprintf("%d%s", nextCells, unit)
		c.tree.SetVar(s.Var, valStr)
		_ = spec.EvaluateBreakpoints(c.tree, c.root, ntlayout.NewSize(float32(c.cols), float32(c.rows)))
		c.dirtySolve = true
		c.ensureSolved()

		// Refine once against exact post-solve geometry if needed.
		if ev2, ok2 := c.evalSplitter(i); ok2 {
			refined := max(ev2.minCells, min(ev2.maxCells, ev2.curCells))
			if refined != nextCells {
				nextCells = refined
				valStr = fmt.Sprintf("%d%s", nextCells, unit)
				c.tree.SetVar(s.Var, valStr)
				_ = spec.EvaluateBreakpoints(c.tree, c.root, ntlayout.NewSize(float32(c.cols), float32(c.rows)))
				c.dirtySolve = true
				c.ensureSolved()
			}
		}

		vName := s.Var
		vVal := valStr
		vCells := nextCells
		cmds = append(cmds, func() tea.Msg {
			return SplitterChangedMsg{Var: vName, Value: vVal, Cells: vCells}
		})
	}
	return cmds
}

func trimAxisEnds(start, length int) (int, int) {
	if length >= 4 {
		return start + 1, length - 2
	}
	return start, length
}

func (c *Container) hitTestSplitter(col, row int) (int, evaledSplitter, bool) {
	for i, s := range c.splitters {
		ev, ok := c.evalSplitter(i)
		if !ok || !ev.hitRect.Contains(col, row) {
			continue
		}
		targetID, _ := c.NodeByID(s.Target)
		if s.Edge != EdgeGutter && c.isOtherSlotInteriorCell(targetID, col, row) {
			continue
		}
		return i, ev, true
	}
	return -1, evaledSplitter{}, false
}

func (c *Container) handleSplitterMouse(msg tea.MouseMsg) (bool, tea.Cmd) {
	ev := msg.Mouse()

	switch msg.(type) {
	case tea.MouseClickMsg:
		if ev.Button != tea.MouseLeft {
			return false, nil
		}
		idx, info, hit := c.hitTestSplitter(ev.X, ev.Y)
		if !hit {
			c.lastSplitClickIdx = -1
			c.hoveredSplitter = -1
			return false, nil
		}

		now := time.Now()
		if c.lastSplitClickIdx == idx && !c.lastSplitClickTime.IsZero() &&
			now.Sub(c.lastSplitClickTime) <= 400*time.Millisecond &&
			c.splitters[idx].Default != "" {
			c.lastSplitClickIdx = -1
			c.activeSplitter = -1
			c.hoveredSplitter = idx
			cmd, _ := c.ResetSplitter(c.splitters[idx].Var)
			return true, cmd
		}

		c.lastSplitClickIdx = idx
		c.lastSplitClickTime = now
		c.activeSplitter = idx
		c.hoveredSplitter = idx
		c.capturedMouseSlot = ""
		c.dragStartMouse = image.Pt(ev.X, ev.Y)
		c.dragStartCells = info.curCells
		c.dragLastCells = info.curCells
		return true, nil

	case tea.MouseMotionMsg:
		if c.activeSplitter >= 0 && c.activeSplitter < len(c.splitters) {
			if ev.X != c.dragStartMouse.X || ev.Y != c.dragStartMouse.Y {
				c.lastSplitClickIdx = -1
				c.lastSplitClickTime = time.Time{}
			}
			idx := c.activeSplitter
			s := c.splitters[idx]
			info, ok := c.evalSplitter(idx)
			if !ok {
				c.activeSplitter = -1
				c.hoveredSplitter = -1
				return true, nil
			}
			delta := ev.X - c.dragStartMouse.X
			unit := "ch"
			if info.axis == AxisVertical {
				delta = ev.Y - c.dragStartMouse.Y
				unit = "row"
			}
			if info.invert {
				delta = -delta
			}
			nextCells := max(info.minCells, min(info.maxCells, c.dragStartCells+delta))
			if nextCells == c.dragLastCells {
				return true, nil
			}
			c.dragLastCells = nextCells
			valStr := fmt.Sprintf("%d%s", nextCells, unit)
			vcmd, err := c.SetVar(s.Var, valStr)
			if err != nil {
				return true, nil
			}
			vName := s.Var
			notify := func() tea.Msg {
				return SplitterChangedMsg{Var: vName, Value: valStr, Cells: nextCells}
			}
			return true, tea.Batch(vcmd, notify)
		}

		if c.capturedMouseSlot != "" {
			c.hoveredSplitter = -1
			return false, nil
		}

		idx, _, hit := c.hitTestSplitter(ev.X, ev.Y)
		if hit {
			c.hoveredSplitter = idx
			return true, nil
		}
		c.hoveredSplitter = -1
		return false, nil

	case tea.MouseReleaseMsg:
		if c.activeSplitter >= 0 {
			if ev.X != c.dragStartMouse.X || ev.Y != c.dragStartMouse.Y {
				c.lastSplitClickIdx = -1
				c.lastSplitClickTime = time.Time{}
			}
			c.activeSplitter = -1
			idx, _, hit := c.hitTestSplitter(ev.X, ev.Y)
			if hit {
				c.hoveredSplitter = idx
			} else {
				c.hoveredSplitter = -1
			}
			return true, nil
		}
		return false, nil
	}

	return false, nil
}

func (c *Container) splitterHighlights() []BorderHighlight {
	idx := c.activeSplitter
	active := true
	if idx < 0 {
		idx = c.hoveredSplitter
		active = false
	}
	if idx < 0 {
		return nil
	}
	info, ok := c.evalSplitter(idx)
	if !ok || info.drawRect.Empty() {
		return nil
	}
	glyph := BorderHeavy.Vertical
	if info.axis == AxisVertical {
		glyph = BorderHeavy.Horizontal
	}
	style := c.splitterHoverStyle
	if active {
		style = c.splitterActiveStyle
	}
	return []BorderHighlight{{
		Rect:  info.drawRect,
		Glyph: glyph,
		Style: style,
	}}
}
