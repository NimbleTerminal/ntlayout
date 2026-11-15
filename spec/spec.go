// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// Package spec loads, validates, builds, evaluates viewport breakpoints on, and
// canonically serializes declarative "ntlayout": "1" documents (JSON and YAML).
package spec

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"nimbleterminal.dev/ntlayout"
)

// SchemaVersion is the supported "ntlayout" specification version.
const SchemaVersion = "1"

// SchemaURI is the canonical JSON Schema $id for v1 documents.
const SchemaURI = "https://nimbleterminal.dev/ntlayout/v1/ntlayout.schema.json"

//go:embed ntlayout.schema.json
var rawSchemaBytes []byte

// RawSchema returns a copy of the embedded ntlayout v1 JSON Schema bytes.
func RawSchema() []byte {
	return slices.Clone(rawSchemaBytes)
}

// UnitError aliases ntlayout.UnitError so callers can errors.As against either package.
type UnitError = ntlayout.UnitError

// VarError aliases ntlayout.VarError so callers can errors.As against either package.
type VarError = ntlayout.VarError

var compileSchemaOnce = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(rawSchemaBytes))
	if err != nil {
		return nil, fmt.Errorf("ntlayout/spec: parse embedded schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(SchemaURI, doc); err != nil {
		return nil, fmt.Errorf("ntlayout/spec: add schema resource: %w", err)
	}
	return c.Compile(SchemaURI)
})

// Document is the in-memory representation of a validated "ntlayout": "1" spec.
type Document struct {
	Version string            `json:"ntlayout"`
	ID      string            `json:"id,omitempty"`
	Vars    map[string]string `json:"vars,omitempty"`
	Root    NodeSpec          `json:"root"`
}

// OverflowSpec represents either a single overflow string or explicit x/y pair.
type OverflowSpec struct {
	X ntlayout.Overflow
	Y ntlayout.Overflow
}

// WhenSpec holds viewport breakpoint predicates.
type WhenSpec struct {
	MinWidth  string `json:"min-width,omitempty"`
	MaxWidth  string `json:"max-width,omitempty"`
	MinHeight string `json:"min-height,omitempty"`
	MaxHeight string `json:"max-height,omitempty"`
}

// BreakpointSpec holds one viewport-conditional shallow property patch.
type BreakpointSpec struct {
	When  WhenSpec
	Props StylePatch
}

// StylePatch holds explicit optional style properties (shared by NodeSpec and BreakpointSpec)
// so unset properties omit cleanly and round-trip deterministically.
type StylePatch struct {
	Display           string
	Direction         string
	BoxSizing         string
	Position          string
	Inset             string
	Width             string
	Height            string
	MinWidth          string
	MinHeight         string
	MaxWidth          string
	MaxHeight         string
	AspectRatio       string
	Padding           string
	Border            string
	Margin            string
	Overflow          *OverflowSpec
	ScrollbarWidth    string
	Columns           string
	Rows              string
	GridTemplateAreas []string
	AutoColumns       string
	AutoRows          string
	AutoFlow          string
	Gap               string
	RowGap            string
	ColumnGap         string
	GridArea          string
	GridRow           string
	GridColumn        string
	FlexDirection     string
	FlexWrap          string
	FlexGrow          *float32
	FlexShrink        *float32
	FlexBasis         string
	Order             *int32
	JustifyContent    string
	AlignContent      string
	JustifyItems      string
	AlignItems        string
	JustifySelf       string
	AlignSelf         string
}

// NodeSpec is one node in a declarative Document.
type NodeSpec struct {
	ID          string
	Slot        string
	Style       StylePatch
	Breakpoints []BreakpointSpec
	Children    []NodeSpec
}

// ParseJSON parses, schema-validates, and semantically validates UTF-8 JSON bytes.
func ParseJSON(data []byte) (*Document, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("ntlayout/spec: decode JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err == nil {
		return nil, errors.New("ntlayout/spec: trailing data after root JSON value")
	}
	return parseRawObject(raw)
}

// ParseYAML parses, schema-validates, and semantically validates UTF-8 YAML bytes.
// YAML anchors/aliases and duplicate mapping keys are rejected per SPEC.md §1.
func ParseYAML(data []byte) (*Document, error) {
	var rootNode yaml.Node
	if err := yaml.Unmarshal(data, &rootNode); err != nil {
		return nil, fmt.Errorf("ntlayout/spec: decode YAML: %w", err)
	}
	if len(rootNode.Content) == 0 {
		return nil, errors.New("ntlayout/spec: empty YAML document")
	}
	if len(rootNode.Content) > 1 {
		return nil, errors.New("ntlayout/spec: multiple YAML documents are not allowed")
	}
	raw, err := yamlNodeToJSONValue(rootNode.Content[0], "$")
	if err != nil {
		return nil, err
	}
	return parseRawObject(raw)
}

func yamlNodeToJSONValue(n *yaml.Node, path string) (any, error) {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return nil, fmt.Errorf("ntlayout/spec: %s: YAML anchors and aliases are forbidden", path)
	}
	switch n.Kind {
	case yaml.MappingNode:
		m := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			kNode := n.Content[i]
			vNode := n.Content[i+1]
			if kNode.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("ntlayout/spec: %s: non-scalar map key", path)
			}
			key := kNode.Value
			if _, dup := m[key]; dup {
				return nil, fmt.Errorf("ntlayout/spec: %s: duplicate YAML key %q", path, key)
			}
			val, err := yamlNodeToJSONValue(vNode, path+"."+key)
			if err != nil {
				return nil, err
			}
			m[key] = val
		}
		return m, nil
	case yaml.SequenceNode:
		arr := make([]any, len(n.Content))
		for i, item := range n.Content {
			val, err := yamlNodeToJSONValue(item, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			arr[i] = val
		}
		return arr, nil
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			return n.Value, nil
		case "!!bool":
			return n.Value == "true", nil
		case "!!null":
			return nil, nil
		case "!!int", "!!float":
			if strings.ContainsAny(n.Value, "eE") {
				return nil, fmt.Errorf("ntlayout/spec: %s: scientific notation %q is forbidden", path, n.Value)
			}
			return json.Number(n.Value), nil
		default:
			return n.Value, nil
		}
	default:
		return nil, fmt.Errorf("ntlayout/spec: %s: unsupported YAML node kind %v", path, n.Kind)
	}
}

func parseRawObject(raw any) (*Document, error) {
	// Pre-scan for UnitError and VarError before JSON Schema regex check so callers
	// always receive typed *UnitError / *VarError with exact node path & property!
	if rootMap, ok := raw.(map[string]any); ok {
		if err := preScanUnitsAndVars(rootMap); err != nil {
			return nil, err
		}
	}

	sch, err := compileSchemaOnce()
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(raw); err != nil {
		return nil, fmt.Errorf("ntlayout/spec: schema validation failed: %w", err)
	}

	rootMap := raw.(map[string]any)
	doc := &Document{
		Version: SchemaVersion,
	}
	if idVal, ok := rootMap["id"].(string); ok {
		doc.ID = idVal
	}
	if varsRaw, ok := rootMap["vars"].(map[string]any); ok && len(varsRaw) > 0 {
		doc.Vars = make(map[string]string, len(varsRaw))
		for k, v := range varsRaw {
			sVal, _ := v.(string)
			doc.Vars[k] = strings.TrimSpace(sVal)
		}
		if err := validateVarsMap(doc.Vars); err != nil {
			return nil, err
		}
	}

	seenIDs := make(map[string]string)
	rootObj, ok := rootMap["root"].(map[string]any)
	if !ok {
		return nil, errors.New("ntlayout/spec: missing root object")
	}
	node, err := parseNodeObject(rootObj, "root", doc.Vars, seenIDs)
	if err != nil {
		return nil, err
	}
	doc.Root = node
	return doc, nil
}

// preScanUnitsAndVars inspects string values in vars, nodes, and breakpoints so
// unrecognized units ("12pt", "2em", "50vw") and bad "$vars" surface as *UnitError
// and *VarError prior to JSON Schema pattern rejection.
func preScanUnitsAndVars(rootMap map[string]any) error {
	vars := make(map[string]string)
	if vm, ok := rootMap["vars"].(map[string]any); ok {
		for k, v := range vm {
			if !ntlayout.IsVarName(k) {
				return &VarError{Path: "vars", Property: k, Name: k, Reason: "variable name must match $<Ident>"}
			}
			if sv, ok := v.(string); ok {
				vars[k] = sv
				if strings.Contains(sv, "$") {
					return &VarError{Path: "vars", Property: k, Name: k, Reason: "recursive variable reference is forbidden"}
				}
				if _, err := ntlayout.ParseGridTemplate(sv, nil); err != nil {
					if _, err2 := ntlayout.ParseLengthPercent(sv, true); err2 != nil {
						return enrichErr("vars", k, err)
					}
				}
			}
		}
	}
	if r, ok := rootMap["root"].(map[string]any); ok {
		return preScanNodeMap(r, "root", vars)
	}
	return nil
}

