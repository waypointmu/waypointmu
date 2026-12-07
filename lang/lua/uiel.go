// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.el: the native window model's elements (docs/design/16-standard-library.md 4.1, 2.14,
// 2.15), generated from wm.APIOps: one Lua function per op, in snake_case, so Lua and JS stay the
// same API. Every function returns its result, or nil and a message. The objects live in Go;
// cairn.ui (Lua and JS) wraps these.
//
//	local name = wpmu.ui.el.create("gauge", "hp", {parent = "side", value = 30, max = 100})
//	wpmu.ui.el.set("hp", {value = 40})            -- a name that is no prop is a shared field
//	wpmu.ui.el.on("hp", "change", function(ev) ... end)
//	wpmu.ui.el.batch(function() ... end)           -- one patch, one change event per element
//	wpmu.ui.el.find{selector = "vbox > gauge"}     -- or find("vbox > gauge")
//	wpmu.ui.el.field("hp", "meta", {"colours", 2}) -- paths count from 1, as Lua does
//
// Event handlers run on the next loop turn, as their own handler calls (never inside the call
// that changed something).

// WMFunc gives a world's window manager (nil when it has none).
type WMFunc func(world string) *wm.WM

var wmFns sync.Map // *Runtime -> WMFunc

// SetWM gives the runtime's scripts wpmu.ui.el over each world's window manager. nil removes it.
func (r *Runtime) SetWM(fn WMFunc) {
	if fn == nil {
		wmFns.Delete(r)
		return
	}
	wmFns.Store(r, fn)
}

// elOwner is who a script's elements belong to: its package, else the user's scripts.
func (r *Runtime) elOwner(so *scriptEnv) ui.Owner {
	if p := r.std[so.name]; p != nil && p.ClientWide {
		return ui.Owner("ext:" + p.ID)
	}
	for _, o := range []string{so.name, r.cur.owner} {
		if strings.HasPrefix(o, "pkg:") || strings.HasPrefix(o, "ext:") {
			return ui.Owner(o)
		}
	}
	return wm.UserScripts
}

// elBy groups a script's subscriptions, removed when it unloads ("" the runtime's prefix).
func elBy(r *Runtime, name string) string { return fmt.Sprintf("lua:%p:%s", r, name) }

// removeElSubs drops the element subscriptions of a script ("" every script's).
func (r *Runtime) removeElSubs(name string) {
	v, ok := wmFns.Load(r)
	if !ok {
		return
	}
	prefix := elBy(r, name)
	seen := map[*wm.WM]bool{}
	for _, world := range r.elWorlds() {
		m := v.(WMFunc)(world)
		if m == nil || seen[m] {
			continue
		}
		seen[m] = true
		if name == "" {
			m.Elements().OffPrefix(prefix)
		} else {
			m.Elements().OffBy(prefix)
		}
	}
}

var elWorldsMap sync.Map // *Runtime -> map[string]bool: worlds its scripts made subscriptions in

func (r *Runtime) elWorlds() []string {
	v, ok := elWorldsMap.Load(r)
	if !ok {
		return nil
	}
	var out []string
	for w := range v.(map[string]bool) {
		out = append(out, w)
	}
	return out
}

func (r *Runtime) noteElWorld(world string) {
	v, _ := elWorldsMap.LoadOrStore(r, map[string]bool{})
	v.(map[string]bool)[world] = true
}

// jsonShaped turns a Go result into plain JSON values for toLua.
func jsonShaped(v any) any {
	switch v.(type) {
	case nil, string, float64, bool, []any, map[string]any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// luaPath turns a Lua field path (1-based) into Go's (0-based).
func luaPath(v any) any {
	switch p := v.(type) {
	case string:
		parts := strings.Split(p, ".")
		for i, s := range parts {
			if n, err := strconv.Atoi(s); err == nil && n >= 1 {
				parts[i] = strconv.Itoa(n - 1)
			}
		}
		return strings.Join(parts, ".")
	case []any:
		out := make([]any, len(p))
		for i, s := range p {
			if f, ok := s.(float64); ok {
				s = f - 1
			}
			out[i] = s
		}
		return out
	}
	return v
}

// elTable is wpmu.ui.el.
func (r *Runtime) elTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, len(wm.APIOps))
	for _, op := range wm.APIOps {
		op := op
		t.RawSetString(wm.LuaName(op.Name), L.NewFunction(func(L *glua.LState) int {
			fail := func(msg string) int {
				L.Push(glua.LNil)
				L.Push(glua.LString(msg))
				return 2
			}
			v, ok := wmFns.Load(r)
			if !ok {
				return fail("the window model is not available in this client")
			}
			world := r.uiWorld(so)
			m := v.(WMFunc)(world)
			if m == nil {
				return fail("this world has no window manager")
			}
			c := wm.Call{Owner: r.elOwner(so), By: elBy(r, so.name), Lang: "lua"}
			var fn *glua.LFunction
			for i := 1; i <= L.GetTop(); i++ {
				if i-1 == op.FnArg {
					fn, _ = L.Get(i).(*glua.LFunction)
					c.Args = append(c.Args, nil)
					continue
				}
				a, err := fromLua(L.Get(i))
				if err != nil {
					L.ArgError(i, err.Error())
				}
				if i-1 < len(op.Params) && op.Params[i-1] == "path" {
					a = luaPath(a)
				}
				c.Args = append(c.Args, a)
			}
			if fn != nil {
				switch op.Name {
				case "batch":
					c.Fn = func(...any) error {
						return L.CallByParam(glua.P{Fn: fn, NRet: 0, Protect: true})
					}
				default:
					owner, gen := so.name, r.gen
					r.noteElWorld(world)
					c.Fn = func(args ...any) error {
						vals := make([]any, len(args))
						for i, a := range args {
							vals[i] = jsonShaped(a)
						}
						r.host.Schedule(0, func() {
							if r.gen != gen || r.closed {
								return
							}
							lv := make([]glua.LValue, len(vals))
							for i, a := range vals {
								lv[i] = toLua(r.L, a)
							}
							_, _ = r.Call(CallHandler, owner, world, fn, lv...)
						})
						return nil
					}
				}
			}
			if !r.cur.live && !op.Reads {
				L.Push(glua.LFalse)
				return 1
			}
			if o := r.elOwner(so); o != wm.UserScripts && !op.Reads {
				r.uiState(so).wms[m] = o // its elements go when it is unloaded
			}
			res, err := wm.Do(m.Elements(), op, c)
			if err != nil {
				return fail(err.Error())
			}
			L.Push(toLua(L, jsonShaped(res)))
			return 1
		}))
	}
	return t
}
