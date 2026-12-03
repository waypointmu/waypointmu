// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

// ItemTreeHost is the optional part of the Host behind wpmu.items: a world's persistent item
// tree (pkg/itemtree), the player's own triggers, aliases, timers, keys, buttons and scripts and
// the ones each package brought. A host without it (or with no tree for the world) gives scripts
// a wpmu.items whose calls answer nil and "no item tree in this world".
type ItemTreeHost interface {
	ItemTree(world string) *itemtree.Tree
}

const noItemTree = "no item tree in this world"

// itemOwner is who an item a script makes belongs to: a package's code makes the package's
// items, anyone else's the player's (profile) items.
func itemOwner(owner string) string {
	if strings.HasPrefix(owner, "pkg:") {
		return owner
	}
	return itemtree.OwnerProfile
}

// mayChange: a package changes only its own items; the player's scripts change any.
func mayChange(owner string, it *itemtree.Item) bool {
	return !strings.HasPrefix(owner, "pkg:") || it.Owner == owner
}

func patternType(s string) int {
	switch s {
	case "regex":
		return itemtree.PatRegex
	case "begin":
		return itemtree.PatBegin
	case "exact":
		return itemtree.PatExact
	case "lua":
		return itemtree.PatLua
	case "spacer":
		return itemtree.PatLineSpacer
	case "colour", "color":
		return itemtree.PatColor
	case "prompt":
		return itemtree.PatPrompt
	}
	return itemtree.PatSubstring
}

var patternNames = map[int]string{itemtree.PatSubstring: "substring", itemtree.PatRegex: "regex", itemtree.PatBegin: "begin",
	itemtree.PatExact: "exact", itemtree.PatLua: "lua", itemtree.PatLineSpacer: "spacer", itemtree.PatColor: "colour", itemtree.PatPrompt: "prompt"}

func itemTable(L *glua.LState, it *itemtree.Item) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("id", glua.LNumber(it.ID))
	t.RawSetString("kind", glua.LString(it.Kind))
	t.RawSetString("name", glua.LString(it.Name))
	t.RawSetString("owner", glua.LString(it.Owner))
	t.RawSetString("active", glua.LBool(it.Active))
	t.RawSetString("folder", glua.LBool(it.Folder))
	t.RawSetString("script", glua.LString(it.Script))
	t.RawSetString("command", glua.LString(it.Command))
	if it.Parent != nil {
		t.RawSetString("parent", glua.LNumber(it.Parent.ID))
	}
	switch it.Kind {
	case itemtree.KindTrigger:
		ps := L.NewTable()
		for _, p := range it.Patterns {
			e := L.NewTable()
			e.RawSetString("type", glua.LString(patternNames[p.Type]))
			e.RawSetString("text", glua.LString(p.Text))
			ps.Append(e)
		}
		t.RawSetString("patterns", ps)
	case itemtree.KindAlias:
		t.RawSetString("regex", glua.LString(it.Regex))
	case itemtree.KindTimer:
		t.RawSetString("interval", glua.LNumber(it.Interval.Seconds()))
		t.RawSetString("offset", glua.LBool(it.Offset))
	case itemtree.KindKey:
		t.RawSetString("key", glua.LNumber(it.KeyCode))
		t.RawSetString("mods", glua.LNumber(it.KeyMods))
	}
	kids := L.NewTable()
	for _, c := range it.Children {
		kids.Append(glua.LNumber(c.ID))
	}
	t.RawSetString("children", kids)
	return t
}