func preScanNodeMap(m map[string]any, path string, vars map[string]string) error {
	if idStr, ok := m["id"].(string); ok && idStr != "" {
		path = path + "(#" + idStr + ")"
	}
	if err := preScanStyleMap(m, path, vars); err != nil {
		return err
	}
	if bps, ok := m["breakpoints"].([]any); ok {
		for i, bpRaw := range bps {
			bpMap, ok := bpRaw.(map[string]any)
			if !ok {
				continue
			}
			bpPath := fmt.Sprintf("%s.breakpoints[%d]", path, i)
			if whenMap, ok := bpMap["when"].(map[string]any); ok {
				for _, wk := range []string{"min-width", "max-width", "min-height", "max-height"} {
					if wv, ok := whenMap[wk].(string); ok {
						if _, _, err := ntlayout.ParseDimension(wv, false, false, false, vars); err != nil {
							return enrichErr(bpPath+".when", wk, err)
						}
					}
				}
			}
			if err := preScanStyleMap(bpMap, bpPath, vars); err != nil {
				return err
			}
		}
	}
	if kids, ok := m["children"].([]any); ok {
		for i, chRaw := range kids {
			if chMap, ok := chRaw.(map[string]any); ok {
				if err := preScanNodeMap(chMap, fmt.Sprintf("%s.children[%d]", path, i), vars); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func preScanStyleMap(m map[string]any, path string, vars map[string]string) error {
	dimProps := []struct {
		key          string
		allowNeg     bool
		allowNone    bool
		allowContent bool
	}{
		{"width", false, false, false},
		{"height", false, false, false},
		{"min-width", false, false, false},
		{"min-height", false, false, false},
		{"max-width", false, true, false},
		{"max-height", false, true, false},
		{"flex-basis", false, false, true},
		{"row-gap", false, false, false},
		{"column-gap", false, false, false},
		{"scrollbar-width", false, false, false},
	}
	for _, dp := range dimProps {
		if sv, ok := m[dp.key].(string); ok {
			if _, _, err := ntlayout.ParseDimension(sv, dp.allowNeg, dp.allowNone, dp.allowContent, vars); err != nil {
				return enrichErr(path, dp.key, err)
			}
		}
	}
	edgeProps := []struct {
		key  string
		mode ntlayout.EdgeParseMode
	}{
		{"inset", ntlayout.EdgeModeDimension},
		{"margin", ntlayout.EdgeModeDimension},
		{"padding", ntlayout.EdgeModePadding},
		{"border", ntlayout.EdgeModeBorder},
	}
	for _, ep := range edgeProps {
		switch v := m[ep.key].(type) {
		case string:
			if _, err := ntlayout.ParseEdgeDims(v, ep.mode, vars); err != nil {
				return enrichErr(path, ep.key, err)
			}
		case map[string]any:
			for _, side := range []string{"top", "right", "bottom", "left"} {
				if sv, ok := v[side].(string); ok {
					if _, _, err := ntlayout.ParseEdgeToken(sv, ep.mode, vars); err != nil {
						return enrichErr(path+"."+ep.key, side, err)
					}
				}
			}
		}
	}
	if sv, ok := m["gap"].(string); ok {
		if _, err := ntlayout.ParseGap(sv, vars); err != nil {
			return enrichErr(path, "gap", err)
		}
	}
	for _, tk := range []string{"columns", "rows", "grid-template-columns", "grid-template-rows"} {
		if sv, ok := m[tk].(string); ok {
			if _, err := ntlayout.ParseGridTemplate(sv, vars); err != nil {
				return enrichErr(path, tk, err)
			}
		}
	}
	for _, ak := range []string{"auto-columns", "auto-rows"} {
		if sv, ok := m[ak].(string); ok {
			if _, err := ntlayout.ParseTrackList(sv, vars); err != nil {
				return enrichErr(path, ak, err)
			}
		}
	}
	return nil
}

func enrichErr(path, prop string, err error) error {
	var ue *UnitError
	if errors.As(err, &ue) {
		return &UnitError{
			Path:     path,
			Property: prop,
			Token:    ue.Token,
			Unit:     ue.Unit,
		}
	}
	var ve *VarError
	if errors.As(err, &ve) {
		return &VarError{
			Path:     path,
			Property: prop,
			Name:     ve.Name,
			Reason:   ve.Reason,
		}
	}
	return fmt.Errorf("ntlayout/spec: %s.%s: %w", path, prop, err)
}

func validateVarsMap(vars map[string]string) error {
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !ntlayout.IsVarName(k) {
			return &VarError{Path: "vars", Property: k, Name: k, Reason: "variable name must match $<Ident>"}
		}
		v := vars[k]
		if strings.Contains(v, "$") {
			return &VarError{Path: "vars", Property: k, Name: k, Reason: "recursive variable reference is forbidden"}
		}
		if _, err := ntlayout.ParseGridTemplate(v, nil); err != nil {
			if _, err2 := ntlayout.ParseLengthPercent(v, true); err2 != nil {
				return enrichErr("vars", k, err)
			}
		}
	}
	return nil
}

func parseNodeObject(m map[string]any, path string, vars map[string]string, seenIDs map[string]string) (NodeSpec, error) {
	var n NodeSpec
	if idStr, ok := m["id"].(string); ok && idStr != "" {
		if prev, exists := seenIDs[idStr]; exists {
			return NodeSpec{}, fmt.Errorf("ntlayout/spec: %s: duplicate node id %q (already used at %s)", path, idStr, prev)
		}
		seenIDs[idStr] = path
		n.ID = idStr
		path = path + "(#" + idStr + ")"
	}
	if slotStr, ok := m["slot"].(string); ok {
		n.Slot = slotStr
	}

	patch, err := parseStylePatchMap(m, path, vars)
	if err != nil {
		return NodeSpec{}, err
	}
	// Validate applying patch to a DefaultStyle right away so semantic errors fail at load time.
	testStyle := ntlayout.DefaultStyle()
	if _, err := applyPatchToStyle(&testStyle, patch, path, vars); err != nil {
		return NodeSpec{}, err
	}
	n.Style = patch

	if bpsRaw, ok := m["breakpoints"].([]any); ok {
		n.Breakpoints = make([]BreakpointSpec, len(bpsRaw))
		for i, bpAny := range bpsRaw {
			bpMap := bpAny.(map[string]any)
			bpPath := fmt.Sprintf("%s.breakpoints[%d]", path, i)
			ws, err := parseWhenMap(bpMap["when"].(map[string]any), bpPath+".when", vars)
			if err != nil {
				return NodeSpec{}, err
			}
			bpPatch, err := parseStylePatchMap(bpMap, bpPath, vars)
			if err != nil {
				return NodeSpec{}, err
			}
			bpTest := testStyle
			if _, err := applyPatchToStyle(&bpTest, bpPatch, bpPath, vars); err != nil {
				return NodeSpec{}, err
			}
			n.Breakpoints[i] = BreakpointSpec{When: ws, Props: bpPatch}
		}
	}

	if kidsRaw, ok := m["children"].([]any); ok && len(kidsRaw) > 0 {
		if n.Slot != "" {
			return NodeSpec{}, fmt.Errorf("ntlayout/spec: %s: slot leaf %q cannot declare children", path, n.Slot)
		}
		n.Children = make([]NodeSpec, len(kidsRaw))
		for i, chAny := range kidsRaw {
			chSpec, err := parseNodeObject(chAny.(map[string]any), fmt.Sprintf("%s.children[%d]", path, i), vars, seenIDs)
			if err != nil {
				return NodeSpec{}, err
			}
			n.Children[i] = chSpec
		}
	}
	return n, nil
}

func parseWhenMap(m map[string]any, path string, vars map[string]string) (WhenSpec, error) {
	var w WhenSpec
	parseBound := func(key string) (string, *ntlayout.Dimension, error) {
		v, ok := m[key]
		if !ok {
			return "", nil, nil
		}
		str, err := scalarToDimString(v)
		if err != nil {
			return "", nil, fmt.Errorf("ntlayout/spec: %s.%s: %w", path, key, err)
		}
		d, _, err := ntlayout.ParseDimension(str, false, false, false, vars)
		if err != nil {
			return "", nil, enrichErr(path, key, err)
		}
		if d.Kind != ntlayout.DimLength {
			return "", nil, fmt.Errorf("ntlayout/spec: %s.%s: breakpoint bound %q must be a non-negative length", path, key, str)
		}
		return str, &d, nil
	}
	minWStr, minWD, err := parseBound("min-width")
	if err != nil {
		return WhenSpec{}, err
	}
	maxWStr, maxWD, err := parseBound("max-width")
	if err != nil {
		return WhenSpec{}, err
	}
	minHStr, minHD, err := parseBound("min-height")
	if err != nil {
		return WhenSpec{}, err
	}
	maxHStr, maxHD, err := parseBound("max-height")
	if err != nil {
		return WhenSpec{}, err
	}
	if minWD != nil && maxWD != nil && minWD.Unit == maxWD.Unit && minWD.Value > maxWD.Value {
		return WhenSpec{}, fmt.Errorf("ntlayout/spec: %s: min-width (%s) > max-width (%s)", path, minWStr, maxWStr)
	}
	if minHD != nil && maxHD != nil && minHD.Unit == maxHD.Unit && minHD.Value > maxHD.Value {
		return WhenSpec{}, fmt.Errorf("ntlayout/spec: %s: min-height (%s) > max-height (%s)", path, minHStr, maxHStr)
	}
	w.MinWidth = minWStr
	w.MaxWidth = maxWStr
	w.MinHeight = minHStr
	w.MaxHeight = maxHStr
	return w, nil
}

func scalarToDimString(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), nil
	case json.Number:
		return x.String(), nil
	case float64:
		return ntlayout.FormatScalar(float32(x)), nil
	case float32:
		return ntlayout.FormatScalar(x), nil
	case int:
		return strconv.Itoa(x), nil
	default:
		return "", fmt.Errorf("unexpected value %T", v)
	}
}

func edgeValueToString(v any, defaultToken string) (string, error) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), nil
	case json.Number, float64, float32, int:
		return scalarToDimString(v)
	case map[string]any:
		sides := [4]string{defaultToken, defaultToken, defaultToken, defaultToken}
		keys := [4]string{"top", "right", "bottom", "left"}
		for i, k := range keys {
			if sv, ok := x[k]; ok {
				s, err := scalarToDimString(sv)
				if err != nil {
					return "", err
				}
				sides[i] = s
			}
		}
		return strings.Join(sides[:], " "), nil
	default:
		return "", fmt.Errorf("unexpected edge value %T", v)
	}
}

