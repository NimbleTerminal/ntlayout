// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

//go:embed fixtures/*.html fixtures/*.expected.json
var conformanceFixturesFS embed.FS

type expectedEdgesJSON struct {
	Top    float32 `json:"top"`
	Right  float32 `json:"right"`
	Bottom float32 `json:"bottom"`
	Left   float32 `json:"left"`
}

type expectedNodeJSON struct {
	ID             string             `json:"id,omitempty"`
	X              float32            `json:"x"`
	Y              float32            `json:"y"`
	Width          float32            `json:"width"`
	Height         float32            `json:"height"`
	ClientWidth    float32            `json:"client_width"`
	ClientHeight   float32            `json:"client_height"`
	ScrollWidth    float32            `json:"scroll_width"`
	ScrollHeight   float32            `json:"scroll_height"`
	ScrollbarWidth float32            `json:"scrollbar_width,omitempty"`
	Padding        expectedEdgesJSON  `json:"padding"`
	Border         expectedEdgesJSON  `json:"border"`
	Children       []expectedNodeJSON `json:"children,omitempty"`
}

type expectedFixtureJSON struct {
	Fixture string           `json:"fixture"`
	Root    expectedNodeJSON `json:"root"`
}

type htmlElem struct {
	Tag      string
	Attrs    map[string]string
	Children []*htmlElem
}

type wordSpec struct {
	w        float32
	h        float32
	baseline float32
	hasBase  bool
}

func TestChromeConformance(t *testing.T) {
	entries, err := conformanceFixturesFS.ReadDir("fixtures")
	if err != nil {
		t.Fatalf("ReadDir(fixtures): %v", err)
	}
	var htmlFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".html") {
			htmlFiles = append(htmlFiles, path.Join("fixtures", e.Name()))
		}
	}
	slices.Sort(htmlFiles)
	if len(htmlFiles) < 25 {
		t.Fatalf("expected at least 25 HTML conformance fixtures, got %d", len(htmlFiles))
	}

	for _, htmlPath := range htmlFiles {
		base := strings.TrimSuffix(path.Base(htmlPath), ".html")
		t.Run(base, func(t *testing.T) {
			rawHTML, err := conformanceFixturesFS.ReadFile(htmlPath)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", htmlPath, err)
			}
			expPath := path.Join("fixtures", base+".expected.json")
			rawExp, err := conformanceFixturesFS.ReadFile(expPath)
			if err != nil {
				t.Fatalf("ReadFile(%s): %v", expPath, err)
			}
			var exp expectedFixtureJSON
			if err := json.Unmarshal(rawExp, &exp); err != nil {
				t.Fatalf("Unmarshal(%s): %v", expPath, err)
			}

			rootElem, err := parseHTMLFixture(string(rawHTML))
			if err != nil {
				t.Fatalf("parseHTMLFixture(%s): %v", htmlPath, err)
			}

			tree := NewTree()
			rootID, isInlineRoot, err := buildFixtureTree(tree, rootElem, &exp.Root)
			if err != nil {
				t.Fatalf("buildFixtureTree(%s): %v", htmlPath, err)
			}

			// tools/fixturegen renders inside a 1000x800 body; inline-grid / inline-flex
			// roots shrink-to-fit (AvailMax), while block-level roots receive Definite(1000) inline space.
			avail := Size[AvailableSpace]{
				Width:  Definite(1000),
				Height: AvailMax(),
			}
			if isInlineRoot {
				avail.Width = AvailMax()
			}

			if err := ComputeLayoutWithOptions(tree, rootID, avail, Options{CheckDeterminism: true}); err != nil {
				t.Fatalf("ComputeLayoutWithOptions: %v", err)
			}

			compareNodeGeometry(t, tree, rootID, exp.Root, "root")
		})
	}
}