// itemsTable is wpmu.items: the world's item tree.
//
//	wpmu.items.add(kind, {name=, parent=id, script=, command=, active=, folder=,
//	                      patterns={{type="regex", text=...}, ...}, regex=, interval=secs, key=, mods=}) -> id
//	wpmu.items.get(kind, id) -> table | nil, why
//	wpmu.items.find(kind, name[, exact=true[, caseSensitive=true]]) -> {ids}
//	wpmu.items.ancestors(kind, id) -> {item tables, nearest first}
//	wpmu.items.enable(kind, id, on) -> true | nil, why
//	wpmu.items.remove(kind, id) -> true | nil, why
func (r *Runtime) itemsTable(L *glua.LState) *glua.LTable {
	t := L.CreateTable(0, 6)
	fn := func(name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }
	tree := func() *itemtree.Tree {
		if h, ok := r.host.(ItemTreeHost); ok {
			return h.ItemTree(r.cur.world)
		}
		return nil
	}
	fail := func(L *glua.LState, why string) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(why))
		return 2
	}
	kindArg := func(L *glua.LState) string {
		k := L.CheckString(1)
		for _, x := range itemtree.Kinds {
			if x == k {
				return k
			}
		}
		L.ArgError(1, `"trigger", "timer", "alias", "button", "script" or "key" expected`)
		return ""
	}
	fn("add", func(L *glua.LState) int {
		kind := kindArg(L)
		spec := L.CheckTable(2)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		str := func(k string) string { return glua.LVAsString(spec.RawGetString(k)) }
		num := func(k string) float64 { n, _ := spec.RawGetString(k).(glua.LNumber); return float64(n) }
		it := &itemtree.Item{Kind: kind, Name: str("name"), Script: str("script"), Command: str("command"),
			Active: spec.RawGetString("active") != glua.LFalse, Folder: glua.LVAsBool(spec.RawGetString("folder")),
			Regex: str("regex"), Interval: time.Duration(num("interval") * float64(time.Second)),
			KeyCode: int(num("key")), KeyMods: int(num("mods")), Owner: itemOwner(r.cur.owner)}
		if ps, ok := spec.RawGetString("patterns").(*glua.LTable); ok {
			ps.ForEach(func(_, v glua.LValue) {
				switch p := v.(type) {
				case glua.LString:
					it.Patterns = append(it.Patterns, itemtree.Pattern{Type: itemtree.PatSubstring, Text: string(p)})
				case *glua.LTable:
					it.Patterns = append(it.Patterns, itemtree.Pattern{Type: patternType(glua.LVAsString(p.RawGetString("type"))),
						Text: glua.LVAsString(p.RawGetString("text"))})
				}
			})
		}
		var parent *itemtree.Item
		if n, ok := spec.RawGetString("parent").(glua.LNumber); ok {
			if parent = tr.Get(kind, int(n)); parent == nil {
				return fail(L, "no such parent")
			}
			if !mayChange(r.cur.owner, parent) {
				return fail(L, "a package may add items only to its own groups")
			}
		}
		tr.Add(parent, it)
		L.Push(glua.LNumber(it.ID))
		return 1
	})
	fn("get", func(L *glua.LState) int {
		kind := kindArg(L)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		it := tr.Get(kind, L.CheckInt(2))
		if it == nil {
			return fail(L, "no such item")
		}
		L.Push(itemTable(L, it))
		return 1
	})
	fn("find", func(L *glua.LState) int {
		kind := kindArg(L)
		name := L.CheckString(2)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		out := L.NewTable()
		for _, id := range tr.Find(kind, name, L.OptBool(3, true), L.OptBool(4, true)) {
			out.Append(glua.LNumber(id))
		}
		L.Push(out)
		return 1
	})
	fn("ancestors", func(L *glua.LState) int {
		kind := kindArg(L)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		it := tr.Get(kind, L.CheckInt(2))
		if it == nil {
			return fail(L, "no such item")
		}
		out := L.NewTable()
		for _, a := range it.Ancestors() {
			out.Append(itemTable(L, a))
		}
		L.Push(out)
		return 1
	})
	fn("enable", func(L *glua.LState) int {
		kind := kindArg(L)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		it := tr.Get(kind, L.CheckInt(2))
		if it == nil {
			return fail(L, "no such item")
		}
		if !mayChange(r.cur.owner, it) {
			return fail(L, "a package may change only its own items")
		}
		it.Active = L.OptBool(3, true)
		tr.Changed(it)
		L.Push(glua.LTrue)
		return 1
	})
	fn("remove", func(L *glua.LState) int {
		kind := kindArg(L)
		tr := tree()
		if tr == nil {
			return fail(L, noItemTree)
		}
		it := tr.Get(kind, L.CheckInt(2))
		if it == nil {
			return fail(L, "no such item")
		}
		if !mayChange(r.cur.owner, it) {
			return fail(L, "a package may remove only its own items")
		}
		tr.Remove(it)
		L.Push(glua.LTrue)
		return 1
	})
	return t
}