func parseStylePatchMap(m map[string]any, path string, vars map[string]string) (StylePatch, error) {
	_ = vars
	var p StylePatch
	getStr := func(k string) (string, bool) {
		if v, ok := m[k]; ok {
			s, err := scalarToDimString(v)
			if err == nil {
				return s, true
			}
		}
		return "", false
	}

	if s, ok := getStr("display"); ok {
		p.Display = s
	}
	if s, ok := getStr("direction"); ok {
		p.Direction = s
	}
	if s, ok := getStr("box-sizing"); ok {
		p.BoxSizing = s
	}
	if s, ok := getStr("position"); ok {
		p.Position = s
	}
	if v, ok := m["inset"]; ok {
		s, err := edgeValueToString(v, "auto")
		if err != nil {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.inset: %w", path, err)
		}
		p.Inset = s
	}
	if s, ok := getStr("width"); ok {
		p.Width = s
	}
	if s, ok := getStr("height"); ok {
		p.Height = s
	}
	if s, ok := getStr("min-width"); ok {
		p.MinWidth = s
	}
	if s, ok := getStr("min-height"); ok {
		p.MinHeight = s
	}
	if s, ok := getStr("max-width"); ok {
		p.MaxWidth = s
	}
	if s, ok := getStr("max-height"); ok {
		p.MaxHeight = s
	}
	if s, ok := getStr("aspect-ratio"); ok {
		p.AspectRatio = s
	}
	if v, ok := m["padding"]; ok {
		s, err := edgeValueToString(v, "0")
		if err != nil {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.padding: %w", path, err)
		}
		p.Padding = s
	}
	if v, ok := m["border"]; ok {
		s, err := edgeValueToString(v, "0")
		if err != nil {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.border: %w", path, err)
		}
		p.Border = s
	}
	if v, ok := m["margin"]; ok {
		s, err := edgeValueToString(v, "0")
		if err != nil {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.margin: %w", path, err)
		}
		p.Margin = s
	}
	if v, ok := m["overflow"]; ok {
		switch ov := v.(type) {
		case string:
			parsed, err := ntlayout.ParseOverflow(ov)
			if err != nil {
				return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.overflow: %w", path, err)
			}
			p.Overflow = &OverflowSpec{X: parsed, Y: parsed}
		case map[string]any:
			ox := ntlayout.OverflowVisible
			oy := ntlayout.OverflowVisible
			if sx, ok := ov["x"].(string); ok {
				var err error
				ox, err = ntlayout.ParseOverflow(sx)
				if err != nil {
					return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.overflow.x: %w", path, err)
				}
			}
			if sy, ok := ov["y"].(string); ok {
				var err error
				oy, err = ntlayout.ParseOverflow(sy)
				if err != nil {
					return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.overflow.y: %w", path, err)
				}
			}
			p.Overflow = &OverflowSpec{X: ox, Y: oy}
		}
	}
	if s, ok := getStr("scrollbar-width"); ok {
		p.ScrollbarWidth = s
	}

	// "columns" / "rows" take canonical precedence; "grid-template-columns" / "grid-template-rows" accepted as aliases.
	_, hasCols := m["columns"]
	_, hasAliasCols := m["grid-template-columns"]
	if hasCols && hasAliasCols {
		return StylePatch{}, fmt.Errorf("ntlayout/spec: %s: cannot specify both \"columns\" and \"grid-template-columns\"", path)
	}
	if s, ok := getStr("columns"); ok {
		p.Columns = s
	} else if s, ok := getStr("grid-template-columns"); ok {
		p.Columns = s
	}

	_, hasRows := m["rows"]
	_, hasAliasRows := m["grid-template-rows"]
	if hasRows && hasAliasRows {
		return StylePatch{}, fmt.Errorf("ntlayout/spec: %s: cannot specify both \"rows\" and \"grid-template-rows\"", path)
	}
	if s, ok := getStr("rows"); ok {
		p.Rows = s
	} else if s, ok := getStr("grid-template-rows"); ok {
		p.Rows = s
	}

	if areasAny, ok := m["grid-template-areas"].([]any); ok {
		p.GridTemplateAreas = make([]string, len(areasAny))
		for i, item := range areasAny {
			p.GridTemplateAreas[i] = item.(string)
		}
	}
	if s, ok := getStr("auto-columns"); ok {
		p.AutoColumns = s
	}
	if s, ok := getStr("auto-rows"); ok {
		p.AutoRows = s
	}
	if s, ok := getStr("auto-flow"); ok {
		p.AutoFlow = s
	}
	if s, ok := getStr("gap"); ok {
		p.Gap = s
	}
	if s, ok := getStr("row-gap"); ok {
		p.RowGap = s
	}
	if s, ok := getStr("column-gap"); ok {
		p.ColumnGap = s
	}
	if s, ok := getStr("grid-area"); ok {
		p.GridArea = s
	}
	if s, ok := getStr("grid-row"); ok {
		p.GridRow = s
	}
	if s, ok := getStr("grid-column"); ok {
		p.GridColumn = s
	}
	if s, ok := getStr("flex-direction"); ok {
		p.FlexDirection = s
	}
	if s, ok := getStr("flex-wrap"); ok {
		p.FlexWrap = s
	}
	if v, ok := m["flex-grow"]; ok {
		s, err := scalarToDimString(v)
		if err != nil {
			return StylePatch{}, err
		}
		f, err := strconv.ParseFloat(s, 32)
		if err != nil || f < 0 {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.flex-grow: invalid value %q", path, s)
		}
		fv := float32(f)
		p.FlexGrow = &fv
	}
	if v, ok := m["flex-shrink"]; ok {
		s, err := scalarToDimString(v)
		if err != nil {
			return StylePatch{}, err
		}
		f, err := strconv.ParseFloat(s, 32)
		if err != nil || f < 0 {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.flex-shrink: invalid value %q", path, s)
		}
		fv := float32(f)
		p.FlexShrink = &fv
	}
	if s, ok := getStr("flex-basis"); ok {
		p.FlexBasis = s
	}
	if v, ok := m["order"]; ok {
		s, err := scalarToDimString(v)
		if err != nil {
			return StylePatch{}, err
		}
		iv, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return StylePatch{}, fmt.Errorf("ntlayout/spec: %s.order: invalid integer %q", path, s)
		}
		oi := int32(iv)
		p.Order = &oi
	}
	if s, ok := getStr("justify-content"); ok {
		p.JustifyContent = s
	}
	if s, ok := getStr("align-content"); ok {
		p.AlignContent = s
	}
	if s, ok := getStr("justify-items"); ok {
		p.JustifyItems = s
	}
	if s, ok := getStr("align-items"); ok {
		p.AlignItems = s
	}
	if s, ok := getStr("justify-self"); ok {
		p.JustifySelf = s
	}
	if s, ok := getStr("align-self"); ok {
		p.AlignSelf = s
	}
	return p, nil
}