func compareNodeGeometry(t *testing.T, tree *ArenaTree, id NodeID, exp expectedNodeJSON, path string) {
	t.Helper()
	got := tree.Layout(id)
	label := path
	if exp.ID != "" {
		label = fmt.Sprintf("%s(#%s)", path, exp.ID)
	}

	const tol = 0.01
	checkScalar := func(field string, g, w float32) {
		if math.Abs(float64(g-w)) > tol {
			t.Errorf("%s.%s = %.3f, want %.3f (diff %.4f)\nDebug tree:\n%s",
				label, field, g, w, g-w, Debug(tree, 0))
		}
	}

	checkScalar("x", got.Location.X, exp.X)
	checkScalar("y", got.Location.Y, exp.Y)
	checkScalar("width", got.Size.Width, exp.Width)
	checkScalar("height", got.Size.Height, exp.Height)
	checkScalar("padding.top", got.Padding.Top, exp.Padding.Top)
	checkScalar("padding.right", got.Padding.Right, exp.Padding.Right)
	checkScalar("padding.bottom", got.Padding.Bottom, exp.Padding.Bottom)
	checkScalar("padding.left", got.Padding.Left, exp.Padding.Left)
	checkScalar("border.top", got.Border.Top, exp.Border.Top)
	checkScalar("border.right", got.Border.Right, exp.Border.Right)
	checkScalar("border.bottom", got.Border.Bottom, exp.Border.Bottom)
	checkScalar("border.left", got.Border.Left, exp.Border.Left)

	s := tree.Style(id)
	if s.Display != DisplayNone {
		clientW := maxFloat(0, got.Size.Width-got.Border.Horizontal()-got.Scrollbar.Width)
		clientH := maxFloat(0, got.Size.Height-got.Border.Vertical()-got.Scrollbar.Height)
		checkScalar("client_width", clientW, exp.ClientWidth)
		checkScalar("client_height", clientH, exp.ClientHeight)
	}

	kids := tree.Children(id)
	if len(kids) != len(exp.Children) {
		t.Fatalf("%s child count = %d, want %d", label, len(kids), len(exp.Children))
	}
	for i, cid := range kids {
		compareNodeGeometry(t, tree, cid, exp.Children[i], fmt.Sprintf("%s.children[%d]", label, i))
	}
}

func parseHTMLFixture(src string) (*htmlElem, error) {
	dec := xml.NewDecoder(strings.NewReader("<wrap>" + src + "</wrap>"))
	dec.Strict = false
	var stack []*htmlElem
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			attrs := make(map[string]string, len(v.Attr))
			for _, a := range v.Attr {
				attrs[a.Name.Local] = a.Value
			}
			el := &htmlElem{Tag: v.Name.Local, Attrs: attrs}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, el)
			}
			stack = append(stack, el)
		case xml.EndElement:
			if len(stack) == 1 {
				rootWrap := stack[0]
				if len(rootWrap.Children) == 0 {
					return nil, fmt.Errorf("empty HTML fixture")
				}
				return rootWrap.Children[0], nil
			}
			stack = stack[:len(stack)-1]
		}
	}
	return nil, fmt.Errorf("unexpected end of HTML")
}

