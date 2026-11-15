// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package ntlayout

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// UnitError is returned when a dimension or track token carries an unrecognized
// unit suffix (e.g. "12pt", "2em", "50vw").
type UnitError struct {
	Path     string
	Property string
	Token    string
	Unit     string
}

func (e *UnitError) Error() string {
	loc := e.Property
	if e.Path != "" && e.Property != "" {
		loc = e.Path + "." + e.Property
	} else if e.Path != "" {
		loc = e.Path
	}
	if loc != "" {
		return fmt.Sprintf("ntlayout: %s: unsupported unit %q in %q (allowed: ch, row, px, m, %%, fr)", loc, e.Unit, e.Token)
	}
	return fmt.Sprintf("ntlayout: unsupported unit %q in %q (allowed: ch, row, px, m, %%, fr)", e.Unit, e.Token)
}

// VarError is returned when a "$name" variable reference is undefined, malformed,
// recursive, or invalid in the target property context.
type VarError struct {
	Path     string
	Property string
	Name     string
	Reason   string
}

func (e *VarError) Error() string {
	loc := e.Property
	if e.Path != "" && e.Property != "" {
		loc = e.Path + "." + e.Property
	} else if e.Path != "" {
		loc = e.Path
	}
	if loc != "" {
		return fmt.Sprintf("ntlayout: %s: variable %q: %s", loc, e.Name, e.Reason)
	}
	return fmt.Sprintf("ntlayout: variable %q: %s", e.Name, e.Reason)
}

// IsIdent reports whether s matches SPEC.md §3 Ident: [A-Za-z_][A-Za-z0-9_-]*.
func IsIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isAlpha {
				return false
			}
		} else if !isAlpha && !isDigit && c != '-' {
			return false
		}
	}
	return true
}

// IsVarName reports whether s is a valid "$<Ident>" variable token.
func IsVarName(s string) bool {
	return len(s) >= 2 && s[0] == '$' && IsIdent(s[1:])
}

// splitNumberUnit splits a strict decimal number prefix from an optional suffix,
// rejecting scientific notation ("1e5"), NaN, and Inf per SPEC.md §3.
func splitNumberUnit(tok string) (val float32, suffix string, ok bool) {
	if tok == "" {
		return 0, "", false
	}
	i := 0
	if tok[i] == '+' || tok[i] == '-' {
		i++
	}
	startDigits := i
	for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
		i++
	}
	hasIntDigits := i > startDigits
	hasFracDigits := false
	if i < len(tok) && tok[i] == '.' {
		i++
		fracStart := i
		for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
			i++
		}
		hasFracDigits = i > fracStart
		if !hasIntDigits && !hasFracDigits {
			return 0, "", false
		}
	} else if !hasIntDigits {
		return 0, "", false
	}
	numStr := tok[:i]
	suffix = tok[i:]
	// Scientific notation like "1e5" has suffix starting with 'e' followed by digits:
	// let caller see suffix "e5" (which fails unit check cleanly as UnitError or syntax error).
	if len(suffix) >= 2 && (suffix[0] == 'e' || suffix[0] == 'E') &&
		(suffix[1] == '+' || suffix[1] == '-' || (suffix[1] >= '0' && suffix[1] <= '9')) {
		return 0, suffix, false
	}
	f64, err := strconv.ParseFloat(numStr, 32)
	if err != nil || math.IsNaN(f64) || math.IsInf(f64, 0) {
		return 0, "", false
	}
	if f64 == 0 {
		f64 = 0 // normalize -0
	}
	return float32(f64), suffix, true
}

// ParseLength parses a strict Length token ("24", "28ch", "1row", "12px", "0.5m").
func ParseLength(s string, allowNeg bool) (Dimension, error) {
	s = strings.TrimSpace(s)
	val, suffix, ok := splitNumberUnit(s)
	if !ok {
		return Dimension{}, fmt.Errorf("invalid length %q", s)
	}
	if !allowNeg && (val < 0 || strings.HasPrefix(s, "-")) {
		return Dimension{}, fmt.Errorf("negative length %q not allowed", s)
	}
	u, validUnit := ParseUnit(suffix)
	if !validUnit {
		return Dimension{}, &UnitError{Token: s, Unit: suffix}
	}
	return LengthUnit(val, u), nil
}

// ParseLengthPercent parses a Length or Percent token ("24", "28ch", "50%").
func ParseLengthPercent(s string, allowNeg bool) (Dimension, error) {
	s = strings.TrimSpace(s)
	val, suffix, ok := splitNumberUnit(s)
	if !ok {
		return Dimension{}, fmt.Errorf("invalid length-percent %q", s)
	}
	if !allowNeg && (val < 0 || strings.HasPrefix(s, "-")) {
		return Dimension{}, fmt.Errorf("negative value %q not allowed", s)
	}
	if suffix == "%" {
		return Percent(val), nil
	}
	u, validUnit := ParseUnit(suffix)
	if !validUnit {
		return Dimension{}, &UnitError{Token: s, Unit: suffix}
	}
	return LengthUnit(val, u), nil
}