func applyPatchToStyle(dst *ntlayout.Style, p StylePatch, path string, vars map[string]string) (map[string]string, error) {
	var varRefs map[string]string
	recVar := func(prop, ref string) {
		if ref == "" {
			return
		}
		if varRefs == nil {
			varRefs = make(map[string]string)
		}
		varRefs[prop] = ref
	}

	if p.Display != "" {
		d, err := ntlayout.ParseDisplay(p.Display)
		if err != nil {
			return nil, enrichErr(path, "display", err)
		}
		if d == ntlayout.DisplayVolumetric {
			return nil, fmt.Errorf("ntlayout/spec: %s.display: \"volumetric\" is reserved for future 3D volumetric solvers and not active in v1 2D layout", path)
		}
		dst.Display = d
	}
	if p.Direction != "" {
		dir, err := ntlayout.ParseDirection(p.Direction)
		if err != nil {
			return nil, enrichErr(path, "direction", err)
		}
		if dir == ntlayout.DirectionRTL {
			return nil, fmt.Errorf("ntlayout/spec: %s.direction: \"rtl\" is reserved and not implemented in v1", path)
		}
		dst.Direction = dir
	}
	if p.BoxSizing != "" {
		bs, err := ntlayout.ParseBoxSizing(p.BoxSizing)
		if err != nil {
			return nil, enrichErr(path, "box-sizing", err)
		}
		dst.BoxSizing = bs
	}
	if p.Position != "" {
		pos, err := ntlayout.ParsePosition(p.Position)
		if err != nil {
			return nil, enrichErr(path, "position", err)
		}
		dst.Position = pos
	}
	if p.Inset != "" {
		e, err := ntlayout.ParseEdgeDims(p.Inset, ntlayout.EdgeModeDimension, vars)
		if err != nil {
			return nil, enrichErr(path, "inset", err)
		}
		dst.Inset = e
		if ntlayout.IsVarName(p.Inset) {
			recVar("inset", p.Inset)
		}
	}
	if p.Width != "" {
		d, vr, err := ntlayout.ParseDimension(p.Width, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "width", err)
		}
		dst.Size.Width = d
		recVar("width", vr)
	}
	if p.Height != "" {
		d, vr, err := ntlayout.ParseDimension(p.Height, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "height", err)
		}
		dst.Size.Height = d
		recVar("height", vr)
	}
	if p.MinWidth != "" {
		d, vr, err := ntlayout.ParseDimension(p.MinWidth, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "min-width", err)
		}
		dst.MinSize.Width = d
		recVar("min-width", vr)
	}
	if p.MinHeight != "" {
		d, vr, err := ntlayout.ParseDimension(p.MinHeight, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "min-height", err)
		}
		dst.MinSize.Height = d
		recVar("min-height", vr)
	}
	if p.MaxWidth != "" {
		d, vr, err := ntlayout.ParseDimension(p.MaxWidth, false, true, false, vars)
		if err != nil {
			return nil, enrichErr(path, "max-width", err)
		}
		dst.MaxSize.Width = d
		recVar("max-width", vr)
	}
	if p.MaxHeight != "" {
		d, vr, err := ntlayout.ParseDimension(p.MaxHeight, false, true, false, vars)
		if err != nil {
			return nil, enrichErr(path, "max-height", err)
		}
		dst.MaxSize.Height = d
		recVar("max-height", vr)
	}
	if p.AspectRatio != "" {
		ar, err := ntlayout.ParseAspectRatio(p.AspectRatio)
		if err != nil {
			return nil, enrichErr(path, "aspect-ratio", err)
		}
		dst.AspectRatio = ntlayout.Some(ar)
		// Preserve exact aspect-ratio string (e.g. "16/9") in varRefs metadata under "@aspect-ratio" for round-tripping!
		recVar("@aspect-ratio", strings.TrimSpace(p.AspectRatio))
	}
	if p.Padding != "" {
		e, err := ntlayout.ParseEdgeDims(p.Padding, ntlayout.EdgeModePadding, vars)
		if err != nil {
			return nil, enrichErr(path, "padding", err)
		}
		dst.Padding = e
		if ntlayout.IsVarName(p.Padding) {
			recVar("padding", p.Padding)
		}
	}
	if p.Border != "" {
		e, err := ntlayout.ParseEdgeDims(p.Border, ntlayout.EdgeModeBorder, vars)
		if err != nil {
			return nil, enrichErr(path, "border", err)
		}
		dst.Border = e
	}
	if p.Margin != "" {
		e, err := ntlayout.ParseEdgeDims(p.Margin, ntlayout.EdgeModeDimension, vars)
		if err != nil {
			return nil, enrichErr(path, "margin", err)
		}
		dst.Margin = e
		if ntlayout.IsVarName(p.Margin) {
			recVar("margin", p.Margin)
		}
	}
	if p.Overflow != nil {
		dst.Overflow = ntlayout.NewSize(p.Overflow.X, p.Overflow.Y)
	}
	if p.ScrollbarWidth != "" {
		d, _, err := ntlayout.ParseDimension(p.ScrollbarWidth, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "scrollbar-width", err)
		}
		if d.Kind != ntlayout.DimLength {
			return nil, fmt.Errorf("ntlayout/spec: %s.scrollbar-width: expected non-negative length, got %q", path, p.ScrollbarWidth)
		}
		dst.ScrollbarWidth = d.Value
	}
	if p.Columns != "" {
		gt, err := ntlayout.ParseGridTemplate(p.Columns, vars)
		if err != nil {
			return nil, enrichErr(path, "columns", err)
		}
		dst.GridTemplateColumns = gt
		if strings.Contains(p.Columns, "$") {
			recVar("@columns", p.Columns)
		}
	}
	if p.Rows != "" {
		gt, err := ntlayout.ParseGridTemplate(p.Rows, vars)
		if err != nil {
			return nil, enrichErr(path, "rows", err)
		}
		dst.GridTemplateRows = gt
		if strings.Contains(p.Rows, "$") {
			recVar("@rows", p.Rows)
		}
	}
	if len(p.GridTemplateAreas) > 0 {
		if err := validateTemplateAreas(p.GridTemplateAreas, path); err != nil {
			return nil, err
		}
		dst.GridTemplateAreas = slices.Clone(p.GridTemplateAreas)
	}
	if p.AutoColumns != "" {
		tl, err := ntlayout.ParseTrackList(p.AutoColumns, vars)
		if err != nil {
			return nil, enrichErr(path, "auto-columns", err)
		}
		dst.GridAutoColumns = tl
	}
	if p.AutoRows != "" {
		tl, err := ntlayout.ParseTrackList(p.AutoRows, vars)
		if err != nil {
			return nil, enrichErr(path, "auto-rows", err)
		}
		dst.GridAutoRows = tl
	}
	if p.AutoFlow != "" {
		af, err := ntlayout.ParseGridAutoFlow(p.AutoFlow)
		if err != nil {
			return nil, enrichErr(path, "auto-flow", err)
		}
		dst.GridAutoFlow = af
	}
	if p.Gap != "" {
		g, err := ntlayout.ParseGap(p.Gap, vars)
		if err != nil {
			return nil, enrichErr(path, "gap", err)
		}
		dst.Gap = g
		if ntlayout.IsVarName(p.Gap) {
			recVar("gap", p.Gap)
		}
	}
	if p.RowGap != "" {
		d, vr, err := ntlayout.ParseDimension(p.RowGap, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "row-gap", err)
		}
		if d.Kind != ntlayout.DimLength && d.Kind != ntlayout.DimPercent {
			return nil, fmt.Errorf("ntlayout/spec: %s.row-gap: invalid value %q", path, p.RowGap)
		}
		dst.Gap.Height = d
		recVar("row-gap", vr)
	}
	if p.ColumnGap != "" {
		d, vr, err := ntlayout.ParseDimension(p.ColumnGap, false, false, false, vars)
		if err != nil {
			return nil, enrichErr(path, "column-gap", err)
		}
		if d.Kind != ntlayout.DimLength && d.Kind != ntlayout.DimPercent {
			return nil, fmt.Errorf("ntlayout/spec: %s.column-gap: invalid value %q", path, p.ColumnGap)
		}
		dst.Gap.Width = d
		recVar("column-gap", vr)
	}
	if p.GridArea != "" {
		name, r, c, err := ntlayout.ParseGridArea(p.GridArea)
		if err != nil {
			return nil, enrichErr(path, "grid-area", err)
		}
		dst.GridArea = name
		dst.GridRow = r
		dst.GridColumn = c
	}
	if p.GridRow != "" {
		lr, err := ntlayout.ParseLineRange(p.GridRow)
		if err != nil {
			return nil, enrichErr(path, "grid-row", err)
		}
		dst.GridRow = lr
	}
	if p.GridColumn != "" {
		lr, err := ntlayout.ParseLineRange(p.GridColumn)
		if err != nil {
			return nil, enrichErr(path, "grid-column", err)
		}
		dst.GridColumn = lr
	}
	if p.FlexDirection != "" {
		fd, err := ntlayout.ParseFlexDirection(p.FlexDirection)
		if err != nil {
			return nil, enrichErr(path, "flex-direction", err)
		}
		dst.FlexDirection = fd
	}
	if p.FlexWrap != "" {
		fw, err := ntlayout.ParseFlexWrap(p.FlexWrap)
		if err != nil {
			return nil, enrichErr(path, "flex-wrap", err)
		}
		dst.FlexWrap = fw
	}
	if p.FlexGrow != nil {
		dst.FlexGrow = *p.FlexGrow
	}
	if p.FlexShrink != nil {
		dst.FlexShrink = *p.FlexShrink
	}
	if p.FlexBasis != "" {
		d, vr, err := ntlayout.ParseDimension(p.FlexBasis, false, false, true, vars)
		if err != nil {
			return nil, enrichErr(path, "flex-basis", err)
		}
		dst.FlexBasis = d
		recVar("flex-basis", vr)
	}
	if p.Order != nil {
		dst.Order = *p.Order
	}
	if p.JustifyContent != "" {
		ca, err := ntlayout.ParseContentAlignment(p.JustifyContent)
		if err != nil {
			return nil, enrichErr(path, "justify-content", err)
		}
		dst.JustifyContent = ca
	}
	if p.AlignContent != "" {
		ca, err := ntlayout.ParseContentAlignment(p.AlignContent)
		if err != nil {
			return nil, enrichErr(path, "align-content", err)
		}
		dst.AlignContent = ca
	}
	if p.JustifyItems != "" {
		ia, err := ntlayout.ParseItemAlignment(p.JustifyItems)
		if err != nil {
			return nil, enrichErr(path, "justify-items", err)
		}
		dst.JustifyItems = ia
	}
	if p.AlignItems != "" {
		ia, err := ntlayout.ParseItemAlignment(p.AlignItems)
		if err != nil {
			return nil, enrichErr(path, "align-items", err)
		}
		dst.AlignItems = ia
	}
	if p.JustifySelf != "" {
		ia, err := ntlayout.ParseItemAlignment(p.JustifySelf)
		if err != nil {
			return nil, enrichErr(path, "justify-self", err)
		}
		dst.JustifySelf = ia
	}
	if p.AlignSelf != "" {
		ia, err := ntlayout.ParseItemAlignment(p.AlignSelf)
		if err != nil {
			return nil, enrichErr(path, "align-self", err)
		}
		dst.AlignSelf = ia
	}
	return varRefs, nil
}

