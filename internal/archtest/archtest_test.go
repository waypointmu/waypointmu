// SPDX-License-Identifier: GPL-3.0-or-later

// Package archtest enforces docs/STRUCTURE.md: dependencies point down.
// Engine packages never import a language binding (lang/...) or a front end (front/...),
// and no language binding imports another. app/ is the application layer of the graphical clients:
// it sits on top of all of them, and none of them imports it.
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const mod = "github.com/waypointmu/waypointmu/"

// crossBindingTests are the Lua binding's tests that drive the JavaScript binding too.
var crossBindingTests = map[string]bool{
	"lang/lua/abi_parity_test.go":    true,
	"lang/lua/contract_rigs_test.go": true,
	"lang/lua/contract_test.go":      true,
	"lang/lua/gfx_parity_test.go":    true,
	"lang/lua/json_test.go":          true,
	"lang/lua/parity_guard_test.go":  true,
	"lang/lua/slot_parity_test.go":   true,
}

func TestImportDirections(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		// Hidden directories (.git, .claude worktrees) and testdata hold no engine packages.
		if err == nil && d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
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
				// the tests that have to run both bindings side by side, to prove they behave the same
				if crossBindingTests[filepath.ToSlash(rel)] && dep == "lang/js" {
					continue
				}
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
	case pkg == "app", strings.HasPrefix(pkg, "app/"):
		return "app"
	case strings.HasPrefix(pkg, "internal/"), strings.HasPrefix(pkg, "cmd/"), pkg == ".", pkg == "headless", pkg == "clirun":
		// (clirun is the shell entry point the terminal client calls: it assembles a host)
		return "top"
	}
	return "engine"
}

// binding is a language binding's root: lang/lua for lang/lua/mudlet (a layer of the Lua binding
// may import the binding itself, never another language).
func binding(pkg string) string {
	parts := strings.SplitN(pkg, "/", 3)
	if len(parts) >= 2 {
		return parts[0] + "/" + parts[1]
	}
	return pkg
}

func violation(pkg, dep string) string {
	from, to := layer(pkg), layer(dep)
	switch {
	case to == "app" && (from == "engine" || from == "lang" || from == "front"):
		return "the application layer is above the engine, the language bindings and the front ends"
	case from == "engine" && (to == "lang" || to == "front"):
		return "engine packages must not import language bindings or front ends"
	case from == "lang" && to == "lang" && binding(dep) != binding(pkg):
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
		{"lang/lua/mudlet", "lang/lua", false}, {"lang/lua/mudlet", "lang/js", true},
		{"front/tui", "ui", false}, {"session", "app/engine", true}, {"lang/js", "app/config", true}, {"app/engine", "lang/js", false}, {"front/gui", "lang/js", true}, {"core", "event", false},
	} {
		if got := violation(c.pkg, c.dep) != ""; got != c.bad {
			t.Errorf("violation(%q,%q)=%v want %v", c.pkg, c.dep, got, c.bad)
		}
	}
}