// ParseDimension parses a Dimension token ("auto", "none", "content", "$var",
// Length, or Percent).
func ParseDimension(s string, allowNeg, allowNone, allowContent bool, vars map[string]string) (d Dimension, varRef string, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Dimension{}, "", fmt.Errorf("empty dimension")
	}
	if strings.HasPrefix(s, "$") {
		if !IsVarName(s) {
			return Dimension{}, "", &VarError{Name: s, Reason: "invalid variable identifier"}
		}
		raw, ok := vars[s]
		if !ok {
			return Dimension{}, "", &VarError{Name: s, Reason: "undefined variable"}
		}
		if strings.Contains(raw, "$") {
			return Dimension{}, "", &VarError{Name: s, Reason: "recursive variable reference is forbidden"}
		}
		resolved, _, err := ParseDimension(raw, allowNeg, allowNone, allowContent, nil)
		if err != nil {
			return Dimension{}, "", fmt.Errorf("variable %s (%q): %w", s, raw, err)
		}
		return resolved, s, nil
	}
	switch s {
	case "auto":
		return Auto(), "", nil
	case "none":
		if !allowNone {
			return Dimension{}, "", fmt.Errorf(`"none" is only valid on max-width / max-height`)
		}
		return MaxNone(), "", nil
	case "content":
		if !allowContent {
			return Dimension{}, "", fmt.Errorf(`"content" is only valid on flex-basis`)
		}
		return BasisContent(), "", nil
	}
	lp, err := ParseLengthPercent(s, allowNeg)
	if err != nil {
		return Dimension{}, "", err
	}
	return lp, "", nil
}

// FormatScalar formats a float32 cleanly without trailing zeros or "-0".
func FormatScalar(v float32) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

// FormatDimension returns the canonical string representation of d.
func FormatDimension(d Dimension) string {
	switch d.Kind {
	case DimAuto:
		return "auto"
	case DimNone:
		return "none"
	case DimContent:
		return "content"
	case DimPercent:
		return FormatScalar(d.Value) + "%"
	case DimLength:
		return FormatScalar(d.Value) + d.Unit.String()
	default:
		return "auto"
	}
}

// EdgeParseMode governs which tokens are valid inside ParseEdgeDims.
type EdgeParseMode uint8

const (
	EdgeModeDimension EdgeParseMode = iota // margin / inset: Length | Percent | "auto" (signed)
	EdgeModePadding                        // padding: NonNegLength | NonNegPercent
	EdgeModeBorder                         // border: NonNegLength
)

// ParseEdgeToken parses a single edge token according to mode.
func ParseEdgeToken(tok string, mode EdgeParseMode, vars map[string]string) (Dimension, string, error) {
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(tok, "$") {
		if !IsVarName(tok) {
			return Dimension{}, "", &VarError{Name: tok, Reason: "invalid variable identifier"}
		}
		raw, ok := vars[tok]
		if !ok {
			return Dimension{}, "", &VarError{Name: tok, Reason: "undefined variable"}
		}
		if strings.Contains(raw, "$") {
			return Dimension{}, "", &VarError{Name: tok, Reason: "recursive variable reference is forbidden"}
		}
		d, _, err := ParseEdgeToken(raw, mode, nil)
		if err != nil {
			return Dimension{}, "", err
		}
		return d, tok, nil
	}
	switch mode {
	case EdgeModeDimension:
		return ParseDimension(tok, true, false, false, nil)
	case EdgeModePadding:
		d, err := ParseLengthPercent(tok, false)
		return d, "", err
	case EdgeModeBorder:
		d, err := ParseLength(tok, false)
		return d, "", err
	default:
		return Dimension{}, "", fmt.Errorf("unknown edge parse mode")
	}
}

// ParseEdgeDims parses 1..4 whitespace-separated CSS TRBL edge tokens.
func ParseEdgeDims(s string, mode EdgeParseMode, vars map[string]string) (EdgeDims, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 || len(fields) > 4 {
		return EdgeDims{}, fmt.Errorf("expected 1..4 edge values, got %d in %q", len(fields), s)
	}
	var parsed [4]Dimension
	for i, f := range fields {
		d, _, err := ParseEdgeToken(f, mode, vars)
		if err != nil {
			return EdgeDims{}, err
		}
		parsed[i] = d
	}
	switch len(fields) {
	case 1:
		return EdgesAll(parsed[0]), nil
	case 2:
		return EdgesSymmetric(parsed[0], parsed[1]), nil
	case 3:
		return EdgeDims{Top: parsed[0], Right: parsed[1], Bottom: parsed[2], Left: parsed[1]}, nil
	default:
		return EdgeDims{Top: parsed[0], Right: parsed[1], Bottom: parsed[2], Left: parsed[3]}, nil
	}
}

// FormatEdgeDims formats e in minimal canonical CSS 1..4 token shorthand.
func FormatEdgeDims(e EdgeDims) string {
	t := FormatDimension(e.Top)
	r := FormatDimension(e.Right)
	b := FormatDimension(e.Bottom)
	l := FormatDimension(e.Left)
	if r == l {
		if t == b {
			if t == r {
				return t
			}
			return t + " " + r
		}
		return t + " " + r + " " + b
	}
	return t + " " + r + " " + b + " " + l
}