func validateTemplateAreas(rows []string, path string) error {
	if len(rows) == 0 {
		return nil
	}
	var numCols int
	type bounds struct {
		minR, maxR, minC, maxC, count int
	}
	seen := make(map[string]*bounds)
	for r, line := range rows {
		toks := strings.Fields(line)
		if len(toks) == 0 {
			return fmt.Errorf("ntlayout/spec: %s.grid-template-areas[%d]: empty row", path, r)
		}
		if r == 0 {
			numCols = len(toks)
		} else if len(toks) != numCols {
			return fmt.Errorf("ntlayout/spec: %s.grid-template-areas[%d]: got %d columns, want %d", path, r, len(toks), numCols)
		}
		for c, tok := range toks {
			allDots := true
			for i := 0; i < len(tok); i++ {
				if tok[i] != '.' {
					allDots = false
					break
				}
			}
			if allDots {
				continue
			}
			if !ntlayout.IsIdent(tok) || tok == "auto" || tok == "span" {
				return fmt.Errorf("ntlayout/spec: %s.grid-template-areas[%d]: invalid area token %q", path, r, tok)
			}
			b, ok := seen[tok]
			if !ok {
				seen[tok] = &bounds{minR: r, maxR: r + 1, minC: c, maxC: c + 1, count: 1}
				continue
			}
			if r < b.minR {
				b.minR = r
			}
			if r+1 > b.maxR {
				b.maxR = r + 1
			}
			if c < b.minC {
				b.minC = c
			}
			if c+1 > b.maxC {
				b.maxC = c + 1
			}
			b.count++
		}
	}
	for name, b := range seen {
		if b.count != (b.maxR-b.minR)*(b.maxC-b.minC) {
			return fmt.Errorf("ntlayout/spec: %s.grid-template-areas: region %q is not a connected rectangle", path, name)
		}
	}
	return nil
}

// BuildTree materializes doc into an *ntlayout.ArenaTree, returning the tree,
// root NodeID, and a deterministic slot-name -> []NodeID index.
func BuildTree(doc *Document) (*ntlayout.ArenaTree, ntlayout.NodeID, map[string][]ntlayout.NodeID, error) {
	if doc == nil {
		return nil, 0, nil, errors.New("ntlayout/spec: nil Document")
	}
	if doc.Version != "" && doc.Version != SchemaVersion {
		return nil, 0, nil, fmt.Errorf("ntlayout/spec: unsupported version %q", doc.Version)
	}
	if len(doc.Vars) > 0 {
		if err := validateVarsMap(doc.Vars); err != nil {
			return nil, 0, nil, err
		}
	}

	tree := ntlayout.NewTree()
	tree.SetDocID(doc.ID)
	for _, k := range sortedKeys(doc.Vars) {
		tree.SetVar(k, doc.Vars[k])
	}

	slots := make(map[string][]ntlayout.NodeID)
	seenIDs := make(map[string]string)
	rootID, err := buildNodeIntoTree(tree, doc.Root, "root", doc.Vars, slots, seenIDs)
	if err != nil {
		return nil, 0, nil, err
	}
	return tree, rootID, slots, nil
}

// LoadTreeJSON parses JSON bytes and builds an *ntlayout.ArenaTree in one call.
func LoadTreeJSON(data []byte) (*ntlayout.ArenaTree, ntlayout.NodeID, map[string][]ntlayout.NodeID, error) {
	doc, err := ParseJSON(data)
	if err != nil {
		return nil, 0, nil, err
	}
	return BuildTree(doc)
}

// LoadTreeYAML parses YAML bytes and builds an *ntlayout.ArenaTree in one call.
func LoadTreeYAML(data []byte) (*ntlayout.ArenaTree, ntlayout.NodeID, map[string][]ntlayout.NodeID, error) {
	doc, err := ParseYAML(data)
	if err != nil {
		return nil, 0, nil, err
	}
	return BuildTree(doc)
}

func buildNodeIntoTree(
	tree *ntlayout.ArenaTree,
	ns NodeSpec,
	path string,
	vars map[string]string,
	slots map[string][]ntlayout.NodeID,
	seenIDs map[string]string,
) (ntlayout.NodeID, error) {
	if ns.ID != "" {
		if prev, dup := seenIDs[ns.ID]; dup {
			return 0, fmt.Errorf("ntlayout/spec: %s: duplicate node id %q (already at %s)", path, ns.ID, prev)
		}
		seenIDs[ns.ID] = path
		path = path + "(#" + ns.ID + ")"
	}
	if ns.Slot != "" && len(ns.Children) > 0 {
		return 0, fmt.Errorf("ntlayout/spec: %s: slot leaf %q cannot have children", path, ns.Slot)
	}

	st := ntlayout.DefaultStyle()
	varRefs, err := applyPatchToStyle(&st, ns.Style, path, vars)
	if err != nil {
		return 0, err
	}

	id := tree.NewNode(st)
	tree.SetBaseStyle(id, st)

	meta := tree.Meta(id)
	meta.ID = ns.ID
	meta.Slot = ns.Slot
	meta.VarRefs = varRefs
	if ns.Slot != "" {
		slots[ns.Slot] = append(slots[ns.Slot], id)
	}

	if len(ns.Breakpoints) > 0 {
		bps := make([]ntlayout.Breakpoint, len(ns.Breakpoints))
		for i, bp := range ns.Breakpoints {
			bpPath := fmt.Sprintf("%s.breakpoints[%d]", path, i)
			whenObj, err := compileWhenSpec(bp.When, bpPath+".when", vars)
			if err != nil {
				return 0, err
			}
			patchCopy := bp.Props
			bps[i] = ntlayout.Breakpoint{
				When: whenObj,
				Apply: func(dst *ntlayout.Style) {
					curVars := collectTreeVars(tree)
					_, _ = applyPatchToStyle(dst, patchCopy, bpPath, curVars)
				},
				Raw: stylePatchToOrderedRawMap(bp.When, bp.Props),
			}
		}
		meta.Breakpoints = bps
	}

	for i, ch := range ns.Children {
		cid, err := buildNodeIntoTree(tree, ch, fmt.Sprintf("%s.children[%d]", path, i), vars, slots, seenIDs)
		if err != nil {
			return 0, err
		}
		tree.AppendChild(id, cid)
	}
	return id, nil
}

