// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"strings"
	"testing"
)

// The table is the only source of documentary text: the reference, the d.ts and the Lua
// annotations are generated from it. This guard fails for an entry that would leave a hole in
// them.

func TestEveryEntryHasDocText(t *testing.T) {
	for _, e := range Table() {
		if strings.TrimSpace(e.Doc) == "" {
			t.Errorf("%s: no doc text (Entry.Doc, or a row in docs_rows.go)", e.Path)
		}
		if strings.TrimSpace(e.PermDoc) == "" {
			t.Errorf("%s: no permission line (Entry.PermDoc)", e.Path)
		}
	}
}

func TestEveryParameterIsDocumented(t *testing.T) {
	for _, e := range Table() {
		for _, p := range e.Params {
			if strings.TrimSpace(p.Doc) == "" {
				t.Errorf("%s: parameter %s has no text (Param.Doc, an override in paramdocs.go or the glossary)", e.Path, p.Name)
			}
		}
	}
}

// Where the two languages' forms differ, the entry says how.
func TestDifferingFormsHaveLanguageNotes(t *testing.T) {
	differ := map[string]string{}
	for _, e := range Table() {
		if e.NoLua != "" || e.ClientOnly {
			continue
		}
		if e.LuaPath != "" && e.LuaPath != e.Path {
			differ[e.Path] = "Lua spells it " + e.LuaPath
		}
		if f := strings.TrimPrefix(e.Forms["lua"], "wpmu."); f != "" {
			if i := strings.Index(f, "("); i >= 0 {
				f = f[:i]
			}
			if f != e.Path {
				differ[e.Path] = "Lua spells it " + f
			}
		}
	}
	for _, n := range ScenarioContracts() {
		for _, c := range Scenarios(n) {
			for _, s := range c.Steps {
				if s.Call != "" && s.Lua != nil && (s.Lua.Call != "" || s.Lua.Args != nil || s.Lua.Expect != nil) {
					differ[s.Call] = "a contract scenario (" + n + "/" + c.Name + ") gives Lua its own form"
				}
			}
		}
	}
	for p, why := range differ {
		e, ok := Lookup(p)
		if !ok {
			continue
		}
		if len(e.Notes) == 0 || strings.TrimSpace(e.Notes["lua"]) == "" {
			t.Errorf("%s: the forms differ (%s) and the entry has no Notes[\"lua\"]", p, why)
		}
	}
}

func TestFormNotesNameEntries(t *testing.T) {
	for p, n := range formNotes {
		if _, ok := Lookup(p); !ok {
			t.Errorf("formNotes has %q, which is not in the table", p)
		}
		for lang, text := range n {
			if lang != "js" && lang != "lua" || strings.TrimSpace(text) == "" {
				t.Errorf("formNotes[%q][%q] is not a language note", p, lang)
			}
		}
	}
	for p := range rowDocs {
		e, ok := Lookup(p)
		if !ok {
			t.Errorf("rowDocs has %q, which is not in the table", p)
		} else if e.Handler != nil || e.AsyncHandler != nil {
			t.Errorf("rowDocs has %q, which is a handler now: its Entry carries Doc and PermDoc itself; delete the row from docs_rows.go", p)
		}
	}
}