// ParseGap parses CSS gap shorthand ("<row-gap>" or "<row-gap> <column-gap>").
// Note that Style.Gap stores Width = column-gap and Height = row-gap.
func ParseGap(s string, vars map[string]string) (Size[Dimension], error) {
	fields := strings.Fields(s)
	if len(fields) == 0 || len(fields) > 2 {
		return Size[Dimension]{}, fmt.Errorf("expected 1 or 2 gap values, got %d in %q", len(fields), s)
	}
	rowGap, _, err := ParseEdgeToken(fields[0], EdgeModePadding, vars)
	if err != nil {
		return Size[Dimension]{}, err
	}
	colGap := rowGap
	if len(fields) == 2 {
		colGap, _, err = ParseEdgeToken(fields[1], EdgeModePadding, vars)
		if err != nil {
			return Size[Dimension]{}, err
		}
	}
	return Size[Dimension]{Width: colGap, Height: rowGap}, nil
}

// FormatGap formats g (Width = column-gap, Height = row-gap) as canonical CSS gap shorthand.
func FormatGap(g Size[Dimension]) string {
	r := FormatDimension(g.Height)
	c := FormatDimension(g.Width)
	if r == c {
		return r
	}
	return r + " " + c
}

// ParseAspectRatio parses a positive aspect-ratio ("1.7778" or "16 / 9").
func ParseAspectRatio(s string) (float32, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty aspect-ratio")
	}
	if numStr, denStr, hasSlash := strings.Cut(s, "/"); hasSlash {
		if strings.Contains(denStr, "/") {
			return 0, fmt.Errorf("invalid aspect-ratio %q", s)
		}
		num, suf1, ok1 := splitNumberUnit(strings.TrimSpace(numStr))
		den, suf2, ok2 := splitNumberUnit(strings.TrimSpace(denStr))
		if !ok1 || !ok2 || suf1 != "" || suf2 != "" || num <= 0 || den <= 0 {
			return 0, fmt.Errorf("aspect-ratio %q must be positive <num>/<den>", s)
		}
		return num / den, nil
	}
	v, suf, ok := splitNumberUnit(s)
	if !ok || suf != "" || v <= 0 {
		return 0, fmt.Errorf("aspect-ratio %q must be a positive number", s)
	}
	return v, nil
}

// ParseTrackBreadth parses a single min or max track breadth token.
func ParseTrackBreadth(tok string, allowFlex bool) (TrackBreadth, error) {
	tok = strings.TrimSpace(tok)
	switch tok {
	case "auto":
		return BreadthAutoVal(), nil
	case "min-content":
		return MinContent(), nil
	case "max-content":
		return MaxContent(), nil
	}
	val, suffix, ok := splitNumberUnit(tok)
	if !ok {
		return TrackBreadth{}, fmt.Errorf("invalid track breadth %q", tok)
	}
	if val < 0 || strings.HasPrefix(tok, "-") {
		return TrackBreadth{}, fmt.Errorf("negative track breadth %q not allowed", tok)
	}
	switch suffix {
	case "fr":
		if !allowFlex {
			return TrackBreadth{}, fmt.Errorf("flexible breadth %q is not valid as a track minimum", tok)
		}
		return Fr(val), nil
	case "%":
		return BreadthPercentVal(val), nil
	default:
		u, validUnit := ParseUnit(suffix)
		if !validUnit {
			return TrackBreadth{}, &UnitError{Token: tok, Unit: suffix}
		}
		return BreadthLengthVal(val, u), nil
	}
}

// FormatTrackBreadth formats a single TrackBreadth.
func FormatTrackBreadth(b TrackBreadth) string {
	switch b.Kind {
	case BreadthAuto:
		return "auto"
	case BreadthLength:
		return FormatScalar(b.Value) + b.Unit.String()
	case BreadthPercent:
		return FormatScalar(b.Value) + "%"
	case BreadthFr:
		return FormatScalar(b.Value) + "fr"
	case BreadthMinContent:
		return "min-content"
	case BreadthMaxContent:
		return "max-content"
	case BreadthFitContent:
		if b.Value < 0 {
			return "fit-content(" + FormatScalar(-b.Value) + "%)"
		}
		return "fit-content(" + FormatScalar(b.Value) + b.Unit.String() + ")"
	default:
		return "auto"
	}
}

// ParseTrackSize parses a single non-repeat TrackSize ("1fr", "28ch", "minmax(24ch, 1fr)", "fit-content(50%)").
func ParseTrackSize(tok string) (TrackSize, error) {
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(tok, "minmax(") && strings.HasSuffix(tok, ")") {
		inner := tok[len("minmax(") : len(tok)-1]
		minStr, maxStr, ok := strings.Cut(inner, ",")
		if !ok || strings.Contains(maxStr, ",") {
			return TrackSize{}, fmt.Errorf("invalid minmax() syntax %q", tok)
		}
		minB, err := ParseTrackBreadth(minStr, false)
		if err != nil {
			return TrackSize{}, err
		}
		maxB, err := ParseTrackBreadth(maxStr, true)
		if err != nil {
			return TrackSize{}, err
		}
		return TrackMinMax(minB, maxB), nil
	}
	if strings.HasPrefix(tok, "fit-content(") && strings.HasSuffix(tok, ")") {
		inner := strings.TrimSpace(tok[len("fit-content(") : len(tok)-1])
		lim, err := ParseLengthPercent(inner, false)
		if err != nil {
			return TrackSize{}, err
		}
		return TrackFitContent(lim), nil
	}
	b, err := ParseTrackBreadth(tok, true)
	if err != nil {
		return TrackSize{}, err
	}
	if b.Kind == BreadthFr {
		return TrackFr(b.Value), nil
	}
	return TrackSize{Min: b, Max: b, Syntax: TrackSyntaxSingle}, nil
}