func compileWhenSpec(ws WhenSpec, path string, vars map[string]string) (ntlayout.When, error) {
	var out ntlayout.When
	anySet := false
	parseOne := func(raw, field string) (ntlayout.Option[ntlayout.Dimension], error) {
		if raw == "" {
			return ntlayout.None[ntlayout.Dimension](), nil
		}
		anySet = true
		d, _, err := ntlayout.ParseDimension(raw, false, false, false, vars)
		if err != nil {
			return ntlayout.None[ntlayout.Dimension](), enrichErr(path, field, err)
		}
		if d.Kind != ntlayout.DimLength {
			return ntlayout.None[ntlayout.Dimension](), fmt.Errorf("ntlayout/spec: %s.%s: %q must be a non-negative length", path, field, raw)
		}
		return ntlayout.Some(d), nil
	}
	var err error
	if out.MinWidth, err = parseOne(ws.MinWidth, "min-width"); err != nil {
		return ntlayout.When{}, err
	}
	if out.MaxWidth, err = parseOne(ws.MaxWidth, "max-width"); err != nil {
		return ntlayout.When{}, err
	}
	if out.MinHeight, err = parseOne(ws.MinHeight, "min-height"); err != nil {
		return ntlayout.When{}, err
	}
	if out.MaxHeight, err = parseOne(ws.MaxHeight, "max-height"); err != nil {
		return ntlayout.When{}, err
	}
	if !anySet {
		return ntlayout.When{}, fmt.Errorf("ntlayout/spec: %s: breakpoint \"when\" requires at least one bound", path)
	}
	return out, nil
}

// EvaluateBreakpoints re-evaluates "$vars" and viewport breakpoints across the
// subtree rooted at root against viewport (definite root width/height in abstract
// units), marking only changed nodes dirty.
func EvaluateBreakpoints(
	tree *ntlayout.ArenaTree,
	root ntlayout.NodeID,
	viewport ntlayout.Size[float32],
	unitScale ...func(d ntlayout.Dimension, isHorizontal bool) float32,
) error {
	var scaleFn func(ntlayout.Dimension, bool) float32
	if len(unitScale) > 0 && unitScale[0] != nil {
		scaleFn = unitScale[0]
	} else {
		scaleFn = func(d ntlayout.Dimension, _ bool) float32 { return d.Value }
	}
	vars := collectTreeVars(tree)
	if len(vars) > 0 {
		if err := validateVarsMap(vars); err != nil {
			return err
		}
	}
	return evalNodeBreakpoints(tree, root, viewport, vars, scaleFn)
}

func evalNodeBreakpoints(
	tree *ntlayout.ArenaTree,
	id ntlayout.NodeID,
	viewport ntlayout.Size[float32],
	vars map[string]string,
	scaleFn func(ntlayout.Dimension, bool) float32,
) error {
	next := tree.BaseStyle(id)
	meta := tree.Meta(id)

	// Re-apply live "$var" bindings on base style before breakpoint overrides.
	if err := rebindStyleVars(&next, meta.VarRefs, vars); err != nil {
		return err
	}

	for _, bp := range meta.Breakpoints {
		if whenMatches(bp.When, viewport, scaleFn) && bp.Apply != nil {
			bp.Apply(&next)
		}
	}

	prev := *tree.Style(id)
	if !stylesEqual(prev, next) {
		tree.SetStyle(id, next)
	}

	for _, ch := range tree.Children(id) {
		if err := evalNodeBreakpoints(tree, ch, viewport, vars, scaleFn); err != nil {
			return err
		}
	}
	return nil
}

func rebindStyleVars(dst *ntlayout.Style, varRefs map[string]string, vars map[string]string) error {
	// Clone track slices before re-expanding "$var" TrackDefs so BaseStyle/active slices never alias.
	if len(dst.GridTemplateColumns.Tracks) > 0 {
		dst.GridTemplateColumns.Tracks = slices.Clone(dst.GridTemplateColumns.Tracks)
	}
	if len(dst.GridTemplateRows.Tracks) > 0 {
		dst.GridTemplateRows.Tracks = slices.Clone(dst.GridTemplateRows.Tracks)
	}
	for i := range dst.GridTemplateColumns.Tracks {
		td := &dst.GridTemplateColumns.Tracks[i]
		if td.Var != "" {
			raw, ok := vars[td.Var]
			if !ok {
				return &VarError{Name: td.Var, Reason: "undefined variable"}
			}
			gt, err := ntlayout.ParseGridTemplate(raw, nil)
			if err != nil {
				return err
			}
			if len(gt.Tracks) == 1 {
				vName := td.Var
				*td = gt.Tracks[0]
				td.Var = vName
			}
		}
	}
	for i := range dst.GridTemplateRows.Tracks {
		td := &dst.GridTemplateRows.Tracks[i]
		if td.Var != "" {
			raw, ok := vars[td.Var]
			if !ok {
				return &VarError{Name: td.Var, Reason: "undefined variable"}
			}
			gt, err := ntlayout.ParseGridTemplate(raw, nil)
			if err != nil {
				return err
			}
			if len(gt.Tracks) == 1 {
				vName := td.Var
				*td = gt.Tracks[0]
				td.Var = vName
			}
		}
	}

	if rawCols, ok := varRefs["@columns"]; ok {
		gt, err := ntlayout.ParseGridTemplate(rawCols, vars)
		if err != nil {
			return err
		}
		dst.GridTemplateColumns = gt
	}
	if rawRows, ok := varRefs["@rows"]; ok {
		gt, err := ntlayout.ParseGridTemplate(rawRows, vars)
		if err != nil {
			return err
		}
		dst.GridTemplateRows = gt
	}
	if v, ok := varRefs["width"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, false, false, vars)
		if err != nil {
			return err
		}
		dst.Size.Width = d
	}
	if v, ok := varRefs["height"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, false, false, vars)
		if err != nil {
			return err
		}
		dst.Size.Height = d
	}
	if v, ok := varRefs["min-width"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, false, false, vars)
		if err != nil {
			return err
		}
		dst.MinSize.Width = d
	}
	if v, ok := varRefs["min-height"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, false, false, vars)
		if err != nil {
			return err
		}
		dst.MinSize.Height = d
	}
	if v, ok := varRefs["max-width"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, true, false, vars)
		if err != nil {
			return err
		}
		dst.MaxSize.Width = d
	}
	if v, ok := varRefs["max-height"]; ok {
		d, _, err := ntlayout.ParseDimension(v, false, true, false, vars)
		if err != nil {
			return err
		}
		dst.MaxSize.Height = d
	}
	return nil
}

func whenMatches(w ntlayout.When, vp ntlayout.Size[float32], scaleFn func(ntlayout.Dimension, bool) float32) bool {
	if minW, ok := w.MinWidth.Unwrap(); ok && vp.Width < scaleFn(minW, true)-1e-5 {
		return false
	}
	if maxW, ok := w.MaxWidth.Unwrap(); ok && vp.Width > scaleFn(maxW, true)+1e-5 {
		return false
	}
	if minH, ok := w.MinHeight.Unwrap(); ok && vp.Height < scaleFn(minH, false)-1e-5 {
		return false
	}
	if maxH, ok := w.MaxHeight.Unwrap(); ok && vp.Height > scaleFn(maxH, false)+1e-5 {
		return false
	}
	return true
}

func stylesEqual(a, b ntlayout.Style) bool {
	if a.Display != b.Display || a.Direction != b.Direction || a.BoxSizing != b.BoxSizing ||
		a.Position != b.Position || a.Overflow != b.Overflow || a.ScrollbarWidth != b.ScrollbarWidth ||
		a.Size != b.Size || a.MinSize != b.MinSize || a.MaxSize != b.MaxSize ||
		a.AspectRatio != b.AspectRatio || a.Inset != b.Inset || a.Padding != b.Padding ||
		a.Border != b.Border || a.Margin != b.Margin || a.Gap != b.Gap ||
		a.GridAutoFlow != b.GridAutoFlow || a.GridRow != b.GridRow || a.GridColumn != b.GridColumn ||
		a.GridArea != b.GridArea || a.FlexDirection != b.FlexDirection || a.FlexWrap != b.FlexWrap ||
		a.FlexGrow != b.FlexGrow || a.FlexShrink != b.FlexShrink || a.FlexBasis != b.FlexBasis ||
		a.Order != b.Order || a.JustifyContent != b.JustifyContent || a.AlignContent != b.AlignContent ||
		a.JustifyItems != b.JustifyItems || a.AlignItems != b.AlignItems ||
		a.JustifySelf != b.JustifySelf || a.AlignSelf != b.AlignSelf {
		return false
	}
	if !slices.Equal(a.GridTemplateAreas, b.GridTemplateAreas) ||
		!slices.Equal(a.GridAutoColumns, b.GridAutoColumns) ||
		!slices.Equal(a.GridAutoRows, b.GridAutoRows) {
		return false
	}
	return gridTemplatesEqual(a.GridTemplateColumns, b.GridTemplateColumns) &&
		gridTemplatesEqual(a.GridTemplateRows, b.GridTemplateRows)
}

