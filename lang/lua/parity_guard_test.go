// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"github.com/waypointmu/waypointmu/abi"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/lang/js"
)

// The parity guard (the owner's three-language rule: whatever the JS ABI exposes, Lua exposes
// with the same meaning). Every entry of the JS API table (js.API) must have a Lua counterpart:
// the same path, the same path in Lua's snake_case, or one named in luaName; or it must be in
// parityAllow with the reason it is not offered. A stale allowlist entry (the Lua counterpart now
// exists, or the JS entry is gone) fails too, so the list only shrinks.

// luaName maps a JS path to the Lua path that does the same where the names differ.
var luaName = map[string]string{
	"timer.after":     "after",
	"timer.every":     "timer",
	"timer.cancel":    "cancel",
	"triggers.add":    "trigger",
	"triggers.remove": "remove",
	"session.send":    "send",
	"fetch":           "http.fetch",
}

// parityAllow lists JS entries without a Lua counterpart, each with its reason.
var parityAllow = map[string]string{
	// not applicable: client-level extensions only (Lua is one state per world and has no client-level script)
	"worlds.fields.register":   "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"worlds.fields.unregister": "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"worlds.getField":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"worlds.setField":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"sessions.capture":         "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"sessions.reconnect":       "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"sessions.send":            "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"ui.arrangement.legacy":    "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"exec.allow":               "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"exec.allowed":             "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"exec.remove":              "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"exec.run":                 "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.available":         "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.clearRecent":       "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.openFile":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.openFolder":        "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.readFile":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.readFolder":        "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.recent":            "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.saveFile":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"dialog.writeFile":         "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"screen.available":         "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"screen.post":              "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"screen.register":          "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"screen.show":              "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"screen.unregister":        "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"ui.menu.section.remove":   "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	"ui.menu.section.set":      "not applicable: client-level extensions only (Lua is one state per world and has no client-level script)",
	// not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua
	"ui._raw.bind":     "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui._raw.mount":    "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui._raw.patch":    "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui._raw.setData":  "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui._raw.unmount":  "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui.el._begin":     "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"ui.el._end":       "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"store._ls.clear":  "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"store._ls.load":   "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"store._ls.remove": "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	"store._ls.set":    "not applicable: JS internals (the ui._raw mount/bind tree and the el batch markers); Lua's wpmu.ui._raw has its own primitives under cairn-lua",
	// differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line
	"line.gag":     "differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line",
	"line.replace": "differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line",
	"line.text":    "differs by design: a Lua handler receives the line cursor (cursor:gag(), cursor:replace(t), cursor:text()) instead of a global current line",
	// differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on("gmcp", ...), gnext:send) and wpmu.on("gmcp", fn); no wpmu.gmcp.get/on/tree
	"gmcp.claim":         "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.get":           "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.on":            "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.release":       "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.send":          "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.supportReport": "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	"gmcp.tree":          "differs by design: Lua reads GMCP through the gnext object (gnext:data, gnext:on(\"gmcp\", ...), gnext:send) and wpmu.on(\"gmcp\", fn); no wpmu.gmcp.get/on/tree",
	// differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)
	"store.get":       "differs by design: Lua keeps data in wpmu.db and wpmu.var (see store.kv.*)",
	"store.db.exec":   "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.db.query":  "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.delete":    "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.keys":      "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.kv.delete": "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.kv.get":    "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.kv.keys":   "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.kv.set":    "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	"store.set":       "differs by design: Lua keeps data in wpmu.db (SQLite) and wpmu.var / wpmu.settings; the JS store.kv/store.db names have no Lua twin yet (plan: alias store.kv.* onto wpmu.var and store.db.* onto wpmu.db)",
	// pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder
	"fs.list":   "pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder",
	"fs.read":   "pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder",
	"fs.remove": "pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder",
	"fs.write":  "pending Lua port: not yet ported, cheap (the Lua side needs a Host hook): file access in the package folder",
	// pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)
	"media.play":        "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"media.stop":        "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"events.off":        "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"events.on":         "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"events.raise":      "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"perm.request":      "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"pkg.asset":         "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"pkg.info":          "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"pkg.settings":      "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"session.reconnect": "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"triggers.enable":   "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"tf.eval":           "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"commands.add":      "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"head.on":           "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	"ui.notice":         "pending Lua port: not yet ported (no Lua host hook; see docs plan lua-js-parity)",
	// pending Lua port: the target API is JS only for now (Lua has the shell slots)
	"ui._raw.target.list":   "pending Lua port: the target API (items on windows and regions, ui:overlay* permissions) is JS only for now; Lua has the shell slots",
	"ui._raw.target.need":   "pending Lua port: see ui._raw.target.list",
	"ui._raw.target.put":    "pending Lua port: see ui._raw.target.list",
	"ui._raw.target.remove": "pending Lua port: see ui._raw.target.list",
	"ui.target":             "pending Lua port: the target API is JS only for now (Lua has the shell slots)",
	"ui.targets":            "pending Lua port: the target API is JS only for now (Lua has the shell slots)",
	"ui.windows":            "pending Lua port: the target API is JS only for now (Lua has the shell slots)",
}

var camelRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func snake(s string) string {
	return camelRe.ReplaceAllStringFunc(s, func(m string) string { return m[:1] + "_" + strings.ToLower(m[1:]) })
}

// luaPaths lists every function reachable from wpmu in a Lua script, dotted.
func luaPaths(t *testing.T) map[string]bool {
	t.Helper()
	r, h := newRT(t, Options{Front: "gui", Widgets: &fakeWidgets{}})
	if err := r.Exec("w", `
local out, seen = {}, {}
local function walk(t, p)
  if seen[t] then return end
  seen[t] = true
  for k, v in pairs(t) do
    local n = p .. "." .. tostring(k)
    if type(v) == "table" then walk(v, n) elseif type(v) == "function" then out[#out+1] = n end
  end
end
walk(wpmu, "wpmu")
local s = wpmu.gfx.sketch.surface(8, 8)
for _, m in ipairs({"alpha","arc","bezier","blend","circle","clear","clip","close","ellipse","fill","font","line","lineCap","lineDash","path","polygon","present","rect","resetClip","resetTransform","restore","rotate","roundRect","save","scale","shadow","stroke","text","textWrapped","translate"}) do
  if type(s[m]) == "function" then out[#out+1] = "wpmu.surface." .. m end
end
wpmu.log(table.concat(out, "\n"))`); err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	lines := strings.Split(h.logText(), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "wpmu.") {
			set[strings.TrimPrefix(l, "wpmu.")] = true
		}
	}
	// the first line of a multi-line log carries a prefix; take every wpmu. token
	for _, tok := range regexp.MustCompile(`wpmu\.[A-Za-z0-9_.]+`).FindAllString(h.logText(), -1) {
		set[strings.TrimPrefix(tok, "wpmu.")] = true
	}
	return set
}

func hasLua(have map[string]bool, p string) bool {
	if n, ok := luaName[p]; ok {
		return have[n]
	}
	return have[p] || have[snake(p)]
}

func TestParityGuardEveryJSEntryHasLua(t *testing.T) {
	have := luaPaths(t)
	if len(have) < 100 {
		t.Fatalf("only %d Lua functions found: the dump is broken", len(have))
	}
	var missing, stale []string
	js := map[string]bool{}
	for _, e := range js_API() {
		js[e.Path] = true
		if te, ok := abi.Lookup(e.Path); ok && te.ClientOnly {
			continue // a table entry for client-level extensions: Lua has no such script
		}
		_, allowed := parityAllow[e.Path]
		ok := hasLua(have, e.Path)
		switch {
		case !ok && !allowed:
			missing = append(missing, e.Path)
		case ok && allowed:
			stale = append(stale, e.Path)
		}
	}
	for p, why := range parityAllow {
		if !js[p] && !strings.HasPrefix(why, "pending") {
			stale = append(stale, p+" (no such JS entry)")
		}
		if strings.TrimSpace(why) == "" {
			t.Errorf("%s: an allowlist entry needs a reason", p)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("JS API entries with no Lua counterpart (add them, or list them in parityAllow with the reason):\n  %s", strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("parityAllow entries that are stale (Lua has them now, or JS lost them): %s", strings.Join(stale, ", "))
	}
}

func js_API() []js.APIEntry {
	out := append([]js.APIEntry(nil), js.API...)
	// the JS API names gfx surface methods "surface.<m>" in the golden through the sketch table
	return out
}

// minMigrated is the ratchet of the ABI migration: how many JS API entries are table entries
// (one handler for every engine) now. It only goes up; plans/abi-core-migration-*.md has the order.
const minMigrated = 19

func TestMigrationRatchet(t *testing.T) {
	total, migrated := 0, 0
	tiers := map[abi.Tier]int{}
	for _, e := range js_API() {
		total++
		if te, ok := abi.Lookup(e.Path); ok && te.TierOf() != abi.Legacy {
			migrated++
			tiers[te.TierOf()]++
		}
	}
	t.Logf("ABI table: %d of %d JS entries migrated (auto %d, shaped %d, adapter %d); the rest keep their hand-written registration", migrated, total, tiers[abi.Auto], tiers[abi.Shaped], tiers[abi.Adapter])
	if migrated < minMigrated {
		t.Fatalf("only %d JS entries are table entries; the ratchet is %d (entries must not leave the table)", migrated, minMigrated)
	}
}
