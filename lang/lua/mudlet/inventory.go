// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// status of a Mudlet C++ function in this layer.
type status int

const (
	phase1 status = iota // implemented as a wrapper over the Client API
	phase2               // implemented in phase 2 (UI: windows, labels, miniconsoles, Geyser's base)
	pkgs                 // implemented with package handling (permanent items, keys, buttons, pkg/mpkg)
	later                // planned: a stub that raises "not supported yet"
	never                // not offered: a stub that raises "not available"
)

func (s status) String() string {
	switch s {
	case phase1:
		return "phase 1"
	case phase2:
		return "phase 2"
	case pkgs:
		return "packages"
	case later:
		return "later"
	}
	return "never"
}

// fn is one inventory row: a function Mudlet registers from C++.
type fn struct {
	name   string
	source string // Mudlet source file (TLuaInterpreter<source>.cpp; "core" is TLuaInterpreter.cpp)
	status status
	api    string // the Client API call it maps to (or why it is not offered)
}

// Inventory counts by status.
func inventoryCounts() (p1, p2, pk, lt, nv int) {
	for _, f := range inventory {
		switch f.status {
		case phase1:
			p1++
		case phase2:
			p2++
		case pkgs:
			pk++
		case later:
			lt++
		default:
			nv++
		}
	}
	return
}

// installStubs gives every inventory function this layer does not implement a stub that raises a
// clear Lua error, so a script never fails silently on a missing function.
func (m *Layer) installStubs() {
	L := m.L
	m.stubs = map[string]bool{}
	// Mudlet's function tables (mmcp, stt): created here, filled by the wrappers and the stubs
	tables := map[string]*glua.LTable{}
	for _, f := range inventory {
		tbl, name := m.env, f.name
		if tname, rest, ok := strings.Cut(f.name, "."); ok {
			t := tables[tname]
			if t == nil {
				if t, _ = m.env.RawGetString(tname).(*glua.LTable); t == nil {
					t = L.NewTable()
					m.env.RawSetString(tname, t)
				}
				tables[tname] = t
			}
			tbl, name = t, rest
		}
		if f.status == phase1 || f.status == phase2 || f.status == pkgs {
			continue
		}
		if _, ok := tbl.RawGetString(name).(*glua.LFunction); ok {
			continue
		}
		var msg string
		if f.status == later {
			msg = f.name + ": not supported yet in WaypointMU"
		} else {
			msg = f.name + ": not available in WaypointMU (" + f.api + ")"
		}
		if mapPlacement[f.name] {
			tbl.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
				m.mapperNotice(msg)
				L.Push(glua.LTrue)
				return 1
			}))
			m.stubs[f.name] = true
			continue
		}
		tbl.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			L.RaiseError("%s", msg)
			return 0
		}))
		m.stubs[f.name] = true
	}
}

// mapPlacement are the mapper's placement calls (Geyser.Mapper's constructor, show, hide and
// title). The mapper is not implemented yet, but a UI that puts a map in one of its boxes must
// still build the rest of itself: these stubs log once that the map's area stays empty and answer
// true, where raising would abort the script part way through its layout (GUIFlex creates its
// mapper between its first and second Adjustable.Container). The mapper's data calls (rooms,
// areas, paths) still raise.
var mapPlacement = map[string]bool{
	"createMapper": true, "openMapWidget": true, "closeMapWidget": true, "setMapWindowTitle": true,
}

// mapperNotice logs once per world that the mapper is not supported, so its area stays empty.
func (m *Layer) mapperNotice(msg string) {
	if m.mapNoticed {
		return
	}
	m.mapNoticed = true
	m.r.Logf(lua.LogWarn, "mudlet", "%s, so the map's area stays empty", msg)
}

// overlay is our Lua, run after Mudlet's LuaGlobal.lua (ruling R5: our differences go here, never
// into Mudlet's files).
const overlay = `
mudlet = mudlet or {}
mudlet.supports = mudlet.supports or {}
mudlet.supports.waypointmu = true
`
