// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "github.com/waypointmu/waypointmu/ui/wm"

// The ui._raw primitives are shared Go code already (ui/wm/raw.go: wm.RawCall over a RawHost the
// engine supplies); the table lists them as Adapter entries so that the API, its golden and its
// parameter names have one source. Each engine binds them in its own loop over wm.RawNames (their
// arguments carry script functions and element trees, which a RawHost reads in the engine's own
// terms), and the parameter names come from wm.RawParams.
var rawPrimitives = []string{
	"anim.done",
	"anim.effect",
	"anim.pause",
	"anim.resume",
	"anim.stop",
	"anim.tween",
	"canvas",
	"catalogue",
	"mapview.effects",
	"mapview.highlight",
	"mapview.load",
	"mapview.markers",
	"mapview.mode",
	"mapview.pack",
	"mapview.packs",
	"mapview.patch",
	"mapview.view",
	"mud3d.configure",
	"mud3d.load",
	"mud3d.unload",
	"mudart.frame",
	"mudart.info",
	"wm.attention",
	"wm.bind",
	"wm.data.get",
	"wm.data.set",
	"wm.focus",
	"wm.frame",
	"wm.info",
	"wm.on",
	"wm.op",
	"wm.patch",
	"wm.requestShow",
	"wm.screen",
	"wm.show",
	"wm.theme.extend",
	"wm.theme.get",
	"wm.theme.register",
	"wm.theme.set",
	"wm.theme.state",
	"wm.tile",
	"wm.window",
	"workspace.call",
	"workspace.open",
}

func init() {
	for _, n := range rawPrimitives {
		params, _ := wm.RawParams(n)
		e := &Entry{Path: "ui._raw." + n, Kind: Sync, Tier: Adapter,
			Why: "shared Go primitive (ui/wm/raw.go); each engine supplies its RawHost and binds it in its own loop"}
		for _, p := range params {
			e.Params = append(e.Params, Param{Name: p, Type: "any"})
		}
		table = append(table, e)
	}
}