func gridTemplatesEqual(a, b ntlayout.GridTemplate) bool {
	if len(a.Tracks) != len(b.Tracks) || len(a.LineNames) != len(b.LineNames) {
		return false
	}
	for i := range a.LineNames {
		if !slices.Equal(a.LineNames[i], b.LineNames[i]) {
			return false
		}
	}
	for i := range a.Tracks {
		ta, tb := a.Tracks[i], b.Tracks[i]
		if ta.Single != tb.Single || ta.Repeat != tb.Repeat || ta.Count != tb.Count || ta.Var != tb.Var {
			return false
		}
		if !slices.Equal(ta.Tracks, tb.Tracks) || len(ta.InnerLineNames) != len(tb.InnerLineNames) {
			return false
		}
		for k := range ta.InnerLineNames {
			if !slices.Equal(ta.InnerLineNames[k], tb.InnerLineNames[k]) {
				return false
			}
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Canonical Tree -> Document -> Deterministic JSON Serialization
// ---------------------------------------------------------------------------

// FromTree extracts a canonical Document from tree rooted at root (preserving
// declarative base styles, "$vars", node IDs, slot names, and breakpoints).
func FromTree(tree *ntlayout.ArenaTree, root ntlayout.NodeID) (*Document, error) {
	if tree == nil || !tree.Valid(root) {
		return nil, errors.New("ntlayout/spec: invalid tree or root NodeID")
	}
	doc := &Document{
		Version: SchemaVersion,
		ID:      tree.DocID(),
		Vars:    collectTreeVars(tree),
		Root:    nodeSpecFromTree(tree, root),
	}
	return doc, nil
}

// MarshalTreeJSON serializes tree rooted at root directly into canonical JSON.
func MarshalTreeJSON(tree *ntlayout.ArenaTree, root ntlayout.NodeID) ([]byte, error) {
	doc, err := FromTree(tree, root)
	if err != nil {
		return nil, err
	}
	return MarshalJSON(doc)
}

// MarshalJSON serializes doc into deterministic, canonical UTF-8 JSON with
// stable field order and sorted variable keys.
func MarshalJSON(doc *Document) ([]byte, error) {
	if doc == nil {
		return nil, errors.New("ntlayout/spec: nil Document")
	}
	var buf bytes.Buffer
	writeCanonicalDoc(&buf, doc)
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func nodeSpecFromTree(tree *ntlayout.ArenaTree, id ntlayout.NodeID) NodeSpec {
	s := tree.BaseStyle(id)
	meta := tree.Meta(id)
	ns := NodeSpec{
		ID:    meta.ID,
		Slot:  meta.Slot,
		Style: styleToCanonicalPatch(s, meta.VarRefs),
	}
	for _, bp := range meta.Breakpoints {
		if bpSpec, ok := rawMapToBreakpointSpec(bp); ok {
			ns.Breakpoints = append(ns.Breakpoints, bpSpec)
		}
	}
	for _, cid := range tree.Children(id) {
		ns.Children = append(ns.Children, nodeSpecFromTree(tree, cid))
	}
	return ns
}

func styleToCanonicalPatch(s ntlayout.Style, varRefs map[string]string) StylePatch {
	def := ntlayout.DefaultStyle()
	var p StylePatch

	if s.Display != def.Display {
		p.Display = s.Display.String()
	}
	if s.Direction != def.Direction {
		p.Direction = s.Direction.String()
	}
	if s.BoxSizing != def.BoxSizing {
		p.BoxSizing = s.BoxSizing.String()
	}
	if s.Position != def.Position {
		p.Position = s.Position.String()
	}
	if s.Inset != def.Inset {
		if vr, ok := varRefs["inset"]; ok {
			p.Inset = vr
		} else {
			p.Inset = ntlayout.FormatEdgeDims(s.Inset)
		}
	}
	if s.Size.Width != def.Size.Width {
		if vr, ok := varRefs["width"]; ok {
			p.Width = vr
		} else {
			p.Width = ntlayout.FormatDimension(s.Size.Width)
		}
	}
	if s.Size.Height != def.Size.Height {
		if vr, ok := varRefs["height"]; ok {
			p.Height = vr
		} else {
			p.Height = ntlayout.FormatDimension(s.Size.Height)
		}
	}
	if s.MinSize.Width != def.MinSize.Width {
		if vr, ok := varRefs["min-width"]; ok {
			p.MinWidth = vr
		} else {
			p.MinWidth = ntlayout.FormatDimension(s.MinSize.Width)
		}
	}
	if s.MinSize.Height != def.MinSize.Height {
		if vr, ok := varRefs["min-height"]; ok {
			p.MinHeight = vr
		} else {
			p.MinHeight = ntlayout.FormatDimension(s.MinSize.Height)
		}
	}
	if s.MaxSize.Width != def.MaxSize.Width && s.MaxSize.Width.Kind != ntlayout.DimNone {
		if vr, ok := varRefs["max-width"]; ok {
			p.MaxWidth = vr
		} else {
			p.MaxWidth = ntlayout.FormatDimension(s.MaxSize.Width)
		}
	}
	if s.MaxSize.Height != def.MaxSize.Height && s.MaxSize.Height.Kind != ntlayout.DimNone {
		if vr, ok := varRefs["max-height"]; ok {
			p.MaxHeight = vr
		} else {
			p.MaxHeight = ntlayout.FormatDimension(s.MaxSize.Height)
		}
	}
	if ar, ok := s.AspectRatio.Unwrap(); ok {
		if rawAR, hasRaw := varRefs["@aspect-ratio"]; hasRaw {
			p.AspectRatio = rawAR
		} else {
			p.AspectRatio = ntlayout.FormatScalar(ar)
		}
	}
	if s.Padding != def.Padding {
		if vr, ok := varRefs["padding"]; ok {
			p.Padding = vr
		} else {
			p.Padding = ntlayout.FormatEdgeDims(s.Padding)
		}
	}
	if s.Border != def.Border {
		p.Border = ntlayout.FormatEdgeDims(s.Border)
	}
	if s.Margin != def.Margin {
		if vr, ok := varRefs["margin"]; ok {
			p.Margin = vr
		} else {
			p.Margin = ntlayout.FormatEdgeDims(s.Margin)
		}
	}
	if s.Overflow != def.Overflow {
		p.Overflow = &OverflowSpec{X: s.Overflow.Width, Y: s.Overflow.Height}
	}
	if s.ScrollbarWidth != def.ScrollbarWidth {
		p.ScrollbarWidth = ntlayout.FormatScalar(s.ScrollbarWidth)
	}
	if cols := ntlayout.FormatGridTemplate(s.GridTemplateColumns); cols != "" {
		if rawC, ok := varRefs["@columns"]; ok && cols != rawC && !strings.Contains(cols, "$") {
			p.Columns = rawC
		} else {
			p.Columns = cols
		}
	}
	if rows := ntlayout.FormatGridTemplate(s.GridTemplateRows); rows != "" {
		if rawR, ok := varRefs["@rows"]; ok && rows != rawR && !strings.Contains(rows, "$") {
			p.Rows = rawR
		} else {
			p.Rows = rows
		}
	}
	if len(s.GridTemplateAreas) > 0 {
		p.GridTemplateAreas = slices.Clone(s.GridTemplateAreas)
	}
	if ac := ntlayout.FormatTrackList(s.GridAutoColumns); ac != "" {
		p.AutoColumns = ac
	}
	if ar := ntlayout.FormatTrackList(s.GridAutoRows); ar != "" {
		p.AutoRows = ar
	}
	if s.GridAutoFlow != def.GridAutoFlow {
		p.AutoFlow = s.GridAutoFlow.String()
	}
	if s.Gap != def.Gap {
		if vr, ok := varRefs["gap"]; ok {
			p.Gap = vr
		} else {
			p.Gap = ntlayout.FormatGap(s.Gap)
		}
	}
	if s.GridArea != "" {
		p.GridArea = s.GridArea
	} else {
		if s.GridRow != def.GridRow {
			p.GridRow = ntlayout.FormatLineRange(s.GridRow)
		}
		if s.GridColumn != def.GridColumn {
			p.GridColumn = ntlayout.FormatLineRange(s.GridColumn)
		}
	}
	if s.FlexDirection != def.FlexDirection {
		p.FlexDirection = s.FlexDirection.String()
	}
	if s.FlexWrap != def.FlexWrap {
		p.FlexWrap = s.FlexWrap.String()
	}
	if s.FlexGrow != def.FlexGrow {
		fg := s.FlexGrow
		p.FlexGrow = &fg
	}
	if s.FlexShrink != def.FlexShrink {
		fs := s.FlexShrink
		p.FlexShrink = &fs
	}
	if s.FlexBasis != def.FlexBasis {
		if vr, ok := varRefs["flex-basis"]; ok {
			p.FlexBasis = vr
		} else {
			p.FlexBasis = ntlayout.FormatDimension(s.FlexBasis)
		}
	}
	if s.Order != def.Order {
		ord := s.Order
		p.Order = &ord
	}
	if s.JustifyContent != def.JustifyContent {
		p.JustifyContent = s.JustifyContent.String()
	}
	if s.AlignContent != def.AlignContent {
		p.AlignContent = s.AlignContent.String()
	}
	if s.JustifyItems != def.JustifyItems {
		p.JustifyItems = s.JustifyItems.String()
	}
	if s.AlignItems != def.AlignItems {
		p.AlignItems = s.AlignItems.String()
	}
	if s.JustifySelf != def.JustifySelf {
		p.JustifySelf = s.JustifySelf.String()
	}
	if s.AlignSelf != def.AlignSelf {
		p.AlignSelf = s.AlignSelf.String()
	}
	return p
}

func stylePatchToOrderedRawMap(w WhenSpec, p StylePatch) map[string]any {
	return map[string]any{
		"when":  w,
		"props": p,
	}
}

func rawMapToBreakpointSpec(bp ntlayout.Breakpoint) (BreakpointSpec, bool) {
	if bp.Raw != nil {
		w, ok1 := bp.Raw["when"].(WhenSpec)
		p, ok2 := bp.Raw["props"].(StylePatch)
		if ok1 && ok2 {
			return BreakpointSpec{When: w, Props: p}, true
		}
	}
	var ws WhenSpec
	if d, ok := bp.When.MinWidth.Unwrap(); ok {
		ws.MinWidth = ntlayout.FormatDimension(d)
	}
	if d, ok := bp.When.MaxWidth.Unwrap(); ok {
		ws.MaxWidth = ntlayout.FormatDimension(d)
	}
	if d, ok := bp.When.MinHeight.Unwrap(); ok {
		ws.MinHeight = ntlayout.FormatDimension(d)
	}
	if d, ok := bp.When.MaxHeight.Unwrap(); ok {
		ws.MaxHeight = ntlayout.FormatDimension(d)
	}
	return BreakpointSpec{When: ws}, true
}

func collectTreeVars(tree *ntlayout.ArenaTree) map[string]string {
	names := tree.VarNames()
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]string, len(names))
	for _, k := range names {
		v, _ := tree.Var(k)
		out[k] = v
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Deterministic pretty-printed JSON writer (2-space indentation, fixed field order).

type jsonObjWriter struct {
	buf    *bytes.Buffer
	indent int
	count  int
}

func newObjWriter(buf *bytes.Buffer, indent int) *jsonObjWriter {
	buf.WriteByte('{')
	return &jsonObjWriter{buf: buf, indent: indent}
}

func (w *jsonObjWriter) fieldPrefix(key string) {
	if w.count > 0 {
		w.buf.WriteByte(',')
	}
	w.count++
	w.buf.WriteByte('\n')
	writeSpaces(w.buf, w.indent+2)
	writeJSONString(w.buf, key)
	w.buf.WriteString(": ")
}

func (w *jsonObjWriter) str(key, val string) {
	if val == "" {
		return
	}
	w.fieldPrefix(key)
	writeJSONString(w.buf, val)
}

func (w *jsonObjWriter) f32(key string, val *float32) {
	if val == nil {
		return
	}
	w.fieldPrefix(key)
	w.buf.WriteString(ntlayout.FormatScalar(*val))
}

func (w *jsonObjWriter) i32(key string, val *int32) {
	if val == nil {
		return
	}
	w.fieldPrefix(key)
	w.buf.WriteString(strconv.Itoa(int(*val)))
}

func (w *jsonObjWriter) strSlice(key string, vals []string) {
	if len(vals) == 0 {
		return
	}
	w.fieldPrefix(key)
	w.buf.WriteByte('[')
	for i, s := range vals {
		if i > 0 {
			w.buf.WriteByte(',')
		}
		w.buf.WriteByte('\n')
		writeSpaces(w.buf, w.indent+4)
		writeJSONString(w.buf, s)
	}
	w.buf.WriteByte('\n')
	writeSpaces(w.buf, w.indent+2)
	w.buf.WriteByte(']')
}

func (w *jsonObjWriter) close() {
	if w.count > 0 {
		w.buf.WriteByte('\n')
		writeSpaces(w.buf, w.indent)
	}
	w.buf.WriteByte('}')
}

func writeSpaces(buf *bytes.Buffer, n int) {
	for range n {
		buf.WriteByte(' ')
	}
}

func writeJSONString(buf *bytes.Buffer, s string) {
	b, _ := json.Marshal(s)
	buf.Write(b)
}

func writeCanonicalDoc(buf *bytes.Buffer, doc *Document) {
	ver := doc.Version
	if ver == "" {
		ver = SchemaVersion
	}
	ow := newObjWriter(buf, 0)
	ow.str("ntlayout", ver)
	ow.str("id", doc.ID)
	if len(doc.Vars) > 0 {
		ow.fieldPrefix("vars")
		vw := newObjWriter(buf, 2)
		for _, k := range sortedKeys(doc.Vars) {
			vw.str(k, doc.Vars[k])
		}
		vw.close()
	}
	ow.fieldPrefix("root")
	writeCanonicalNode(buf, doc.Root, 2)
	ow.close()
}

func writeCanonicalNode(buf *bytes.Buffer, n NodeSpec, indent int) {
	ow := newObjWriter(buf, indent)
	ow.str("id", n.ID)
	ow.str("slot", n.Slot)
	writeStylePatchFields(ow, n.Style)
	if len(n.Breakpoints) > 0 {
		ow.fieldPrefix("breakpoints")
		buf.WriteByte('[')
		for i, bp := range n.Breakpoints {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
			writeSpaces(buf, indent+4)
			bw := newObjWriter(buf, indent+4)
			bw.fieldPrefix("when")
			ww := newObjWriter(buf, indent+6)
			ww.str("min-width", bp.When.MinWidth)
			ww.str("max-width", bp.When.MaxWidth)
			ww.str("min-height", bp.When.MinHeight)
			ww.str("max-height", bp.When.MaxHeight)
			ww.close()
			writeStylePatchFields(bw, bp.Props)
			bw.close()
		}
		buf.WriteByte('\n')
		writeSpaces(buf, indent+2)
		buf.WriteByte(']')
	}
	if len(n.Children) > 0 {
		ow.fieldPrefix("children")
		buf.WriteByte('[')
		for i, ch := range n.Children {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.WriteByte('\n')
			writeSpaces(buf, indent+4)
			writeCanonicalNode(buf, ch, indent+4)
		}
		buf.WriteByte('\n')
		writeSpaces(buf, indent+2)
		buf.WriteByte(']')
	}
	ow.close()
}

func writeStylePatchFields(ow *jsonObjWriter, p StylePatch) {
	ow.str("display", p.Display)
	ow.str("direction", p.Direction)
	ow.str("box-sizing", p.BoxSizing)
	ow.str("position", p.Position)
	ow.str("inset", p.Inset)
	ow.str("width", p.Width)
	ow.str("height", p.Height)
	ow.str("min-width", p.MinWidth)
	ow.str("min-height", p.MinHeight)
	ow.str("max-width", p.MaxWidth)
	ow.str("max-height", p.MaxHeight)
	ow.str("aspect-ratio", p.AspectRatio)
	ow.str("padding", p.Padding)
	ow.str("border", p.Border)
	ow.str("margin", p.Margin)
	if p.Overflow != nil {
		if p.Overflow.X == p.Overflow.Y {
			ow.str("overflow", p.Overflow.X.String())
		} else {
			ow.fieldPrefix("overflow")
			ovw := newObjWriter(ow.buf, ow.indent+2)
			ovw.str("x", p.Overflow.X.String())
			ovw.str("y", p.Overflow.Y.String())
			ovw.close()
		}
	}
	ow.str("scrollbar-width", p.ScrollbarWidth)
	ow.str("columns", p.Columns)
	ow.str("rows", p.Rows)
	ow.strSlice("grid-template-areas", p.GridTemplateAreas)
	ow.str("auto-columns", p.AutoColumns)
	ow.str("auto-rows", p.AutoRows)
	ow.str("auto-flow", p.AutoFlow)
	ow.str("gap", p.Gap)
	ow.str("row-gap", p.RowGap)
	ow.str("column-gap", p.ColumnGap)
	ow.str("grid-area", p.GridArea)
	ow.str("grid-row", p.GridRow)
	ow.str("grid-column", p.GridColumn)
	ow.str("flex-direction", p.FlexDirection)
	ow.str("flex-wrap", p.FlexWrap)
	ow.f32("flex-grow", p.FlexGrow)
	ow.f32("flex-shrink", p.FlexShrink)
	ow.str("flex-basis", p.FlexBasis)
	ow.i32("order", p.Order)
	ow.str("justify-content", p.JustifyContent)
	ow.str("align-content", p.AlignContent)
	ow.str("justify-items", p.JustifyItems)
	ow.str("align-items", p.AlignItems)
	ow.str("justify-self", p.JustifySelf)
	ow.str("align-self", p.AlignSelf)
}