func buildFixtureTree(tree *ArenaTree, el *htmlElem, exp *expectedNodeJSON) (NodeID, bool, error) {
	st := DefaultStyle()
	isInline := false
	if rawStyle, ok := el.Attrs["style"]; ok {
		var err error
		isInline, err = applyInlineCSS(&st, rawStyle)
		if err != nil {
			return 0, false, fmt.Errorf("element #%s: %w", el.Attrs["id"], err)
		}
	}
	if exp != nil && exp.ScrollbarWidth > 0 {
		st.ScrollbarWidth = exp.ScrollbarWidth
	} else if sbAttr, ok := el.Attrs["data-scrollbar"]; ok {
		// Only apply fallback if Chrome actually rendered non-zero scrollbar in expected JSON!
		_ = sbAttr
	}

	var childIDs []NodeID
	for i, ch := range el.Children {
		var chExp *expectedNodeJSON
		if exp != nil && i < len(exp.Children) {
			chExp = &exp.Children[i]
		}
		cid, _, err := buildFixtureTree(tree, ch, chExp)
		if err != nil {
			return 0, false, err
		}
		childIDs = append(childIDs, cid)
	}

	id := tree.NewNode(st, childIDs...)
	if domID := el.Attrs["id"]; domID != "" {
		tree.Meta(id).ID = domID
	}

	if wordsAttr := strings.TrimSpace(el.Attrs["data-words"]); wordsAttr != "" {
		words, err := parseDataWords(wordsAttr)
		if err != nil {
			return 0, false, err
		}
		measureFn, baselineFn := makeWordCallbacks(words)
		tree.SetMeasure(id, measureFn)
		tree.SetBaseline(id, baselineFn)
	}
	return id, isInline, nil
}

func parseDataWords(spec string) ([]wordSpec, error) {
	parts := strings.Split(spec, ",")
	words := make([]wordSpec, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		dims, baseStr, hasBase := strings.Cut(p, "@")
		wStr, hStr, ok := strings.Cut(dims, "x")
		if !ok {
			return nil, fmt.Errorf("invalid data-words entry %q", p)
		}
		w, err1 := strconv.ParseFloat(wStr, 32)
		h, err2 := strconv.ParseFloat(hStr, 32)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid word dimensions %q", p)
		}
		ws := wordSpec{w: float32(w), h: float32(h), baseline: float32(h)}
		if hasBase {
			b, err := strconv.ParseFloat(baseStr, 32)
			if err != nil {
				return nil, fmt.Errorf("invalid word baseline %q", p)
			}
			ws.baseline = float32(b)
			ws.hasBase = true
		}
		words = append(words, ws)
	}
	return words, nil
}

func layoutWordLines(words []wordSpec, avail AvailableSpace) (size Size[float32], firstLineBaseline float32) {
	if len(words) == 0 {
		return Size[float32]{}, 0
	}
	type wLine struct {
		w          float32
		maxAscent  float32
		maxDescent float32
	}
	var lines []wLine

	limit := float32(math.Inf(1))
	switch avail.Kind {
	case AvailMinContent:
		limit = 0
	case AvailDefinite:
		limit = avail.Value
	}

	var cur wLine
	curCount := 0
	flush := func() {
		if curCount > 0 {
			lines = append(lines, cur)
			cur = wLine{}
			curCount = 0
		}
	}

	for _, wd := range words {
		if curCount > 0 && cur.w+wd.w > limit+1e-4 {
			flush()
		}
		cur.w += wd.w
		asc := wd.baseline
		desc := wd.h - wd.baseline
		if asc > cur.maxAscent {
			cur.maxAscent = asc
		}
		if desc > cur.maxDescent {
			cur.maxDescent = desc
		}
		curCount++
	}
	flush()

	var maxW, totalH float32
	for i, ln := range lines {
		if ln.w > maxW {
			maxW = ln.w
		}
		totalH += ln.maxAscent + ln.maxDescent
		if i == 0 {
			firstLineBaseline = ln.maxAscent
		}
	}
	return Size[float32]{Width: maxW, Height: totalH}, firstLineBaseline
}

func makeWordCallbacks(words []wordSpec) (MeasureFunc, BaselineFunc) {
	measure := func(known Size[Option[float32]], avail Size[AvailableSpace]) Size[float32] {
		wConstraint := avail.Width
		if kw, ok := known.Width.Unwrap(); ok {
			wConstraint = Definite(kw)
		}
		sz, _ := layoutWordLines(words, wConstraint)
		if kw, ok := known.Width.Unwrap(); ok {
			sz.Width = kw
		}
		if kh, ok := known.Height.Unwrap(); ok {
			sz.Height = kh
		}
		return sz
	}
	baseline := func(contentSize Size[float32]) float32 {
		_, b := layoutWordLines(words, Definite(contentSize.Width))
		return b
	}
	return measure, baseline
}

