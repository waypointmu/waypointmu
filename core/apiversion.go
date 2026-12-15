// SPDX-License-Identifier: GPL-3.0-or-later

package core

// APIVersion is the version of the script-facing Client API (wpmu.* in Lua and JS). Bump it in
// the same change as any change to the shape of that API: lang/js's API-shape golden test fails
// otherwise. It is part of the bytecode cache fingerprint (docs/design/09-cmcp-0.3.md, "Compile
// and cache"), so cached bytecode never outlives the API it was compiled against.
const APIVersion = 39 // 39: wpmu.gmcp.replayed(name) (Lua and JS); 38: wpmu.dialog.prompt (Lua: with a callback); 37: a menu section's run(world) gets the world in front, a world field's options(world) the world being edited; 36: api.on("command", "/name") for a declared slash command, and wpmu.echo in JS; 35: wpmu.msdp.get/on/off (Lua and JS); 34: "@<namespace>/<name>/<path>" reads a file of a required library (api.read, ui._raw), wpmu.gmcp.supports.add/remove in Lua; 33: wpmu.ui._raw.mapview.* (the mapview widget) and the merge_prop patch op; 32: wpmu.world.gplus(world) and the gplus.changed event; 31: wpmu.ui.menu.section.set/remove (a package-owned section of the desktop brand menu; ui:client); 30: wpmu.worlds.* (list, get, fields.register/unregister, getField, setField; ui:worlds) and the world.opened/world.connected events for client-level extensions; 29: wpmu.ui.layouts.save/load/list/remove/export/import (ui:layout; docs/design/19 7.4) and the layout.changed event; 28: wpmu.media.play(src, opts) and wpmu.media.stop(handle) are real in a client with a player; wpmu.dialog.* can hand saved bytes to the client (DialogDeliverer); 27: wpmu.crypto.random, wpmu.crypto.digest, wpmu.navigator.info (browser-style names); 26: wpmu.screen.register takes menu {path, label, accelerator}
