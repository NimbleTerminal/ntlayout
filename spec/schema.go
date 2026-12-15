// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"nimbleterminal.dev/ntlayout"
)

// validateRawSchema validates a decoded JSON/YAML value tree against every
// structural, type, enum, numeric-range, and pattern rule of
// ntlayout.schema.json without reflection-heavy runtime schema compilation or
// regexp engines, keeping standard Go and TinyGo WebAssembly builds identical.
func validateRawSchema(raw any) error {
	rootMap, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("ntlayout/spec: schema validation failed: root must be an object, got %T", raw)
	}
	for _, k := range sortedMapKeys(rootMap) {
		switch k {
		case "$schema", "ntlayout", "id", "vars", "root":
		default:
			return fmt.Errorf("ntlayout/spec: schema validation failed: additional property %q not allowed at root", k)
		}
	}
	verVal, hasVer := rootMap["ntlayout"]
	if !hasVer {
		return errors.New("ntlayout/spec: schema validation failed: missing required property \"ntlayout\"")
	}
	verStr, ok := verVal.(string)
	if !ok || verStr != SchemaVersion {
		return fmt.Errorf("ntlayout/spec: schema validation failed: \"ntlayout\" must be %q", SchemaVersion)
	}
	rootVal, hasRoot := rootMap["root"]
	if !hasRoot {
		return errors.New("ntlayout/spec: schema validation failed: missing required property \"root\"")
	}
	if schemaVal, ok := rootMap["$schema"]; ok {
		if _, isStr := schemaVal.(string); !isStr {
			return errors.New("ntlayout/spec: schema validation failed: \"$schema\" must be a string")
		}
	}
	if idVal, ok := rootMap["id"]; ok {
		idStr, isStr := idVal.(string)
		if !isStr || !isSchemaIdent(idStr) {
			return errors.New("ntlayout/spec: schema validation failed: \"id\" must match ident pattern")
		}
	}
	if varsVal, ok := rootMap["vars"]; ok {
		varsMap, isObj := varsVal.(map[string]any)
		if !isObj {
			return errors.New("ntlayout/spec: schema validation failed: \"vars\" must be an object")
		}
		for _, k := range sortedMapKeys(varsMap) {
			if !ntlayout.IsVarName(k) {
				return fmt.Errorf("ntlayout/spec: schema validation failed: vars key %q must match $<ident>", k)
			}
			vs, isStr := varsMap[k].(string)
			if !isStr || len(vs) == 0 {
				return fmt.Errorf("ntlayout/spec: schema validation failed: vars[%q] must be a non-empty string", k)
			}
		}
	}
	return validateSchemaNode(rootVal, "root")
}

func validateSchemaNode(val any, path string) error {
	m, ok := val.(map[string]any)
	if !ok {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s must be an object", path)
	}
	hasNonEmptySlot := false
	hasNonEmptyChildren := false

	for _, k := range sortedMapKeys(m) {
		v := m[k]
		switch k {
		case "id":
			s, isStr := v.(string)
			if !isStr || !isSchemaIdent(s) {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.id must match ident pattern", path)
			}
		case "slot":
			s, isStr := v.(string)
			if !isStr || !isSchemaSlotName(s) {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.slot must match slotName pattern", path)
			}
			hasNonEmptySlot = len(s) > 0
		case "breakpoints":
			arr, isArr := v.([]any)
			if !isArr {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.breakpoints must be an array", path)
			}
			for i, item := range arr {
				if err := validateSchemaBreakpoint(item, fmt.Sprintf("%s.breakpoints[%d]", path, i)); err != nil {
					return err
				}
			}
		case "children":
			arr, isArr := v.([]any)
			if !isArr {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.children must be an array", path)
			}
			hasNonEmptyChildren = len(arr) > 0
			for i, item := range arr {
				if err := validateSchemaNode(item, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
					return err
				}
			}
		default:
			if err := validateSchemaStyleProp(k, v, path); err != nil {
				return err
			}
		}
	}
	if hasNonEmptySlot && hasNonEmptyChildren {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s cannot set both \"slot\" and non-empty \"children\"", path)
	}
	return nil
}

func validateSchemaBreakpoint(val any, path string) error {
	m, ok := val.(map[string]any)
	if !ok {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s must be an object", path)
	}
	whenVal, hasWhen := m["when"]
	if !hasWhen {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s missing required property \"when\"", path)
	}
	if err := validateSchemaWhen(whenVal, path+".when"); err != nil {
		return err
	}
	for _, k := range sortedMapKeys(m) {
		if k == "when" {
			continue
		}
		if err := validateSchemaStyleProp(k, m[k], path); err != nil {
			return err
		}
	}
	return nil
}