// FormatTrackSize returns the canonical string form of t.
func FormatTrackSize(t TrackSize) string {
	switch t.Syntax {
	case TrackSyntaxFitContent:
		return "fit-content(" + FormatDimension(t.Limit) + ")"
	case TrackSyntaxMinMax:
		return "minmax(" + FormatTrackBreadth(t.Min) + ", " + FormatTrackBreadth(t.Max) + ")"
	default:
		if t.Max.Kind == BreadthFr && t.Min.Kind == BreadthAuto {
			return FormatTrackBreadth(t.Max)
		}
		if t.Min != t.Max {
			return "minmax(" + FormatTrackBreadth(t.Min) + ", " + FormatTrackBreadth(t.Max) + ")"
		}
		return FormatTrackBreadth(t.Max)
	}
}

// tokenizeTemplate splits a grid track template string into top-level tokens:
// bracketed "[line names]", function calls "minmax(...)" / "repeat(...)" /
// "fit-content(...)", or bare tokens.
func tokenizeTemplate(s string) ([]string, error) {
	var tokens []string
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i >= n {
			break
		}
		if s[i] == '[' {
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("unclosed '[' in track template %q", s)
			}
			tokens = append(tokens, s[i:i+end+1])
			i += end + 1
			continue
		}
		start := i
		depth := 0
		for i < n {
			c := s[i]
			if c == '(' {
				depth++
				i++
				continue
			}
			if c == ')' {
				depth--
				if depth < 0 {
					return nil, fmt.Errorf("unexpected ')' in track template %q", s)
				}
				i++
				if depth == 0 {
					break
				}
				continue
			}
			if depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '[') {
				break
			}
			i++
		}
		if depth != 0 {
			return nil, fmt.Errorf("unclosed '(' in track template %q", s)
		}
		tokens = append(tokens, s[start:i])
	}
	return tokens, nil
}

func parseBracketNames(tok string) ([]string, error) {
	inner := strings.TrimSpace(tok[1 : len(tok)-1])
	if inner == "" {
		return nil, nil
	}
	names := strings.Fields(inner)
	for _, name := range names {
		if !IsIdent(name) || name == "span" || name == "auto" {
			return nil, fmt.Errorf("invalid grid line name %q", name)
		}
	}
	return names, nil
}

func isFixedBreadth(b TrackBreadth) bool {
	return b.Kind == BreadthLength || b.Kind == BreadthPercent
}

// ParseGridTemplate parses a CSS Grid track template string ("1fr 1ch $right-pane",
// "repeat(auto-fill, minmax(120px, 1fr))", "[nav-start] 28ch [nav-end] 1fr", or "none").
func ParseGridTemplate(s string, vars map[string]string) (GridTemplate, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "none" {
		return GridTemplate{}, nil
	}
	tokens, err := tokenizeTemplate(s)
	if err != nil {
		return GridTemplate{}, err
	}
	var (
		defs      []TrackDef
		lineNames [][]string
		hasNames  bool
		autoSeen  bool
	)
	appendLineNames := func(idx int, names []string) {
		if len(names) == 0 {
			return
		}
		hasNames = true
		for len(lineNames) <= idx {
			lineNames = append(lineNames, nil)
		}
		lineNames[idx] = append(lineNames[idx], names...)
	}

	for _, tok := range tokens {
		if strings.HasPrefix(tok, "[") {
			names, err := parseBracketNames(tok)
			if err != nil {
				return GridTemplate{}, err
			}
			appendLineNames(len(defs), names)
			continue
		}
		if strings.HasPrefix(tok, "$") {
			if !IsVarName(tok) {
				return GridTemplate{}, &VarError{Name: tok, Reason: "invalid variable identifier"}
			}
			raw, ok := vars[tok]
			if !ok {
				return GridTemplate{}, &VarError{Name: tok, Reason: "undefined variable"}
			}
			if strings.Contains(raw, "$") {
				return GridTemplate{}, &VarError{Name: tok, Reason: "recursive variable reference is forbidden"}
			}
			sub, err := ParseGridTemplate(raw, nil)
			if err != nil {
				return GridTemplate{}, fmt.Errorf("variable %s (%q): %w", tok, raw, err)
			}
			if len(sub.Tracks) == 1 && len(sub.LineNames) == 0 {
				def := sub.Tracks[0]
				def.Var = tok
				if def.Repeat == RepeatAutoFill || def.Repeat == RepeatAutoFit {
					if autoSeen {
						return GridTemplate{}, fmt.Errorf("at most one auto-repeat allowed per track list")
					}
					autoSeen = true
				}
				defs = append(defs, def)
				continue
			}
			base := len(defs)
			for i, names := range sub.LineNames {
				appendLineNames(base+i, names)
			}
			for _, def := range sub.Tracks {
				if def.Repeat == RepeatAutoFill || def.Repeat == RepeatAutoFit {
					if autoSeen {
						return GridTemplate{}, fmt.Errorf("at most one auto-repeat allowed per track list")
					}
					autoSeen = true
				}
				defs = append(defs, def)
			}
			continue
		}
		if strings.HasPrefix(tok, "repeat(") && strings.HasSuffix(tok, ")") {
			def, err := parseRepeatTrackDef(tok, vars)
			if err != nil {
				return GridTemplate{}, err
			}
			if def.Repeat == RepeatAutoFill || def.Repeat == RepeatAutoFit {
				if autoSeen {
					return GridTemplate{}, fmt.Errorf("at most one auto-repeat allowed per track list")
				}
				autoSeen = true
			}
			defs = append(defs, def)
			continue
		}
		ts, err := ParseTrackSize(tok)
		if err != nil {
			return GridTemplate{}, err
		}
		defs = append(defs, SingleTrack(ts))
	}

	// Per CSS Grid §7.2.3.2, intrinsic/flexible tracks cannot mix with auto-fill/auto-fit.
	if autoSeen {
		for _, d := range defs {
			switch d.Repeat {
			case RepeatNone:
				if !isFixedBreadth(d.Single.Min) && !isFixedBreadth(d.Single.Max) {
					return GridTemplate{}, fmt.Errorf("intrinsic or flexible tracks cannot mix with repeat(auto-fill/auto-fit)")
				}
			case RepeatCount:
				for _, tr := range d.Tracks {
					if !isFixedBreadth(tr.Min) && !isFixedBreadth(tr.Max) {
						return GridTemplate{}, fmt.Errorf("intrinsic or flexible tracks cannot mix with repeat(auto-fill/auto-fit)")
					}
				}
			}
		}
	}

	if hasNames {
		for len(lineNames) <= len(defs) {
			lineNames = append(lineNames, nil)
		}
	}
	return GridTemplate{Tracks: defs, LineNames: lineNames}, nil
}

