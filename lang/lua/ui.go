package lua

import (
	"maps"
	"slices"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui/img"
)

// wpmu.ui: windows and panels a script opens on demand. The runtime only keeps them as data (the variable
// "ui.windows", a map from id to spec); the GUI front end draws them; they become widget-tree nodes (docs/design/04-widget-display-standard.md).
// A spec is a table: id, title, kind ("window" floats, "panel" docks), x/y/w/h or dock, and body, a tree of
// nodes {type = "column"|"row"|"text"|"heading"|"table"|"list"|"button"|"gauge"|"input"|"tabs"|...,
// children = {...}, ...props}. Buttons carry send = "text" — the text goes through the normal input
// pipeline, so a Lua alias can answer it.

const (
	uiVar        = "ui.windows"
	maxUIWindows = 32
)

func (r *Runtime) uiMap() map[string]any {
	m, _ := r.vars[uiVar].(map[string]any)
	cp := make(map[string]any, len(m)+1)
	maps.Copy(cp, m)
	return cp
}

// closeUIOwned removes the windows a script opened (it was unloaded). Caller holds mu.
func (r *Runtime) closeUIOwned(owner string) {
	m := r.uiMap()
	n := len(m)
	for id, v := range m {
		if sp, ok := v.(map[string]any); ok && sp["owner"] == owner {
			delete(m, id)
		}
	}
	if len(m) != n {
		_ = r.setVar(uiVar, orNil(m))
	}
}

func orNil(m map[string]any) any {
	if len(m) == 0 {
		return nil
	}
	return m
}

// namesSend reports whether a window spec has a button that sends.
func namesSend(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == "send" || namesSend(e) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(x, namesSend)
	}
	return false
}

func (r *Runtime) uiTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("focus", L.NewFunction(r.luaFocus))   // focus.go
	t.RawSetString("pointer", L.NewFunction(luaPointer)) // pointer.go
	t.RawSetString("windowSize", L.NewFunction(func(L *glua.LState) int {
		return r.luaWindowSize(L, so, L.CheckString(1), false) // windowsize.go
	}))
	t.RawSetString("mainSize", L.NewFunction(func(L *glua.LState) int {
		return r.luaWindowSize(L, so, "", true) // windowsize.go
	}))
	t.RawSetString("panels", L.NewFunction(r.luaPanels)) // hints.go
	t.RawSetString("menu", r.menuTable(L, so))           // menu.go
	slot, bar := r.slotTables(L, so)                     // slot.go
	t.RawSetString("slot", slot)
	t.RawSetString("bar", bar)
	t.RawSetString("arrangement", r.arrangementTable(L, so)) // arrangement.go
	t.RawSetString("el", r.elTable(L, so))                   // uiel.go: the native window model
	t.RawSetString("_raw", r.rawTable(L, so))                // uiraw.go: the primitives under cairn
	// wpmu.ui.imageInfo(data): an image's bytes described (ui/img): {format, width, height,
	// frames}, or nil and a message for bytes that are no image
	t.RawSetString("imageInfo", L.NewFunction(func(L *glua.LState) int {
		i, err := img.Read([]byte(L.CheckString(1)))
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		out := L.NewTable()
		out.RawSetString("format", glua.LString(i.Format))
		out.RawSetString("width", glua.LNumber(i.Width))
		out.RawSetString("height", glua.LNumber(i.Height))
		out.RawSetString("frames", glua.LNumber(i.Frames))
		L.Push(out)
		return 1
	}))
	put := func(kind string, defaults map[string]any) glua.LGFunction {
		return func(L *glua.LState) int {
			v, err := fromLua(L.CheckTable(1))
			if err != nil {
				L.ArgError(1, err.Error())
			}
			spec, _ := v.(map[string]any)
			if !r.may(so, "send") && namesSend(spec) {
				L.RaiseError("ui: %s", r.refusal(so, "send").Error())
			}
			id, _ := spec["id"].(string)
			if id == "" || len(id) > 64 {
				L.ArgError(1, "ui: id (a short string) is required")
			}
			if !r.cur.live {
				L.Push(glua.LFalse)
				return 1
			}
			m := r.uiMap()
			if _, exists := m[id]; !exists && len(m) >= maxUIWindows {
				L.RaiseError("ui: too many windows (max %d)", maxUIWindows)
			}
			if spec["kind"] == nil {
				spec["kind"] = kind
			}
			for k, d := range defaults {
				if spec[k] == nil {
					spec[k] = d
				}
			}
			spec["owner"] = so.name
			m[id] = spec
			if err := r.setVar(uiVar, m); err != nil {
				L.RaiseError("ui: %s", err.Error())
			}
			L.Push(glua.LString(id))
			return 1
		}
	}
	t.RawSetString("window", L.NewFunction(put("window", nil)))
	t.RawSetString("open", L.NewFunction(put("window", nil)))
	t.RawSetString("panel", L.NewFunction(put("panel", map[string]any{"dock": "right"})))
	t.RawSetString("update", L.NewFunction(func(L *glua.LState) int {
		id := L.CheckString(1)
		pv, err := fromLua(L.CheckTable(2))
		if err != nil {
			L.ArgError(2, err.Error())
		}
		patch, _ := pv.(map[string]any)
		if !r.may(so, "send") && namesSend(patch) {
			L.RaiseError("ui: %s", r.refusal(so, "send").Error())
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		m := r.uiMap()
		cur, ok := m[id].(map[string]any)
		if !ok {
			L.Push(glua.LFalse)
			return 1
		}
		next := make(map[string]any, len(cur)+len(patch))
		maps.Copy(next, cur)
		for k, v := range patch {
			if k != "id" && k != "owner" {
				next[k] = v
			}
		}
		m[id] = next
		if err := r.setVar(uiVar, m); err != nil {
			L.RaiseError("ui: %s", err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("close", L.NewFunction(func(L *glua.LState) int {
		id := L.CheckString(1)
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		m := r.uiMap()
		_, had := m[id]
		delete(m, id)
		if had {
			if err := r.setVar(uiVar, orNil(m)); err != nil {
				L.RaiseError("ui: %s", err.Error())
			}
		}
		L.Push(glua.LBool(had))
		return 1
	}))
	t.RawSetString("list", L.NewFunction(func(L *glua.LState) int {
		out := L.NewTable()
		for _, k := range sortedKeys(r.uiMap()) {
			out.Append(glua.LString(k))
		}
		L.Push(out)
		return 1
	}))
	t.RawSetString("get", L.NewFunction(func(L *glua.LState) int {
		if v, ok := r.uiMap()[L.CheckString(1)]; ok {
			L.Push(toLua(L, v))
		} else {
			L.Push(glua.LNil)
		}
		return 1
	}))
	return t
}
