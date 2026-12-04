// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/head"
)

// InputHost is the optional part of the Host behind wpmu.input: the world's input line in the
// front end (head.InputLine). A host without it (headless) gives scripts a wpmu.input whose calls
// answer nil and "no input line in this client".
type InputHost interface {
	InputLine() head.InputLine
}

// InputLine is the host's input line, nil when it has none (the Mudlet layer's command-line
// functions use it for the main command line).
func (r *Runtime) InputLine() head.InputLine {
	if ih, ok := r.host.(InputHost); ok {
		return ih.InputLine()
	}
	return nil
}

const noInputLine = "no input line in this client"

// inputTable is wpmu.input: the world's input line.
//
//	get()            the text ("" while the game asks for hidden input)
//	set(text)        replace it; clear() empties it; append(text) adds to its end
//	select()         select all of it
//	suggest(word) / unsuggest(word) / clearSuggestions()   extra Tab-completion words
//	block(word) / unblock(word) / clearBlocks()            words Tab completion never offers
//	completions()    {suggest = {...}, block = {...}}
//
// Each answers true (get: the text, completions: the table), or nil and why not.
func (r *Runtime) inputTable(L *glua.LState) *glua.LTable {
	t := L.CreateTable(0, 12)
	with := func(name string, f func(L *glua.LState, in head.InputLine, world string) int) {
		t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			in := r.InputLine()
			if in == nil {
				L.Push(glua.LNil)
				L.Push(glua.LString(noInputLine))
				return 2
			}
			if r.cur.world == "" {
				L.RaiseError("no current world")
			}
			return f(L, in, r.cur.world)
		}))
	}
	ok := func(L *glua.LState) int { L.Push(glua.LTrue); return 1 }
	with("get", func(L *glua.LState, in head.InputLine, w string) int {
		L.Push(glua.LString(in.InputText(w)))
		return 1
	})
	with("set", func(L *glua.LState, in head.InputLine, w string) int {
		in.SetInputText(w, L.CheckString(1))
		return ok(L)
	})
	with("append", func(L *glua.LState, in head.InputLine, w string) int {
		in.AppendInputText(w, L.CheckString(1))
		return ok(L)
	})
	with("clear", func(L *glua.LState, in head.InputLine, w string) int { in.SetInputText(w, ""); return ok(L) })
	with("select", func(L *glua.LState, in head.InputLine, w string) int { in.SelectInputText(w); return ok(L) })
	word := func(name string, l head.CompletionList, add bool) {
		with(name, func(L *glua.LState, in head.InputLine, w string) int {
			word := L.CheckString(1)
			if add {
				in.Completions(w).Add(l, word)
			} else {
				in.Completions(w).Remove(l, word)
			}
			return ok(L)
		})
	}
	word("suggest", head.Suggest, true)
	word("unsuggest", head.Suggest, false)
	word("block", head.Block, true)
	word("unblock", head.Block, false)
	with("clearSuggestions", func(L *glua.LState, in head.InputLine, w string) int {
		in.Completions(w).Clear(head.Suggest)
		return ok(L)
	})
	with("clearBlocks", func(L *glua.LState, in head.InputLine, w string) int {
		in.Completions(w).Clear(head.Block)
		return ok(L)
	})
	with("completions", func(L *glua.LState, in head.InputLine, w string) int {
		c := in.Completions(w)
		out := L.CreateTable(0, 2)
		for k, l := range map[string]head.CompletionList{"suggest": head.Suggest, "block": head.Block} {
			lt := L.NewTable()
			for _, s := range c.List(l) {
				lt.Append(glua.LString(s))
			}
			out.RawSetString(k, lt)
		}
		L.Push(out)
		return 1
	})
	return t
}