func parseRepeatTrackDef(tok string, vars map[string]string) (TrackDef, error) {
	inner := tok[len("repeat(") : len(tok)-1]
	countStr, rest, ok := strings.Cut(inner, ",")
	if !ok {
		return TrackDef{}, fmt.Errorf("invalid repeat() syntax %q", tok)
	}
	countStr = strings.TrimSpace(countStr)
	var mode RepeatMode
	var count uint16
	switch countStr {
	case "auto-fill":
		mode = RepeatAutoFill
	case "auto-fit":
		mode = RepeatAutoFit
	default:
		n, err := strconv.ParseUint(countStr, 10, 16)
		if err != nil || n == 0 || strings.HasPrefix(countStr, "+") {
			return TrackDef{}, fmt.Errorf("repeat() count %q must be a positive integer, auto-fill, or auto-fit", countStr)
		}
		mode = RepeatCount
		count = uint16(n)
	}

	subTokens, err := tokenizeTemplate(rest)
	if err != nil {
		return TrackDef{}, err
	}
	var (
		tracks    []TrackSize
		innerLine [][]string
		hasNames  bool
	)
	addInner := func(idx int, names []string) {
		if len(names) == 0 {
			return
		}
		hasNames = true
		for len(innerLine) <= idx {
			innerLine = append(innerLine, nil)
		}
		innerLine[idx] = append(innerLine[idx], names...)
	}

	for _, st := range subTokens {
		if strings.HasPrefix(st, "[") {
			names, err := parseBracketNames(st)
			if err != nil {
				return TrackDef{}, err
			}
			addInner(len(tracks), names)
			continue
		}
		if strings.HasPrefix(st, "repeat(") {
			return TrackDef{}, fmt.Errorf("nested repeat() is forbidden in %q", tok)
		}
		if strings.HasPrefix(st, "$") {
			if !IsVarName(st) {
				return TrackDef{}, &VarError{Name: st, Reason: "invalid variable identifier"}
			}
			raw, ok := vars[st]
			if !ok {
				return TrackDef{}, &VarError{Name: st, Reason: "undefined variable"}
			}
			if strings.Contains(raw, "$") {
				return TrackDef{}, &VarError{Name: st, Reason: "recursive variable reference is forbidden"}
			}
			ts, err := ParseTrackSize(raw)
			if err != nil {
				return TrackDef{}, err
			}
			tracks = append(tracks, ts)
			continue
		}
		ts, err := ParseTrackSize(st)
		if err != nil {
			return TrackDef{}, err
		}
		tracks = append(tracks, ts)
	}
	if len(tracks) == 0 {
		return TrackDef{}, fmt.Errorf("repeat() requires at least one track in %q", tok)
	}
	if mode == RepeatAutoFill || mode == RepeatAutoFit {
		for _, tr := range tracks {
			if tr.Syntax == TrackSyntaxFitContent || (!isFixedBreadth(tr.Min) && !isFixedBreadth(tr.Max)) {
				return TrackDef{}, fmt.Errorf("repeat(%s, ...) requires a definite fixed min or max breadth in %q", countStr, tok)
			}
		}
	}
	if hasNames {
		for len(innerLine) <= len(tracks) {
			innerLine = append(innerLine, nil)
		}
	}
	return TrackDef{
		Repeat:         mode,
		Count:          count,
		Tracks:         tracks,
		InnerLineNames: innerLine,
	}, nil
}

