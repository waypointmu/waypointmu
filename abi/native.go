// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "strings"

// nativeRows are the JS API entries whose implementation is still each engine's own (not one
// shared handler). Each is a Native table entry: the capability, its JS form, its Lua form (or the
// reason Lua has none), and the contract (contracts.go) its implementations answer to. Moving one
// into a real handler means writing the Entry in its area file and deleting its row here.
// Rows are "path|lua|reason|shape": lua is "=" when the Lua name is the same, a Lua path when it
// differs, "-" when Lua has no counterpart (reason says why).
const nativeRows = `
dialog.available|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.available()
dialog.clearRecent|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.clearRecent()
dialog.openFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.openFile(opts)
dialog.openFolder|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.openFolder(opts)
dialog.readFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.readFile(path, opts)
dialog.readFolder|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.readFolder(path, opts)
dialog.recent|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.recent()
dialog.saveFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.saveFile(opts)
dialog.writeFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.writeFile(path, text, opts)
exec.allow|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async exec.allow(path, why)
exec.allowed|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync exec.allowed()
exec.remove|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync exec.remove(path)
exec.run|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async exec.run(spec)
gmcp.claim|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.claim(prefix, fn)
gmcp.on|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.on(pkg, fn)
gmcp.release|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.release(handle)
gmcp.supportReport|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.supportReport(pkg, items)
screen.available|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.available()
screen.post|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.post(id, data, world)
screen.register|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.register(spec)
screen.show|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async screen.show(id, world)
screen.unregister|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.unregister(id)
session.reconnect|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|async session.reconnect(opts)
sessions.capture|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async sessions.capture(world, cmds, opts)
sessions.reconnect|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async sessions.reconnect(world, opts)
sessions.send|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync sessions.send(world, text)
ui._raw.bind|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui._raw.bind(tree, node, prop, path)
ui._raw.callback|=||sync ui._raw.callback(fn)
ui._raw.mount|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui._raw.mount(surface, root)
ui._raw.patch|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui._raw.patch(tree, ops)
ui._raw.setData|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui._raw.setData(root, value)
ui._raw.target.list|-|pending Lua port: the target API (items on windows and regions, ui:overlay* permissions) is JS only for now; Lua has the shell slots|sync ui._raw.target.list(address, opts)
ui._raw.target.need|-|pending Lua port: see ui._raw.target.list|sync ui._raw.target.need(address, mode)
ui._raw.target.put|-|pending Lua port: see ui._raw.target.list|sync ui._raw.target.put(address, id, spec, opts)
ui._raw.target.remove|-|pending Lua port: see ui._raw.target.list|sync ui._raw.target.remove(address, id, opts)
ui._raw.unmount|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui._raw.unmount(tree)
ui.bar.list|=||sync ui.bar.list(opts)
ui.bar.remove|=||sync ui.bar.remove(id, opts)
ui.bar.set|=||sync ui.bar.set(id, spec, opts)
ui.menu.add|=||sync ui.menu.add(spec)
ui.menu.list|=||sync ui.menu.list()
ui.menu.remove|=||sync ui.menu.remove(id)
ui.menu.section.remove|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync ui.menu.section.remove(id)
ui.menu.section.set|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync ui.menu.section.set(spec)
ui.menu.update|=||sync ui.menu.update(id, patch)
ui.panels|=||sync ui.panels()
ui.slot.list|=||sync ui.slot.list(opts)
ui.slot.remove|=||sync ui.slot.remove(slot, id, opts)
ui.slot.set|=||sync ui.slot.set(slot, id, spec, opts)
ui.slot.slots|=||sync ui.slot.slots()
ui.targets|-|pending Lua port: the target API is JS only for now (Lua has the shell slots)|sync ui.targets(opts)
ui.windows|-|pending Lua port: the target API is JS only for now (Lua has the shell slots)|sync ui.windows(opts)
worlds.fields.register|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync worlds.fields.register(spec)
worlds.fields.unregister|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync worlds.fields.unregister(id)
worlds.getField|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync worlds.getField(name, id)
worlds.setField|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync worlds.setField(name, id, value)
`

func init() {
	for _, l := range strings.Split(nativeRows, "\n") {
		f := strings.SplitN(strings.TrimSpace(l), "|", 4)
		if len(f) != 4 {
			continue
		}
		sig := strings.SplitN(f[3], " ", 2)
		i := strings.Index(sig[1], "(")
		e := &Entry{Path: f[0], Kind: Kind(sig[0]), Tier: Native, Contract: contractOf(f[0]),
			Why: "implemented by each engine; the equivalence is documented in Forms, a shared handler is pending"}
		for _, p := range strings.Split(strings.TrimSuffix(sig[1][i+1:], ")"), ", ") {
			if p != "" {
				e.Params = append(e.Params, Param{Name: p, Type: "any"})
			}
		}
		e.Forms = map[string]string{"js": "wpmu." + sig[1]}
		switch f[1] {
		case "=":
			e.Forms["lua"] = "wpmu." + e.Path
		case "-":
			e.NoLua = f[2]
		default:
			e.LuaPath = f[1]
			e.Forms["lua"] = "wpmu." + f[1]
		}
		table = append(table, e)
	}
}

func contractOf(p string) string {
	for _, c := range []struct{ pre, name string }{
		{"surface.", "gfx-sketch"},
		{"gfx.", "gfx-sketch"},
		{"ui.el.", "ui-el"},
		{"ui._raw.target.", "ui-target"},
		{"ui._raw.", "ui-raw"},
		{"ui.target", "ui-target"},
		{"ui.windows", "ui-target"},
		{"ui.slot", "slots"},
		{"ui.bar", "slots"},
		{"ui.menu", "menu"},
		{"dialog.", "dialog"},
		{"screen.", "screen"},
		{"exec.", "exec"},
		{"sessions.", "sessions"},
		{"session.", "sessions"},
		{"worlds.getField", "worlds-fields"},
		{"worlds.get", "worlds"},
		{"worlds.list", "worlds"},
		{"worlds.", "worlds-fields"},
		{"ui.arrangement", "arrangement"},
		{"items.", "items"},
		{"triggers.", "scripts"},
		{"timer.", "scripts"},
		{"events.", "scripts"},
		{"line.", "scripts"},
		{"gmcp.", "protocols"},
		{"pkg.", "pkg"},
		{"fs.", "io"},
		{"store.", "io"},
		{"http.", "io"},
		{"fetch", "io"},
		{"media.", "io"},
		{"sleep", "io"},
		{"commands", "scripts"},
		{"head.", "scripts"},
		{"tf.", "scripts"},
		{"perm.", "scripts"},
	} {
		if strings.HasPrefix(p, c.pre) {
			return c.name
		}
	}
	return "misc"
}
