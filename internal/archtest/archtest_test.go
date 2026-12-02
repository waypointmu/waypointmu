// SPDX-License-Identifier: GPL-3.0-or-later

// Package archtest enforces docs/STRUCTURE.md: dependencies point down.
// Engine packages never import a language binding (lang/...) or a front end (front/...),
// and no language binding imports another.
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const mod = "github.com/itsnotyoutoday/waypointmu/"

func TestImportDirections(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		pkg := filepath.ToSlash(filepath.Dir(rel))
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(p, mod) {
				continue
			}
			dep := strings.TrimPrefix(p, mod)
			if msg := violation(pkg, dep); msg != "" {
				t.Errorf("%s imports %s: %s", rel, dep, msg)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func layer(pkg string) string {
	switch {
	case strings.HasPrefix(pkg, "lang/"):
		return "lang"
	case strings.HasPrefix(pkg, "front/"):
		return "front"
	case strings.HasPrefix(pkg, "internal/"), strings.HasPrefix(pkg, "cmd/"), pkg == ".":
		return "top"
	}
	return "engine"
}

func violation(pkg, dep string) string {
	from, to := layer(pkg), layer(dep)
	switch {
	case from == "engine" && (to == "lang" || to == "front"):
		return "engine packages must not import language bindings or front ends"
	case from == "lang" && to == "lang" && dep != pkg:
		return "language bindings must not import each other"
	case from == "lang" && to == "front", from == "front" && to == "lang":
		return "language bindings and front ends must not import each other"
	}
	return ""
}

func TestViolationRules(t *testing.T) {
	for _, c := range []struct {
		pkg, dep string
		bad      bool
	}{
		{"session", "lang/tf", true}, {"lang/tf", "session", false}, {"lang/lua", "lang/js", true},
		{"front/tui", "ui", false}, {"front/gui", "lang/js", true}, {"core", "event", false},
	} {
		if got := violation(c.pkg, c.dep) != ""; got != c.bad {
			t.Errorf("violation(%q,%q)=%v want %v", c.pkg, c.dep, got, c.bad)
		}
	}
}