// FormatGridTemplate formats gt into a canonical track template string.
func FormatGridTemplate(gt GridTemplate) string {
	if len(gt.Tracks) == 0 && len(gt.LineNames) == 0 {
		return ""
	}
	var parts []string
	emitNames := func(idx int) {
		if idx < len(gt.LineNames) && len(gt.LineNames[idx]) > 0 {
			parts = append(parts, "["+strings.Join(gt.LineNames[idx], " ")+"]")
		}
	}
	for i, d := range gt.Tracks {
		emitNames(i)
		if d.Var != "" {
			parts = append(parts, d.Var)
			continue
		}
		switch d.Repeat {
		case RepeatNone:
			parts = append(parts, FormatTrackSize(d.Single))
		case RepeatCount, RepeatAutoFill, RepeatAutoFit:
			var countStr string
			switch d.Repeat {
			case RepeatCount:
				countStr = strconv.Itoa(int(d.Count))
			case RepeatAutoFill:
				countStr = "auto-fill"
			case RepeatAutoFit:
				countStr = "auto-fit"
			}
			var inner []string
			for k, tr := range d.Tracks {
				if k < len(d.InnerLineNames) && len(d.InnerLineNames[k]) > 0 {
					inner = append(inner, "["+strings.Join(d.InnerLineNames[k], " ")+"]")
				}
				inner = append(inner, FormatTrackSize(tr))
			}
			if len(d.Tracks) < len(d.InnerLineNames) && len(d.InnerLineNames[len(d.Tracks)]) > 0 {
				inner = append(inner, "["+strings.Join(d.InnerLineNames[len(d.Tracks)], " ")+"]")
			}
			parts = append(parts, "repeat("+countStr+", "+strings.Join(inner, " ")+")")
		}
	}
	emitNames(len(gt.Tracks))
	return strings.Join(parts, " ")
}

// ParseTrackList parses implicit grid-auto-columns / grid-auto-rows tracks (no repeat() or [lines]).
func ParseTrackList(s string, vars map[string]string) ([]TrackSize, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	tokens, err := tokenizeTemplate(s)
	if err != nil {
		return nil, err
	}
	out := make([]TrackSize, 0, len(tokens))
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "repeat(") {
			return nil, fmt.Errorf("repeat() and [line-names] are forbidden in auto-tracks %q", s)
		}
		if strings.HasPrefix(tok, "$") {
			if !IsVarName(tok) {
				return nil, &VarError{Name: tok, Reason: "invalid variable identifier"}
			}
			raw, ok := vars[tok]
			if !ok {
				return nil, &VarError{Name: tok, Reason: "undefined variable"}
			}
			if strings.Contains(raw, "$") {
				return nil, &VarError{Name: tok, Reason: "recursive variable reference is forbidden"}
			}
			ts, err := ParseTrackSize(raw)
			if err != nil {
				return nil, err
			}
			out = append(out, ts)
			continue
		}
		ts, err := ParseTrackSize(tok)
		if err != nil {
			return nil, err
		}
		out = append(out, ts)
	}
	return out, nil
}

// FormatTrackList formats implicit auto-tracks canonically.
func FormatTrackList(tracks []TrackSize) string {
	if len(tracks) == 0 {
		return ""
	}
	parts := make([]string, len(tracks))
	for i, tr := range tracks {
		parts[i] = FormatTrackSize(tr)
	}
	return strings.Join(parts, " ")
}

// ParseGridLine parses one boundary of a CSS Grid placement property.
func ParseGridLine(s string) (GridLine, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return GridLine{}, fmt.Errorf("empty grid line")
	}
	if len(fields) == 1 && fields[0] == "auto" {
		return LineAuto(), nil
	}
	if fields[0] == "span" || fields[len(fields)-1] == "span" {
		// CSS Grid §8.1 allows "span" before or after the count/ident, canonicalized to "span <n> <ident>".
		var rest []string
		if fields[0] == "span" {
			rest = fields[1:]
		} else {
			rest = fields[:len(fields)-1]
		}
		if len(rest) == 0 || len(rest) > 2 {
			return GridLine{}, fmt.Errorf("invalid span syntax %q", s)
		}
		var count uint64 = 1
		var name string
		hasCount := false
		for _, tok := range rest {
			if n, err := strconv.ParseUint(tok, 10, 15); err == nil && !strings.HasPrefix(tok, "+") {
				if n == 0 || hasCount {
					return GridLine{}, fmt.Errorf("invalid span count in %q", s)
				}
				count = n
				hasCount = true
			} else if IsIdent(tok) && tok != "span" && tok != "auto" {
				if name != "" {
					return GridLine{}, fmt.Errorf("multiple identifiers in span %q", s)
				}
				name = tok
			} else {
				return GridLine{}, fmt.Errorf("invalid token %q in span %q", tok, s)
			}
		}
		return GridLine{Kind: GridLineSpan, Index: int16(count), Name: name}, nil
	}

	if len(fields) > 2 {
		return GridLine{}, fmt.Errorf("too many tokens in grid line %q", s)
	}
	if len(fields) == 1 {
		tok := fields[0]
		if n, err := parseNonZeroLineIndex(tok); err == nil {
			return Line(n), nil
		}
		if IsIdent(tok) && tok != "span" && tok != "auto" {
			return NamedLine(tok), nil
		}
		return GridLine{}, fmt.Errorf("invalid grid line %q", s)
	}

	// 2 tokens: "<index> <ident>" or "<ident> <index>"
	if n, err := parseNonZeroLineIndex(fields[0]); err == nil {
		if !IsIdent(fields[1]) || fields[1] == "span" || fields[1] == "auto" {
			return GridLine{}, fmt.Errorf("invalid grid line identifier %q in %q", fields[1], s)
		}
		return GridLine{Kind: GridLineIndex, Index: n, Name: fields[1]}, nil
	}
	if n, err := parseNonZeroLineIndex(fields[1]); err == nil {
		if !IsIdent(fields[0]) || fields[0] == "span" || fields[0] == "auto" {
			return GridLine{}, fmt.Errorf("invalid grid line identifier %q in %q", fields[0], s)
		}
		return GridLine{Kind: GridLineIndex, Index: n, Name: fields[0]}, nil
	}
	return GridLine{}, fmt.Errorf("invalid grid line %q", s)
}

