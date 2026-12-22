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
commands.add|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|stub commands.add()
dialog.available|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.available()
dialog.clearRecent|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.clearRecent()
dialog.openFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.openFile(opts)
dialog.openFolder|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.openFolder(opts)
dialog.prompt|=||async dialog.prompt(opts)
dialog.readFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.readFile(path, opts)
dialog.readFolder|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.readFolder(path, opts)
dialog.recent|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync dialog.recent()
dialog.saveFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.saveFile(opts)
dialog.writeFile|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async dialog.writeFile(path, text, opts)
echo|=||sync echo(text)
events.off|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync events.off(handle)
events.on|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync events.on(name, fn)
events.raise|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync events.raise(name, ...args)
exec.allow|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async exec.allow(path, why)
exec.allowed|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync exec.allowed()
exec.remove|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync exec.remove(path)
exec.run|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async exec.run(spec)
fetch|http.fetch||async fetch(url, opts)
fs.list|-|pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder|async fs.list(path)
fs.read|-|pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder|async fs.read(path)
fs.remove|-|pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder|async fs.remove(path)
fs.unwatch|=||sync fs.unwatch(handle)
fs.watch|=||sync fs.watch(path, fn)
fs.write|-|pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder|async fs.write(path, text)
gfx.sketch.surface|=||sync gfx.sketch.surface(width, height, opts)
gmcp.claim|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.claim(prefix, fn)
gmcp.on|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.on(pkg, fn)
gmcp.release|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.release(handle)
gmcp.supportReport|-|differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree|sync gmcp.supportReport(pkg, items)
head.on|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|stub head.on()
http.download|=||async http.download(url, path)
http.request|=||async http.request(url, opts)
items.add|=||sync items.add(kind, spec)
items.ancestors|=||sync items.ancestors(kind, id)
items.enable|=||sync items.enable(kind, id, on)
items.find|=||sync items.find(kind, name, opts)
items.get|=||sync items.get(kind, id)
items.remove|=||sync items.remove(kind, id)
line.gag|-|differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line|sync line.gag()
line.replace|-|differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line|sync line.replace(text)
line.text|-|differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line|sync line.text()
media.play|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|async media.play(src, opts)
media.stop|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync media.stop(handle)
perm.request|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|async perm.request(cap, why)
pkg.asset|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|stub pkg.asset()
pkg.info|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|stub pkg.info()
pkg.settings|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync pkg.settings()
pkg.settings.get|=||sync pkg.settings.get(key)
pkg.settings.off|=||sync pkg.settings.off(handle)
pkg.settings.on|=||sync pkg.settings.on(fn)
pkg.settings.reset|=||sync pkg.settings.reset(key)
pkg.settings.schema|=||sync pkg.settings.schema()
pkg.settings.set|=||sync pkg.settings.set(key, value)
screen.available|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.available()
screen.post|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.post(id, data, world)
screen.register|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.register(spec)
screen.show|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async screen.show(id, world)
screen.unregister|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync screen.unregister(id)
session.capture|=||async session.capture(cmds, opts)
session.reconnect|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|async session.reconnect(opts)
session.send|send||stub session.send()
sessions.capture|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async sessions.capture(world, cmds, opts)
sessions.reconnect|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|async sessions.reconnect(world, opts)
sessions.send|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync sessions.send(world, text)
sleep|=||async sleep(ms)
stats|=||sync stats()
store._ls.clear|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync store._ls.clear()
store._ls.load|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync store._ls.load()
store._ls.remove|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync store._ls.remove(key)
store._ls.set|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync store._ls.set(key, value)
store.db.exec|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.db.exec(sql, ...args)
store.db.query|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.db.query(sql, ...args)
store.delete|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.delete(key)
store.get|-|differs by design: Lua keeps data in wpmu.db and wpmu.var (see store.kv.*)|async store.get(key)
store.keys|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.keys(prefix)
store.kv.delete|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.kv.delete(key)
store.kv.get|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.kv.get(key)
store.kv.keys|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.kv.keys(prefix)
store.kv.set|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.kv.set(key, value)
store.set|-|differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)|async store.set(key, value)
surface.alpha|=||sync surface.alpha(surface, a)
surface.arc|=||sync surface.arc(surface, x, y, r, a0, a1)
surface.bezier|=||sync surface.bezier(surface, x1, y1, c1x, c1y, c2x, c2y, x2, y2)
surface.blend|=||sync surface.blend(surface, mode)
surface.circle|=||sync surface.circle(surface, x, y, r)
surface.clear|=||sync surface.clear(surface, colour)
surface.clip|=||sync surface.clip(surface, kind, ...args)
surface.close|=||sync surface.close(surface)
surface.ellipse|=||sync surface.ellipse(surface, x, y, rx, ry)
surface.fill|=||sync surface.fill(surface, colour)
surface.font|=||sync surface.font(surface, name)
surface.line|=||sync surface.line(surface, x1, y1, x2, y2)
surface.lineCap|=||sync surface.lineCap(surface, cap)
surface.lineDash|=||sync surface.lineDash(surface, list)
surface.path|=||sync surface.path(surface, commands)
surface.polygon|=||sync surface.polygon(surface, points)
surface.present|=||sync surface.present(surface)
surface.rect|=||sync surface.rect(surface, x, y, w, h)
surface.resetClip|=||sync surface.resetClip(surface)
surface.resetTransform|=||sync surface.resetTransform(surface)
surface.restore|=||sync surface.restore(surface)
surface.rotate|=||sync surface.rotate(surface, angle)
surface.roundRect|=||sync surface.roundRect(surface, x, y, w, h, r)
surface.save|=||sync surface.save(surface)
surface.scale|=||sync surface.scale(surface, sx, sy)
surface.shadow|=||sync surface.shadow(surface, colour, blur, dx, dy)
surface.stroke|=||sync surface.stroke(surface, colour, width)
surface.text|=||sync surface.text(surface, text, x, y)
surface.textWrapped|=||sync surface.textWrapped(surface, text, x, y, maxWidth, lineHeight)
surface.translate|=||sync surface.translate(surface, x, y)
tf.eval|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync tf.eval(code)
timer.after|after||sync timer.after(ms, fn)
timer.cancel|cancel||sync timer.cancel(handle)
timer.every|timer||sync timer.every(ms, fn)
triggers.add|trigger||sync triggers.add(spec)
triggers.enable|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|sync triggers.enable(handle, on)
triggers.remove|remove||sync triggers.remove(handle)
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
ui.el._begin|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui.el._begin()
ui.el._end|-|not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua|sync ui.el._end()
ui.el.ancestors|=||sync ui.el.ancestors(name)
ui.el.batch|=||sync ui.el.batch(fn)
ui.el.bind|=||sync ui.el.bind(name, prop, source)
ui.el.children|=||sync ui.el.children(name)
ui.el.create|=||sync ui.el.create(kind, name, props)
ui.el.delete|=||sync ui.el.delete(name)
ui.el.elementsAt|ui.el.elements_at||sync ui.el.elementsAt(x, y, head)
ui.el.field|=||sync ui.el.field(name, field, path)
ui.el.fields|=||sync ui.el.fields(name)
ui.el.find|=||sync ui.el.find(query)
ui.el.gauge|=||sync ui.el.gauge(name, head)
ui.el.get|=||sync ui.el.get(name, prop)
ui.el.info|=||sync ui.el.info(name)
ui.el.kinds|=||sync ui.el.kinds()
ui.el.layout|=||sync ui.el.layout(name, head)
ui.el.loadLayout|ui.el.load_layout||sync ui.el.loadLayout(name, create)
ui.el.lower|=||sync ui.el.lower(name)
ui.el.move|=||sync ui.el.move(name, parent, index)
ui.el.off|=||sync ui.el.off(id)
ui.el.on|=||sync ui.el.on(name, event, fn)
ui.el.props|=||sync ui.el.props(name)
ui.el.raise|=||sync ui.el.raise(name)
ui.el.saveLayout|ui.el.save_layout||sync ui.el.saveLayout(name, elements)
ui.el.set|=||sync ui.el.set(name, props)
ui.el.setField|ui.el.set_field||sync ui.el.setField(name, field, value, path)
ui.el.setState|ui.el.set_state||sync ui.el.setState(name, state, on)
ui.el.tree|=||sync ui.el.tree(name, head)
ui.el.update|=||sync ui.el.update(changes)
ui.el.window|=||sync ui.el.window(name, op, arg)
ui.imageInfo|=||async ui.imageInfo(path)
ui.menu.add|=||sync ui.menu.add(spec)
ui.menu.list|=||sync ui.menu.list()
ui.menu.remove|=||sync ui.menu.remove(id)
ui.menu.section.remove|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync ui.menu.section.remove(id)
ui.menu.section.set|-|not applicable: client-level extensions only (Lua is one state per world and has no client-level script)|sync ui.menu.section.set(spec)
ui.menu.update|=||sync ui.menu.update(id, patch)
ui.notice|-|pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)|stub ui.notice()
ui.panels|=||sync ui.panels()
ui.slot.list|=||sync ui.slot.list(opts)
ui.slot.remove|=||sync ui.slot.remove(slot, id, opts)
ui.slot.set|=||sync ui.slot.set(slot, id, spec, opts)
ui.slot.slots|=||sync ui.slot.slots()
ui.targets|-|pending Lua port: the target API is JS only for now (Lua has the shell slots)|sync ui.targets(opts)
ui.windows|-|pending Lua port: the target API is JS only for now (Lua has the shell slots)|sync ui.windows(opts)
use|=||sync use(id)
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
		{"worlds.", "worlds-fields"},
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
