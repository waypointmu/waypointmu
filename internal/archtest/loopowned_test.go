// SPDX-License-Identifier: GPL-3.0-or-later

package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// Rule 1 of docs/design/02-concurrency.md: loop-owned packages do no network I/O and read time
// only through core.Clock.
var forbiddenImports = map[string]bool{"net": true, "net/http": true, "os/exec": true}

func loopOwned(pkg string) bool {
	switch pkg {
	case "trigger", "line", "gmcp", "event", "ui", "timer":
		return true
	}
	return strings.HasPrefix(pkg, "lang/")
}

// fileViolations reports rule-1 breaks in one parsed non-test file.
func fileViolations(f *ast.File) []string {
	var out []string
	timeName := ""
	for _, imp := range f.Imports {
		p := strings.Trim(imp.Path.Value, `"`)
		if forbiddenImports[p] {
			out = append(out, "imports "+p)
		}
		if p == "time" {
			timeName = "time"
			if imp.Name != nil {
				timeName = imp.Name.Name
			}
		}
	}
	if timeName != "" && timeName != "_" {
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Now" {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == timeName {
					out = append(out, "uses time.Now (use core.Clock)")
				}
			}
			return true
		})
	}
	return out
}

func TestLoopOwnedPackages(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if !loopOwned(filepath.ToSlash(filepath.Dir(rel))) {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, v := range fileViolations(f) {
			t.Errorf("%s %s: loop-owned packages must not", rel, v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLoopOwnedRules(t *testing.T) {
	cases := []struct {
		name, src string
		bad       int
	}{
		{"clean", "package p\nimport \"strings\"\nvar _ = strings.ToUpper", 0},
		{"net", "package p\nimport \"net\"\nvar _ net.Conn", 1},
		{"net/http and os/exec", "package p\nimport (\"net/http\"; \"os/exec\")\nvar _ = http.Get\nvar _ = exec.Command", 2},
		{"time.Now", "package p\nimport \"time\"\nvar _ = time.Now()", 1},
		{"renamed time", "package p\nimport tm \"time\"\nvar _ = tm.Now()", 1},
		{"time without Now", "package p\nimport \"time\"\nvar _ = time.Second", 0},
		{"a local Now is fine", "package p\ntype c struct{}\nfunc (c) Now() int { return 0 }\nvar _ = c{}.Now()", 0},
	}
	for _, c := range cases {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", c.src, 0)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := len(fileViolations(f)); got != c.bad {
			t.Errorf("%s: %d violations, want %d (%v)", c.name, got, c.bad, fileViolations(f))
		}
	}
	for pkg, want := range map[string]bool{"trigger": true, "lang/tf": true, "lang/tf/tflib": true, "core": false, "net": false, "session": false} {
		if loopOwned(pkg) != want {
			t.Errorf("loopOwned(%q) = %v", pkg, !want)
		}
	}
}
