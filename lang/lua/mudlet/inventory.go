// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/yuin/gopher-lua"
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
	mmcp := L.NewTable()
	m.env.RawSetString("mmcp", mmcp)
	for _, f := range inventory {
		tbl, name := m.env, f.name
		if rest, ok := strings.CutPrefix(f.name, "mmcp."); ok {
			tbl, name = mmcp, rest
		}
		if f.status == phase1 || f.status == phase2 || f.status == pkgs {
			continue
		}
		if _, ok := tbl.RawGetString(name).(*glua.LFunction); ok {
			continue
		}
		var msg string
		if f.status == later {
			msg = f.name + ": not supported yet in WaypointMU (Mudlet compatibility phase 2)"
		} else {
			msg = f.name + ": not available in WaypointMU (" + f.api + ")"
		}
		tbl.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			L.RaiseError("%s", msg)
			return 0
		}))
		m.stubs[f.name] = true
	}
}

// overlay is our Lua, run after Mudlet's LuaGlobal.lua (ruling R5: our differences go here, never
// into Mudlet's files).
const overlay = `
mudlet = mudlet or {}
mudlet.supports = mudlet.supports or {}
mudlet.supports.waypointmu = true
`