func parseNonZeroLineIndex(tok string) (int16, error) {
	if strings.HasPrefix(tok, "+") {
		return 0, fmt.Errorf("leading '+' forbidden in line index %q", tok)
	}
	n, err := strconv.ParseInt(tok, 10, 16)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("invalid line index %q", tok)
	}
	return int16(n), nil
}

// FormatGridLine formats gl in canonical CSS Grid syntax.
func FormatGridLine(gl GridLine) string {
	switch gl.Kind {
	case GridLineAuto:
		return "auto"
	case GridLineIndex:
		if gl.Name != "" {
			return strconv.Itoa(int(gl.Index)) + " " + gl.Name
		}
		return strconv.Itoa(int(gl.Index))
	case GridLineName:
		return gl.Name
	case GridLineSpan:
		n := max(int16(1), gl.Index)
		if gl.Name != "" {
			if n == 1 {
				return "span 1 " + gl.Name
			}
			return "span " + strconv.Itoa(int(n)) + " " + gl.Name
		}
		return "span " + strconv.Itoa(int(n))
	default:
		return "auto"
	}
}

// ParseLineRange parses "<start>" or "<start> / <end>" (grid-row / grid-column).
func ParseLineRange(s string) (LineRange, error) {
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return LineRange{}, fmt.Errorf("expected at most one '/' in grid line range %q", s)
	}
	start, err := ParseGridLine(parts[0])
	if err != nil {
		return LineRange{}, err
	}
	end := LineAuto()
	if len(parts) == 2 {
		end, err = ParseGridLine(parts[1])
		if err != nil {
			return LineRange{}, err
		}
	} else if start.Kind == GridLineName {
		// Per CSS Grid §8.4, when grid-row / grid-column omits <end> and <start> is a
		// custom-ident, <end> defaults to the same custom-ident (matching <ident>-start / <ident>-end if an area, or auto if not!).
		// Wait: in CSS Grid §8.4: "If <grid-line> is omitted: if the first <grid-line> is a <custom-ident>,
		// grid-row-end / grid-column-end is set to that <custom-ident>; otherwise, it is set to auto."
		end = start
	}
	return LineRange{Start: start, End: end}, nil
}

// FormatLineRange formats lr canonically.
func FormatLineRange(lr LineRange) string {
	s := FormatGridLine(lr.Start)
	if lr.End.Kind == GridLineAuto {
		return s
	}
	if lr.Start.Kind == GridLineName && lr.End == lr.Start {
		return s
	}
	return s + " / " + FormatGridLine(lr.End)
}

// ParseGridArea parses a CSS grid-area shorthand: either a single named area
// identifier ("price-chart") or up to 4 slash-separated grid lines
// ("<row-start> / <col-start> / <row-end> / <col-end>").
func ParseGridArea(s string) (areaName string, row, col LineRange, err error) {
	parts := strings.Split(s, "/")
	if len(parts) > 4 {
		return "", LineRange{}, LineRange{}, fmt.Errorf("grid-area %q has more than 4 slash segments", s)
	}
	if len(parts) == 1 {
		trimmed := strings.TrimSpace(parts[0])
		if IsIdent(trimmed) && trimmed != "auto" && trimmed != "span" {
			idLine := NamedLine(trimmed)
			return trimmed, LineRange{Start: idLine, End: idLine}, LineRange{Start: idLine, End: idLine}, nil
		}
	}
	var lines [4]GridLine
	for i := range 4 {
		if i < len(parts) {
			gl, err := ParseGridLine(parts[i])
			if err != nil {
				return "", LineRange{}, LineRange{}, err
			}
			lines[i] = gl
		} else {
			// CSS Grid §8.4 omission rules:
			switch i {
			case 1:
				if lines[0].Kind == GridLineName {
					lines[1] = lines[0]
				} else {
					lines[1] = LineAuto()
				}
			case 2:
				if lines[0].Kind == GridLineName {
					lines[2] = lines[0]
				} else {
					lines[2] = LineAuto()
				}
			case 3:
				if lines[1].Kind == GridLineName {
					lines[3] = lines[1]
				} else {
					lines[3] = LineAuto()
				}
			}
		}
	}
	return "", LineRange{Start: lines[0], End: lines[2]}, LineRange{Start: lines[1], End: lines[3]}, nil
}