func validateSchemaWhen(val any, path string) error {
	m, ok := val.(map[string]any)
	if !ok {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s must be an object", path)
	}
	if len(m) == 0 {
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s must declare at least one predicate", path)
	}
	for _, k := range sortedMapKeys(m) {
		switch k {
		case "min-width", "max-width", "min-height", "max-height":
			if !isSchemaNonNegLength(m[k]) {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s must be a non-negative length", path, k)
			}
		default:
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s has unsupported property %q", path, k)
		}
	}
	return nil
}

func validateSchemaStyleProp(k string, v any, path string) error {
	switch k {
	case "display":
		if !isSchemaEnum(v, "grid", "flex", "block", "none", "volumetric") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.display invalid", path)
		}
	case "direction":
		if !isSchemaEnum(v, "inherit", "ltr", "rtl") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.direction invalid", path)
		}
	case "box-sizing":
		if !isSchemaEnum(v, "border-box", "content-box") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.box-sizing invalid", path)
		}
	case "position":
		if !isSchemaEnum(v, "relative", "absolute") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.position invalid", path)
		}
	case "inset", "margin":
		if !isSchemaEdges(v, edgeKindDimension) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	case "padding":
		if !isSchemaEdges(v, edgeKindPadding) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.padding invalid", path)
		}
	case "border":
		if !isSchemaEdges(v, edgeKindBorder) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.border invalid", path)
		}
	case "width", "height", "min-width", "min-height":
		if !isSchemaDimension(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	case "max-width", "max-height":
		if !isSchemaMaxDimension(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	case "aspect-ratio":
		if !isSchemaAspectRatio(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.aspect-ratio invalid", path)
		}
	case "overflow":
		if !isSchemaOverflow(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.overflow invalid", path)
		}
	case "scrollbar-width":
		if !isSchemaNonNegLength(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.scrollbar-width invalid", path)
		}
	case "columns", "rows", "grid-template-columns", "grid-template-rows":
		if _, ok := v.(string); !ok {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s must be a string", path, k)
		}
	case "grid-template-areas":
		arr, ok := v.([]any)
		if !ok {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.grid-template-areas must be an array", path)
		}
		for i, item := range arr {
			s, isStr := item.(string)
			if !isStr || len(s) == 0 {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.grid-template-areas[%d] must be a non-empty string", path, i)
			}
		}
	case "auto-columns", "auto-rows", "grid-area", "grid-row", "grid-column":
		s, ok := v.(string)
		if !ok || len(s) == 0 {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s must be a non-empty string", path, k)
		}
	case "auto-flow":
		if !isSchemaEnum(v, "row", "column", "row dense", "column dense") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.auto-flow invalid", path)
		}
	case "gap":
		if f, ok := schemaNumber(v); ok {
			if f < 0 {
				return fmt.Errorf("ntlayout/spec: schema validation failed: %s.gap must be >= 0", path)
			}
		} else if s, isStr := v.(string); !isStr || len(s) == 0 {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.gap invalid", path)
		}
	case "row-gap", "column-gap":
		if !isSchemaNonNegLengthPercent(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	case "flex-direction":
		if !isSchemaEnum(v, "row", "column", "row-reverse", "column-reverse") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.flex-direction invalid", path)
		}
	case "flex-wrap":
		if !isSchemaEnum(v, "nowrap", "wrap", "wrap-reverse") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.flex-wrap invalid", path)
		}
	case "flex-grow", "flex-shrink":
		if f, ok := schemaNumber(v); !ok || f < 0 {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s must be a number >= 0", path, k)
		}
	case "flex-basis":
		if !isSchemaFlexBasis(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.flex-basis invalid", path)
		}
	case "order":
		if !isSchemaInteger(v) {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.order must be an integer", path)
		}
	case "justify-content", "align-content":
		if !isSchemaEnum(v, "normal", "start", "end", "flex-start", "flex-end", "center", "stretch", "space-between", "space-around", "space-evenly") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	case "justify-items", "align-items", "justify-self", "align-self":
		if !isSchemaEnum(v, "auto", "start", "end", "flex-start", "flex-end", "center", "stretch", "baseline") {
			return fmt.Errorf("ntlayout/spec: schema validation failed: %s.%s invalid", path, k)
		}
	default:
		return fmt.Errorf("ntlayout/spec: schema validation failed: %s has unknown property %q", path, k)
	}
	return nil
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func isSchemaIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

func isSchemaSlotName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '/' || c == ':' || c == '-') {
			return false
		}
	}
	return true
}

