// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// widgets.go: wpmu.widgets for Lua, the same names, shapes and permission rules as the
// JavaScript ones (lang/js api_widgets.go; needs ui:widgets):
//
//	wpmu.widgets.list([opts])            -> {{id, name, package, builtIn, installed, on, onAll, rules}}
//	wpmu.widgets.set(world, id, on)      -> true: switch a widget on or off in a world
//	wpmu.widgets.rules.get(id)           -> {when = node|nil, never = node|nil}
//	wpmu.widgets.rules.set(id, rules)    -> refused: only client-level extensions change rules
//
// A Lua script is one world's: opts.world, or the world argument of set, must be that world (or
// empty). A tree is a node: a group {op = "all"|"any", not = , items = {node}} or a condition
// {kind = "oob"|"game"|"world"|"text", values = {any-of}, not =, regex =}. Errors are nil and a
// message.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
)

// WidgetInfo is a widget as wpmu.widgets.list shows it (the same JSON as JS).
type WidgetInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Package   string `json:"package,omitempty"`
	BuiltIn   bool   `json:"builtIn"`
	Installed bool   `json:"installed"`
	On        bool   `json:"on"`
	OnAll     bool   `json:"onAll"`
	Rules     string `json:"rules"` // when it is suggested, in one plain sentence
}

// WidgetsHost is the client's widget set (Options.Widgets). Calls come on the engine loop.
// Rules are the JSON {when, never} of two expression trees.
type WidgetsHost interface {
	WidgetList(world string) ([]WidgetInfo, error)
	WidgetSwitch(world, id string, on bool) error
	WidgetRules(id string) (json.RawMessage, error)
	WidgetSetRules(id string, rules json.RawMessage) error
}

func (r *Runtime) widgetsHost(so *scriptEnv) (WidgetsHost, error) {
	p := gmcpkg.EnginePermission("ui:widgets")
	if !r.may(so, p) {
		return nil, r.refusal(so, p)
	}
	if r.opts.Widgets == nil {
		return nil, errors.New("widgets are not available in this client")
	}
	return r.opts.Widgets, nil
}

// widgetsWorld is the world a call acts on: the script's own; naming another is refused.
func (r *Runtime) widgetsWorld(named string) (string, error) {
	world := r.cur.world
	if named != "" && named != world {
		return "", fmt.Errorf("permission denied: a world package acts on its own world only")
	}
	if world == "" || len(world) > 256 || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New("widgets: a world name expected")
	}
	return world, nil
}

func (r *Runtime) widgetsTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 4)
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	id := func(L *glua.LState, i int) (string, error) {
		s, ok := L.Get(i).(glua.LString)
		if !ok || s == "" || len(s) > 64 {
			return "", errors.New("widgets: a widget id expected")
		}
		return strings.ToLower(string(s)), nil
	}
	t.RawSetString("list", L.NewFunction(func(L *glua.LState) int {
		h, err := r.widgetsHost(so)
		if err != nil {
			return fail(L, err)
		}
		named := ""
		switch o := L.Get(1).(type) {
		case *glua.LTable:
			if w, ok := o.RawGetString("world").(glua.LString); ok {
				named = string(w)
			}
		case *glua.LNilType:
		default:
			return fail(L, errors.New("widgets.list: options {world?} expected"))
		}
		w, err := r.widgetsWorld(named)
		if err != nil {
			return fail(L, err)
		}
		l, err := h.WidgetList(w)
		if err != nil {
			return fail(L, err)
		}
		out := L.CreateTable(len(l), 0)
		for _, wi := range l {
			b, _ := json.Marshal(wi)
			var x any
			_ = json.Unmarshal(b, &x)
			out.Append(toLua(L, x))
		}
		L.Push(out)
		return 1
	}))
	t.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		h, err := r.widgetsHost(so)
		if err != nil {
			return fail(L, err)
		}
		named, ok := L.Get(1).(glua.LString)
		on, ok2 := L.Get(3).(glua.LBool)
		if !ok && L.Get(1) != glua.LNil || !ok2 {
			return fail(L, errors.New("widgets.set(world, id, on) expected"))
		}
		wid, err := id(L, 2)
		if err != nil {
			return fail(L, err)
		}
		w, err := r.widgetsWorld(string(named))
		if err != nil {
			return fail(L, err)
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		if err := h.WidgetSwitch(w, wid, bool(on)); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	}))
	rules := L.CreateTable(0, 2)
	rules.RawSetString("get", L.NewFunction(func(L *glua.LState) int {
		h, err := r.widgetsHost(so)
		if err != nil {
			return fail(L, err)
		}
		wid, err := id(L, 1)
		if err != nil {
			return fail(L, err)
		}
		raw, err := h.WidgetRules(wid)
		if err != nil {
			return fail(L, err)
		}
		var x any
		if err := json.Unmarshal(raw, &x); err != nil {
			return fail(L, err)
		}
		L.Push(toLua(L, x))
		return 1
	}))
	rules.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		if _, err := r.widgetsHost(so); err != nil {
			return fail(L, err)
		}
		// a Lua script is one world's; changing a rule changes the widget for every world
		return fail(L, errors.New("permission denied: only client-level extensions change a widget's rules"))
	}))
	t.RawSetString("rules", rules)
	return t
}
