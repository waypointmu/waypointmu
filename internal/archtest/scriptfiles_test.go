// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// What a script can reach must open files through app/fsview (phones) or vfs, so the packages
// that run scripts may not open host files themselves. Every function that does is listed here
// with why that is safe; a new one fails this test until it goes through the view or is added
// with its reason (waypointmu-mobile docs/SCRIPT-FILES.md).
var opensFiles = func() map[string]string {
	m := map[string]string{}
	for why, keys := range map[string][]string{
		"the door: Options.Files is asked first":                                                         {"app/engine/files.go:openNamed", "app/engine/files.go:readNamed", "app/engine/files.go:readScript", "app/engine/files.go:statNamed", "app/engine/files.go:writeNamed"},
		"lists the engine's own script folder":                                                           {"app/engine/scripts.go:ListScripts"},
		"wpmu.dialog: only with Options.Dialogs, which a phone does not set":                             {"lang/js/api_dialog.go:dialogSaveFile", "lang/js/api_dialog.go:dialogWriteFile", "lang/js/api_dialog.go:load", "lang/js/api_dialog.go:readText", "lang/js/api_dialog.go:startDir", "lang/js/api_dialog.go:walkFolder", "lang/js/api_dialog.go:writeAtomic"},
		"wpmu.exec: a phone has no list of programs, so it is refused first":                             {"lang/js/api_exec.go:execAllow", "lang/js/api_exec.go:execRun"},
		"the engine's compile cache, named by hash":                                                      {"lang/js/cache.go:Evict", "lang/js/cache.go:Get", "lang/js/cache.go:Put", "lang/js/cache.go:Touch", "lang/js/codestore.go:Get", "lang/js/codestore.go:Prune", "lang/js/codestore.go:Put"},
		"a package's own storage, named by its id":                                                       {"lang/js/stores.go:Open", "lang/js/stores.go:Remove", "lang/js/stores.go:RenameWorld"},
		"an installed package's files, from its record":                                                  {"lang/js/target.go:LoadWPK", "lang/js/target.go:ReadPackageWithLibraries"},
		"Mudlet's library and layout files, at the engine's own paths":                                   {"lang/lua/mudlet/layer.go:CheckDir", "lang/lua/mudlet/layout.go:loadLayout", "lang/lua/mudlet/layout.go:saveLayout", "lang/lua/mudlet/modules.go:runLibrary"},
		"startup: engine paths and the player's start mode, never a script's name":                       {"lang/tf/boot/commands.go:migrate", "lang/tf/boot/mode.go:Entry", "lang/tf/boot/mode.go:EntryFile", "lang/tf/boot/mode.go:readable"},
		"writes the library the program carries into the engine's data folder":                           {"tfe/gtflib/gtflib.go:Install", "tfe/gtflib/gtflib.go:write"},
		"only where no view was given (New without WithFS): the disk is the view":                        {"tfe/interp.go:LoadProgramFile", "tfe/interp.go:readFile"},
		"/sh and /quote !: the interpreter's lanes and the application's Policy are asked first":         {"tfe/shell_other.go:shellCommand", "tfe/shell_windows.go:shellCommand"},
		"only looks; the file is then loaded through the interpreter's view":                             {"lang/tf/pkgrun.go:LoadTF", "lang/tf/worlds.go:SaveFile"},
		"a picture of the world's own Mudlet folder or a linked package, checked with symlinks resolved": {"app/engine/mudlet.go:MudletFile", "app/engine/mudlet.go:inLinkedPackage"},
		"panel layouts in the engine's folder, under cleaned names":                                      {"app/engine/panels.go:LoadLayout", "app/engine/panels.go:SaveLayout"},
	} {
		for _, k := range keys {
			m[k] = why
		}
	}
	return m
}()

var fileFuncs = map[string]map[string]bool{
	"os": set("Open", "OpenFile", "Create", "ReadFile", "WriteFile", "ReadDir", "Remove", "RemoveAll", "Rename", "Mkdir",
		"MkdirAll", "Stat", "Lstat", "Chdir", "DirFS", "CreateTemp", "MkdirTemp", "Truncate", "Link", "Symlink",
		"Readlink", "Chmod", "Chtimes", "OpenRoot", "OpenInRoot", "StartProcess"),
	"filepath": set("Walk", "WalkDir", "Glob"),
	"exec":     set("Command", "CommandContext", "LookPath"),
	"ioutil":   set("ReadFile", "WriteFile", "ReadDir", "TempFile", "TempDir"),
}

func set(n ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range n {
		m[s] = true
	}
	return m
}

func TestScriptRuntimesOpenNoFiles(t *testing.T) {
	root := filepath.Join("..", "..")
	var files []string
	for _, dir := range []string{"lang", "abi", "tfe"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		})
	}
	// the engine's side of script loading
	for _, f := range []string{"files.go", "scripts.go", "help.go", "mudlet.go", "panels.go", "userwidgets.go"} {
		files = append(files, filepath.Join(root, "app", "engine", f))
	}
	found := map[string]bool{}
	fset := token.NewFileSet()
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, p)
		for _, d := range f.Decls {
			name := "(package)"
			if fn, ok := d.(*ast.FuncDecl); ok {
				name = fn.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := s.X.(*ast.Ident); ok && fileFuncs[x.Name][s.Sel.Name] {
					found[filepath.ToSlash(rel)+":"+name] = true
				}
				return true
			})
		}
	}
	var bad []string
	for k := range found {
		if opensFiles[k] == "" {
			bad = append(bad, k)
		}
	}
	sort.Strings(bad)
	for _, k := range bad {
		t.Errorf("%s opens host files itself: go through app/fsview, or list it with its reason", k)
	}
	for k := range opensFiles {
		if !found[k] {
			t.Errorf("%s is listed but opens no file: remove it", k)
		}
	}
}
