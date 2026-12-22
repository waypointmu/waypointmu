// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "github.com/waypointmu/waypointmu/ui/wm"

// wpmu.ui.el is the native window model's elements; its operations are one table already, in Go
// (wm.APIOps, ui/wm/api.go: "generated into every binding from one table"). The ABI table lists
// them as Adapter entries so the API, its golden and its parameter names have one source; each
// engine binds them in its own loop over wm.APIOps (a script function argument reaches Go as
// Call.Fn, which each engine builds in its own terms), and Lua spells compound names with
// underscores (wm.LuaName).
func init() {
	for _, op := range wm.APIOps {
		e := &Entry{Path: "ui.el." + op.Name, Kind: Sync, Tier: Adapter,
			Why: "shared Go operation (ui/wm/api.go, wm.APIOps); each engine binds it in its own loop and builds the function argument"}
		for _, p := range op.Params {
			e.Params = append(e.Params, Param{Name: p, Type: "any"})
		}
		table = append(table, e)
	}
	for _, n := range []string{"_begin", "_end"} {
		table = append(table, &Entry{Path: "ui.el." + n, Kind: Sync, Tier: Adapter, Doc: "", NoLua: "JS internal: the prelude brackets wpmu.ui.el.batch with it; Lua's batch is one function",
			Why: "the batch brackets of the shared operations (the JS prelude's wpmu.ui.el.batch)"})
	}
}
