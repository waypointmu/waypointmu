// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// hints.go: wpmu.hints (docs/design/19-window-management.md §8.5) and wpmu.ui.panels() for the
// user's Lua scripts. Their hints are the "user" owner's (category user, priority at most 60).

import (
	"sync"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/hints"
)

// HintsFunc is the client's hints service: op show (with h), clear (h.ID; "" = all of owner's),
// on (whether owner's category is on).
type HintsFunc func(world, owner, op string, h hints.Hint) (any, error)

// PanelsFunc lists a world's panels as the primary head shows them, as []any of map[string]any
// (the fields of wm.PanelInfo).
type PanelsFunc func(world string) (any, error)

var hintFns, panelFns sync.Map // *Runtime -> HintsFunc / PanelsFunc

// SetHints gives the runtime's scripts wpmu.hints. nil removes it.
func (r *Runtime) SetHints(fn HintsFunc) {
	if fn == nil {
		hintFns.Delete(r)
		return
	}
	hintFns.Store(r, fn)
}

// SetPanels gives the runtime's scripts wpmu.ui.panels(). nil removes it.
func (r *Runtime) SetPanels(fn PanelsFunc) {
	if fn == nil {
		panelFns.Delete(r)
		return
	}
	panelFns.Store(r, fn)
}

func (r *Runtime) hintsCall(L *glua.LState, op string, h hints.Hint) int {
	v, ok := hintFns.Load(r)
	if !ok {
		L.Push(glua.LNil)
		L.Push(glua.LString("hints are not available in this client"))
		return 2
	}
	res, err := v.(HintsFunc)(r.cur.world, "user", op, h)
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	L.Push(toLua(L, res))
	return 1
}

// hintsTable is wpmu.hints: show{id=, text=, context=, panel=, priority=, once=, short=},
// clear([id]), on().
func (r *Runtime) hintsTable(L *glua.LState) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("show", L.NewFunction(func(L *glua.LState) int {
		tb := L.CheckTable(1)
		str := func(k string) string { return glua.LVAsString(tb.RawGetString(k)) }
		h := hints.Hint{ID: str("id"), Text: str("text"), Short: str("short"), Context: str("context"),
			Category: str("category"), Priority: int(glua.LVAsNumber(tb.RawGetString("priority")))}
		if p := str("panel"); p != "" || h.Context == "panel" {
			h.Context = "panel:user/" + p
		}
		if glua.LVAsBool(tb.RawGetString("once")) {
			h.Kind = hints.Once
		}
		return r.hintsCall(L, "show", h)
	}))
	t.RawSetString("clear", L.NewFunction(func(L *glua.LState) int {
		return r.hintsCall(L, "clear", hints.Hint{ID: L.OptString(1, "")})
	}))
	t.RawSetString("on", L.NewFunction(func(L *glua.LState) int {
		return r.hintsCall(L, "on", hints.Hint{})
	}))
	return t
}

// luaPanels is wpmu.ui.panels().
func (r *Runtime) luaPanels(L *glua.LState) int {
	v, ok := panelFns.Load(r)
	if !ok {
		L.Push(L.NewTable())
		return 1
	}
	res, err := v.(PanelsFunc)(r.cur.world)
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	L.Push(toLua(L, res))
	return 1
}
