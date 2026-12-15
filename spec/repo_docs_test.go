// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// TinyGo's wasm and wasip1 test runners do not mount the repository directory.
//go:build !(tinygo && (js || wasip1))

package spec_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"nimbleterminal.dev/ntlayout/spec"
)

func TestSpecMarkdownExamplesValidateAndRoundTrip(t *testing.T) {
	mdBytes, err := os.ReadFile("../SPEC.md")
	if err != nil {
		t.Fatalf("ReadFile(../SPEC.md): %v", err)
	}
	lines := strings.Split(string(mdBytes), "\n")
	var blocks []string
	var cur []string
	inJSON := false
	for _, ln := range lines {
		if strings.HasPrefix(ln, "```json") {
			inJSON = true
			cur = nil
			continue
		}
		if inJSON && strings.HasPrefix(ln, "```") {
			inJSON = false
			block := strings.Join(cur, "\n")
			if strings.Contains(block, `"ntlayout"`) {
				blocks = append(blocks, block)
			}
			continue
		}
		if inJSON {
			cur = append(cur, ln)
		}
	}
	if len(blocks) < 2 {
		t.Fatalf("expected at least 2 full ntlayout JSON examples in SPEC.md, got %d", len(blocks))
	}

	for i, blk := range blocks {
		tree1, root1, slots1, err := spec.LoadTreeJSON([]byte(blk))
		if err != nil {
			t.Fatalf("SPEC.md example #%d LoadTreeJSON failed: %v", i, err)
		}
		if len(slots1) == 0 {
			t.Fatalf("SPEC.md example #%d produced 0 slots", i)
		}

		canon1, err := spec.MarshalTreeJSON(tree1, root1)
		if err != nil {
			t.Fatalf("SPEC.md example #%d MarshalTreeJSON failed: %v", i, err)
		}

		tree2, root2, _, err := spec.LoadTreeJSON(canon1)
		if err != nil {
			t.Fatalf("SPEC.md example #%d reload canonical JSON failed: %v\ncanonical:\n%s", i, err, canon1)
		}
		canon2, err := spec.MarshalTreeJSON(tree2, root2)
		if err != nil {
			t.Fatalf("SPEC.md example #%d second MarshalTreeJSON failed: %v", i, err)
		}
		if !bytes.Equal(canon1, canon2) {
			t.Fatalf("SPEC.md example #%d canonical round-trip mismatch:\n--- canon1 ---\n%s\n--- canon2 ---\n%s", i, canon1, canon2)
		}
	}
}