func applyInlineCSS(s *Style, css string) (isInline bool, err error) {
	decls := strings.Split(css, ";")
	for _, raw := range decls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prop, val, ok := strings.Cut(raw, ":")
		if !ok {
			return false, fmt.Errorf("malformed CSS declaration %q", raw)
		}
		prop = strings.TrimSpace(prop)
		val = strings.TrimSpace(val)

		switch prop {
		case "display":
			switch val {
			case "inline-grid":
				s.Display = DisplayGrid
				isInline = true
			case "inline-flex":
				s.Display = DisplayFlex
				isInline = true
			default:
				d, err := ParseDisplay(val)
				if err != nil {
					return false, err
				}
				s.Display = d
			}
		case "box-sizing":
			bs, err := ParseBoxSizing(val)
			if err != nil {
				return false, err
			}
			s.BoxSizing = bs
		case "position":
			p, err := ParsePosition(val)
			if err != nil {
				return false, err
			}
			s.Position = p
		case "overflow":
			fields := strings.Fields(val)
			ox, err := ParseOverflow(fields[0])
			if err != nil {
				return false, err
			}
			oy := ox
			if len(fields) > 1 {
				oy, err = ParseOverflow(fields[1])
				if err != nil {
					return false, err
				}
			}
			s.Overflow = NewSize(ox, oy)
		case "width":
			d, _, err := ParseDimension(val, false, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Size.Width = d
		case "height":
			d, _, err := ParseDimension(val, false, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Size.Height = d
		case "min-width":
			d, _, err := ParseDimension(val, false, false, false, nil)
			if err != nil {
				return false, err
			}
			s.MinSize.Width = d
		case "min-height":
			d, _, err := ParseDimension(val, false, false, false, nil)
			if err != nil {
				return false, err
			}
			s.MinSize.Height = d
		case "max-width":
			d, _, err := ParseDimension(val, false, true, false, nil)
			if err != nil {
				return false, err
			}
			s.MaxSize.Width = d
		case "max-height":
			d, _, err := ParseDimension(val, false, true, false, nil)
			if err != nil {
				return false, err
			}
			s.MaxSize.Height = d
		case "aspect-ratio":
			ar, err := ParseAspectRatio(val)
			if err != nil {
				return false, err
			}
			s.AspectRatio = Some(ar)
		case "padding":
			e, err := ParseEdgeDims(val, EdgeModePadding, nil)
			if err != nil {
				return false, err
			}
			s.Padding = e
		case "padding-top":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Padding.Top = d
		case "padding-right":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Padding.Right = d
		case "padding-bottom":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Padding.Bottom = d
		case "padding-left":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Padding.Left = d
		case "border":
			// CSS shorthand "4px solid #000" -> take first length token.
			fields := strings.Fields(val)
			d, err := ParseLength(fields[0], false)
			if err != nil {
				return false, err
			}
			s.Border = EdgesAll(d)
		case "margin":
			e, err := ParseEdgeDims(val, EdgeModeDimension, nil)
			if err != nil {
				return false, err
			}
			s.Margin = e
		case "margin-top":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Margin.Top = d
		case "margin-right":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Margin.Right = d
		case "margin-bottom":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Margin.Bottom = d
		case "margin-left":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Margin.Left = d
		case "top":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Inset.Top = d
		case "right":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Inset.Right = d
		case "bottom":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Inset.Bottom = d
		case "left":
			d, _, err := ParseDimension(val, true, false, false, nil)
			if err != nil {
				return false, err
			}
			s.Inset.Left = d
		case "gap":
			g, err := ParseGap(val, nil)
			if err != nil {
				return false, err
			}
			s.Gap = g
		case "row-gap":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Gap.Height = d
		case "column-gap":
			d, err := ParseLengthPercent(val, false)
			if err != nil {
				return false, err
			}
			s.Gap.Width = d
		case "grid-template-columns":
			gt, err := ParseGridTemplate(val, nil)
			if err != nil {
				return false, err
			}
			s.GridTemplateColumns = gt
		case "grid-template-rows":
			gt, err := ParseGridTemplate(val, nil)
			if err != nil {
				return false, err
			}
			s.GridTemplateRows = gt
		case "grid-template-areas":
			s.GridTemplateAreas = parseCSSGridAreas(val)
		case "grid-auto-columns":
			tl, err := ParseTrackList(val, nil)
			if err != nil {
				return false, err
			}
			s.GridAutoColumns = tl
		case "grid-auto-rows":
			tl, err := ParseTrackList(val, nil)
			if err != nil {
				return false, err
			}
			s.GridAutoRows = tl
		case "grid-auto-flow":
			af, err := ParseGridAutoFlow(val)
			if err != nil {
				return false, err
			}
			s.GridAutoFlow = af
		case "grid-area":
			name, r, c, err := ParseGridArea(val)
			if err != nil {
				return false, err
			}
			s.GridArea = name
			s.GridRow = r
			s.GridColumn = c
		case "grid-row":
			lr, err := ParseLineRange(val)
			if err != nil {
				return false, err
			}
			s.GridRow = lr
		case "grid-column":
			lr, err := ParseLineRange(val)
			if err != nil {
				return false, err
			}
			s.GridColumn = lr
		case "flex-direction":
			fd, err := ParseFlexDirection(val)
			if err != nil {
				return false, err
			}
			s.FlexDirection = fd
		case "flex-wrap":
			fw, err := ParseFlexWrap(val)
			if err != nil {
				return false, err
			}
			s.FlexWrap = fw
		case "flex-grow":
			f, err := strconv.ParseFloat(val, 32)
			if err != nil {
				return false, err
			}
			s.FlexGrow = float32(f)
		case "flex-shrink":
			f, err := strconv.ParseFloat(val, 32)
			if err != nil {
				return false, err
			}
			s.FlexShrink = float32(f)
		case "flex-basis":
			d, _, err := ParseDimension(val, false, false, true, nil)
			if err != nil {
				return false, err
			}
			s.FlexBasis = d
		case "order":
			n, err := strconv.ParseInt(val, 10, 32)
			if err != nil {
				return false, err
			}
			s.Order = int32(n)
		case "justify-content":
			ca, err := ParseContentAlignment(val)
			if err != nil {
				return false, err
			}
			s.JustifyContent = ca
		case "align-content":
			ca, err := ParseContentAlignment(val)
			if err != nil {
				return false, err
			}
			s.AlignContent = ca
		case "justify-items":
			ia, err := ParseItemAlignment(val)
			if err != nil {
				return false, err
			}
			s.JustifyItems = ia
		case "align-items":
			ia, err := ParseItemAlignment(val)
			if err != nil {
				return false, err
			}
			s.AlignItems = ia
		case "justify-self":
			ia, err := ParseItemAlignment(val)
			if err != nil {
				return false, err
			}
			s.JustifySelf = ia
		case "align-self":
			ia, err := ParseItemAlignment(val)
			if err != nil {
				return false, err
			}
			s.AlignSelf = ia
		default:
			return false, fmt.Errorf("unhandled CSS property %q", prop)
		}
	}
	return isInline, nil
}

func parseCSSGridAreas(val string) []string {
	var out []string
	i := 0
	for i < len(val) {
		if val[i] == '\'' || val[i] == '"' {
			q := val[i]
			end := strings.IndexByte(val[i+1:], q)
			if end < 0 {
				break
			}
			out = append(out, val[i+1:i+1+end])
			i += end + 2
			continue
		}
		i++
	}
	return out
}