// Enum parsers for spec and CSS conformance loaders.

func ParseDisplay(s string) (Display, error) {
	switch strings.TrimSpace(s) {
	case "block":
		return DisplayBlock, nil
	case "flex":
		return DisplayFlex, nil
	case "grid":
		return DisplayGrid, nil
	case "none":
		return DisplayNone, nil
	case "volumetric":
		return DisplayVolumetric, nil
	default:
		return DisplayBlock, fmt.Errorf("unknown display %q", s)
	}
}

func ParseDirection(s string) (Direction, error) {
	switch strings.TrimSpace(s) {
	case "inherit":
		return DirectionInherit, nil
	case "ltr":
		return DirectionLTR, nil
	case "rtl":
		return DirectionRTL, nil
	default:
		return DirectionInherit, fmt.Errorf("unknown direction %q", s)
	}
}

func ParseBoxSizing(s string) (BoxSizing, error) {
	switch strings.TrimSpace(s) {
	case "border-box":
		return BoxSizingBorderBox, nil
	case "content-box":
		return BoxSizingContentBox, nil
	default:
		return BoxSizingBorderBox, fmt.Errorf("unknown box-sizing %q", s)
	}
}

func ParsePosition(s string) (Position, error) {
	switch strings.TrimSpace(s) {
	case "relative":
		return PositionRelative, nil
	case "absolute":
		return PositionAbsolute, nil
	default:
		return PositionRelative, fmt.Errorf("unknown position %q", s)
	}
}

func ParseOverflow(s string) (Overflow, error) {
	switch strings.TrimSpace(s) {
	case "visible":
		return OverflowVisible, nil
	case "clip", "hidden":
		return OverflowClip, nil
	case "scroll":
		return OverflowScroll, nil
	default:
		return OverflowVisible, fmt.Errorf("unknown overflow %q", s)
	}
}

func ParseFlexDirection(s string) (FlexDirection, error) {
	switch strings.TrimSpace(s) {
	case "row":
		return FlexRow, nil
	case "column":
		return FlexColumn, nil
	case "row-reverse":
		return FlexRowReverse, nil
	case "column-reverse":
		return FlexColumnReverse, nil
	default:
		return FlexRow, fmt.Errorf("unknown flex-direction %q", s)
	}
}

func ParseFlexWrap(s string) (FlexWrap, error) {
	switch strings.TrimSpace(s) {
	case "nowrap":
		return FlexNoWrap, nil
	case "wrap":
		return FlexWrapWrap, nil
	case "wrap-reverse":
		return FlexWrapReverse, nil
	default:
		return FlexNoWrap, fmt.Errorf("unknown flex-wrap %q", s)
	}
}

func ParseGridAutoFlow(s string) (GridAutoFlow, error) {
	fields := strings.Fields(s)
	hasRow, hasCol, hasDense := false, false, false
	for _, f := range fields {
		switch f {
		case "row":
			hasRow = true
		case "column":
			hasCol = true
		case "dense":
			hasDense = true
		default:
			return AutoFlowRow, fmt.Errorf("unknown grid-auto-flow token %q in %q", f, s)
		}
	}
	if (hasRow && hasCol) || len(fields) == 0 || len(fields) > 2 {
		return AutoFlowRow, fmt.Errorf("invalid grid-auto-flow %q", s)
	}
	switch {
	case hasCol && hasDense:
		return AutoFlowColumnDense, nil
	case hasCol:
		return AutoFlowColumn, nil
	case hasDense:
		return AutoFlowRowDense, nil
	default:
		return AutoFlowRow, nil
	}
}

func ParseContentAlignment(s string) (ContentAlignment, error) {
	switch strings.TrimSpace(s) {
	case "normal":
		return AlignContentNormal, nil
	case "start", "left":
		return AlignContentStart, nil
	case "end", "right":
		return AlignContentEnd, nil
	case "flex-start":
		return AlignContentFlexStart, nil
	case "flex-end":
		return AlignContentFlexEnd, nil
	case "center":
		return AlignContentCenter, nil
	case "stretch":
		return AlignContentStretch, nil
	case "space-between":
		return AlignContentSpaceBetween, nil
	case "space-around":
		return AlignContentSpaceAround, nil
	case "space-evenly":
		return AlignContentSpaceEvenly, nil
	default:
		return AlignContentNormal, fmt.Errorf("unknown content alignment %q", s)
	}
}

func ParseItemAlignment(s string) (ItemAlignment, error) {
	switch strings.TrimSpace(s) {
	case "auto", "normal":
		return AlignItemAuto, nil
	case "start", "self-start", "left":
		return AlignItemStart, nil
	case "end", "self-end", "right":
		return AlignItemEnd, nil
	case "flex-start":
		return AlignItemFlexStart, nil
	case "flex-end":
		return AlignItemFlexEnd, nil
	case "center":
		return AlignItemCenter, nil
	case "stretch":
		return AlignItemStretch, nil
	case "baseline", "first baseline":
		return AlignItemBaseline, nil
	default:
		return AlignItemAuto, fmt.Errorf("unknown item alignment %q", s)
	}
}