func isSchemaEnum(v any, allowed ...string) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	for _, a := range allowed {
		if s == a {
			return true
		}
	}
	return false
}

func schemaNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(n), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case float32:
		f := float64(n)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func isSchemaInteger(v any) bool {
	switch n := v.(type) {
	case json.Number:
		if _, err := strconv.ParseInt(string(n), 10, 64); err == nil {
			return true
		}
		f, err := strconv.ParseFloat(string(n), 64)
		return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f
	case int, int64:
		return true
	case float64:
		return !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n
	case float32:
		f := float64(n)
		return !math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f
	default:
		return false
	}
}

// matchSchemaDecimalToken matches (\d+(\.\d+)?|\.\d+) at the start of s and
// returns the remaining suffix (the unit, if any) and true on match.
func matchSchemaDecimalPrefix(s string, allowNeg bool) (string, bool) {
	if s == "" {
		return "", false
	}
	switch s[0] {
	case '+':
		s = s[1:]
	case '-':
		if !allowNeg {
			return "", false
		}
		s = s[1:]
	}
	if s == "" {
		return "", false
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	hasIntDigits := i > 0
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == fracStart {
			return "", false
		}
	} else if !hasIntDigits {
		return "", false
	}
	return s[i:], true
}

func isSchemaUnitToken(s string, allowNeg, allowPercent bool, keywords ...string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	for _, kw := range keywords {
		if t == kw {
			return true
		}
	}
	if ntlayout.IsVarName(t) {
		return true
	}
	unit, ok := matchSchemaDecimalPrefix(t, allowNeg)
	if !ok {
		return false
	}
	switch unit {
	case "", "ch", "row", "px", "m":
		return true
	case "%":
		return allowPercent
	default:
		return false
	}
}

func isSchemaNonNegLength(v any) bool {
	if f, ok := schemaNumber(v); ok {
		return f >= 0
	}
	s, ok := v.(string)
	return ok && isSchemaUnitToken(s, false, false)
}

func isSchemaNonNegLengthPercent(v any) bool {
	if f, ok := schemaNumber(v); ok {
		return f >= 0
	}
	s, ok := v.(string)
	return ok && isSchemaUnitToken(s, false, true)
}

func isSchemaDimension(v any) bool {
	if _, ok := schemaNumber(v); ok {
		return true
	}
	s, ok := v.(string)
	return ok && isSchemaUnitToken(s, true, true, "auto")
}

func isSchemaMaxDimension(v any) bool {
	if f, ok := schemaNumber(v); ok {
		return f >= 0
	}
	s, ok := v.(string)
	return ok && isSchemaUnitToken(s, false, true, "auto", "none")
}

func isSchemaFlexBasis(v any) bool {
	if f, ok := schemaNumber(v); ok {
		return f >= 0
	}
	s, ok := v.(string)
	return ok && isSchemaUnitToken(s, false, true, "auto", "content")
}

func isSchemaAspectRatio(v any) bool {
	if f, ok := schemaNumber(v); ok {
		return f > 0
	}
	s, ok := v.(string)
	if !ok {
		return false
	}
	t := strings.TrimSpace(s)
	rest, ok := matchSchemaDecimalPrefix(t, false)
	if !ok {
		return false
	}
	rest = strings.TrimLeft(rest, " \t\n\r")
	if rest == "" {
		return true
	}
	if rest[0] != '/' {
		return false
	}
	rest = strings.TrimSpace(rest[1:])
	tail, ok := matchSchemaDecimalPrefix(rest, false)
	return ok && tail == ""
}

type schemaEdgeKind uint8

const (
	edgeKindDimension schemaEdgeKind = iota
	edgeKindPadding
	edgeKindBorder
)

func isSchemaEdges(v any, kind schemaEdgeKind) bool {
	if f, ok := schemaNumber(v); ok {
		return kind == edgeKindDimension || f >= 0
	}
	if s, ok := v.(string); ok {
		return len(s) >= 1
	}
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, sideVal := range m {
		switch k {
		case "top", "right", "bottom", "left":
			var valid bool
			switch kind {
			case edgeKindDimension:
				valid = isSchemaDimension(sideVal)
			case edgeKindPadding:
				valid = isSchemaNonNegLengthPercent(sideVal)
			case edgeKindBorder:
				valid = isSchemaNonNegLength(sideVal)
			}
			if !valid {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isSchemaOverflow(v any) bool {
	if isSchemaEnum(v, "visible", "clip", "scroll") {
		return true
	}
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for k, val := range m {
		switch k {
		case "x", "y":
			if !isSchemaEnum(val, "visible", "clip", "scroll") {
				return false
			}
		default:
			return false
		}
	}
	return true
}
