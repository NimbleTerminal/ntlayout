// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// TinyGo's wasm and wasip1 test runners do not mount the repository directory.
//go:build !(tinygo && (js || wasip1))

package ntlayout

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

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
