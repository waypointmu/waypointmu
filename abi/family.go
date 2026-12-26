// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "strings"

// Family is the kind of engine-side shape an entry needs beyond plain values in and out. Each
// family is adapted ONCE per engine (the binders: lang/js/api_zz_abi.go, lang/lua/abi_bind.go and
// their helpers), selected by the entry's tag; an entry in an existing family is a table edit.
type Family string

// The families.
const (
	// FamPlain: plain values in and out (no tag needed).
	FamPlain Family = ""
	// FamAsync: a call that waits. JS returns a promise; Lua takes a trailing callback or suspends the script. An early refusal is the call's own error.
	FamAsync Family = "async"
	// FamSubscription: on/off or watch: a callback parameter and a returned handle (Ctx.Hold/Release); removed with the owner (Ctx.OnClose); functions convert once (abi.Func).
	FamSubscription Family = "subscription"
	// FamHandle: a factory returning an object with methods (gfx.sketch surfaces): the methods are declared as entries "<factory>.<method>"; JS gets methods on an object, Lua method-call objects.
	FamHandle Family = "handle"
	// FamChain: a fluent chain over addressed entries (wpmu.ui.target(address).put/remove/list/need/request): leaf entries take the address first; each engine builds the object.
	FamChain Family = "chain"
	// FamBuilder: declarative specs with per-language sugar (ui.el, layouts, slot specs): the spec is data, the engine adds its builder idiom.
	FamBuilder Family = "builder"
	// FamRegistry: a client-level registry kept in Ctx.State and read by the host (menu.section, worlds.fields, screens).
	FamRegistry Family = "registry"
	// FamData: the engine's own values are the point (json.encode/decode: key order, [] against {}), so each engine reads and builds them itself.
	FamData Family = "data"
)

// FamilyOf is the family of e: its tag, else derived from how it is declared.
func FamilyOf(e *Entry) Family {
	if e.Family != "" {
		return e.Family
	}
	p := e.Path
	switch {
	case strings.HasPrefix(p, "surface.") || p == "gfx.sketch.surface":
		return FamHandle
	case strings.HasPrefix(p, "ui._raw.target.") || p == "ui.targets" || p == "ui.windows":
		return FamChain
	case strings.HasPrefix(p, "ui.el.") || strings.HasPrefix(p, "ui._raw."):
		return FamBuilder
	case strings.HasPrefix(p, "ui.slot.") || strings.HasPrefix(p, "ui.bar."):
		return FamChain
	case e.ClientOnly && (strings.Contains(p, "section") || strings.HasPrefix(p, "worlds.fields") || strings.HasPrefix(p, "screen.")):
		return FamRegistry
	case e.AsyncHandler != nil || e.Kind == Async:
		return FamAsync
	}
	for _, s := range e.Shapes {
		if s == "handle" {
			return FamSubscription
		}
	}
	return FamPlain
}

// FamilyCounts is how many entries are in each family (FamPlain included).
func FamilyCounts() map[Family]int {
	out := map[Family]int{}
	for _, e := range Table() {
		out[FamilyOf(e)]++
	}
	return out
}
