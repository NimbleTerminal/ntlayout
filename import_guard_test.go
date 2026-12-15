// Copyright (c) 2026 Neomantra Corp. All rights reserved.
// SPDX-License-Identifier: MIT

// TinyGo's wasm and wasip1 test runners do not mount the repository directory.
//go:build !(tinygo && (js || wasip1))

package ntlayout

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestCoreImportBoundaries enforces that nimbleterminal.dev/ntlayout and its
// zero-dependency packages (., ./internal/..., ./round, ./spatial):
//  1. Import ONLY Go standard library packages and internal ntlayout packages.
//  2. Never import host I/O, networking, process, plugin, or unsafe packages
//     in non-test files (so the core stays pure, deterministic, and js/wasm-clean).
//  3. Carry the Neomantra copyright and MIT SPDX header on every Go source file
//     across the entire repository.
func TestCoreImportBoundaries(t *testing.T) {
	forbiddenStdlib := []string{
		"net",
		"net/http",
		"os",
		"os/exec",
		"plugin",
		"syscall",
		"time/tzdata",
		"unsafe",
	}

	checkedFiles := 0
	fset := token.NewFileSet()

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			base := d.Name()
			if strings.HasPrefix(base, ".") || base == "tools" || base == "examples" || base == "fixtures" {
				if path != "." {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		checkedFiles++

		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", path, err)
		}
		text := string(src)
		if !strings.Contains(text, "Copyright (c) 2026 Neomantra Corp. All rights reserved.") {
			t.Errorf("%s is missing Neomantra copyright header", path)
		}
		if !strings.Contains(text, "SPDX-License-Identifier: MIT") {
			t.Errorf("%s is missing MIT SPDX license header", path)
		}

		if strings.HasSuffix(path, "_test.go") {
			return nil
		}

		dir := filepath.ToSlash(filepath.Dir(path))
		isZeroDepPkg := dir == "." ||
			strings.HasPrefix(dir, "internal/") || dir == "internal" ||
			dir == "round" ||
			dir == "spatial"
		if !isZeroDepPkg {
			return nil
		}

		fileAST, err := parser.ParseFile(fset, path, src, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", path, err)
		}
		for _, imp := range fileAST.Imports {
			pkg, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("%s: unquote import %s: %v", path, imp.Path.Value, err)
			}
			if pkg == "nimbleterminal.dev/ntlayout" || strings.HasPrefix(pkg, "nimbleterminal.dev/ntlayout/internal/") {
				continue
			}
			firstSeg, _, _ := strings.Cut(pkg, "/")
			if strings.Contains(firstSeg, ".") {
				t.Errorf("%s imports third-party package %q; zero-dep package %q must be stdlib-only", path, pkg, dir)
			}
			if slices.Contains(forbiddenStdlib, pkg) {
				t.Errorf("%s imports forbidden host/system package %q", path, pkg)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir: %v", err)
	}
	if checkedFiles == 0 {
		t.Fatal("expected Go source files in ntlayout")
	}
}
