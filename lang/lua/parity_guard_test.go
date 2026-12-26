// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"fmt"
	"github.com/waypointmu/waypointmu/abi"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/lang/js"
)

// The parity guard: every entry of the JS API (js.API) must be in the table (abi/) and have an
// equivalent in Lua: the same path, the same path in snake_case, its LuaPath, or the table's NoLua
// reason (client-level only, differs by design, pending port). A stale NoLua
// (Lua has the entry now) fails too, so the reasons only shrink.

var camelRe = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func snake(s string) string {
	return camelRe.ReplaceAllStringFunc(s, func(m string) string { return m[:1] + "_" + strings.ToLower(m[1:]) })
}

// luaPaths lists every function reachable from wpmu in a Lua script, dotted.
func luaPaths(t *testing.T) map[string]bool {
	t.Helper()
	r, h := newRT(t, Options{Front: "gui", Widgets: &fakeWidgets{}})
	var globals strings.Builder // Global entries: the same paths, outside wpmu
	for _, ns := range abi.GlobalNamespaces() {
		fmt.Fprintf(&globals, "walk(%s, \"wpmu.%s\")\n", ns, ns)
	}
	if err := r.Exec("w", `
local out, seen = {}, {}
local function walk(t, p)
  if seen[t] then return end
  seen[t] = true
  for k, v in pairs(t) do
    local n = p .. "." .. tostring(k)
    if type(v) == "table" then
      local mt = getmetatable(v)
      if mt and mt.__call then out[#out+1] = n end -- a callable namespace is also a function
      walk(v, n)
    elseif type(v) == "function" then out[#out+1] = n end
  end
end
walk(wpmu, "wpmu")
`+globals.String()+`local s = wpmu.gfx.sketch.surface(8, 8)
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

// hasLua reports whether the Lua twin of the table entry exists (same path, LuaPath, or snake case).
func hasLua(have map[string]bool, e *abi.Entry) bool {
	if e.LuaPath != "" {
		return have[e.LuaPath]
	}
	return have[e.Path] || have[snake(e.Path)]
}

func TestParityGuardEveryJSEntryHasLua(t *testing.T) {
	have := luaPaths(t)
	if len(have) < 100 {
		t.Fatalf("only %d Lua functions found: the dump is broken", len(have))
	}
	var missing, stale []string
	for _, e := range js_API() {
		te, ok := abi.Lookup(e.Path)
		if !ok {
			t.Errorf("%s: a JS entry that is not in the table (abi/): add it there", e.Path)
			continue
		}
		if te.ClientOnly {
			continue // for client-level extensions: Lua has no such script
		}
		ok = hasLua(have, te)
		switch {
		case !ok && te.NoLua == "":
			missing = append(missing, e.Path)
		case ok && te.NoLua != "":
			stale = append(stale, e.Path)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 {
		t.Errorf("JS API entries with no Lua counterpart and no NoLua reason in the table:\n  %s", strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("table entries whose NoLua reason is stale (Lua has them now): %s", strings.Join(stale, ", "))
	}
}

// minMigrated is the ratchet of the ABI migration: how many JS API entries are table entries
// (one handler for every engine) now. It only goes up; plans/abi-core-migration-*.md has the order.
const minMigrated = 273

func TestMigrationRatchet(t *testing.T) {
	total, migrated := 0, 0
	tiers := map[abi.Tier]int{}
	for _, e := range js_API() {
		total++
		if te, ok := abi.Lookup(e.Path); ok {
			tiers[te.TierOf()]++
			if te.TierOf() != abi.Native {
				migrated++
			}
		}
	}
	t.Logf("ABI table: %d of %d JS entries in the table with one handler or a shared adapter (auto %d, shaped %d, adapter %d); %d are native (each engine's own, contract and forms recorded)", migrated, total, tiers[abi.Auto], tiers[abi.Shaped], tiers[abi.Adapter], tiers[abi.Native])
	if migrated < minMigrated {
		t.Fatalf("only %d JS entries are table entries; the ratchet is %d (entries must not leave the table)", migrated, minMigrated)
	}
}

func js_API() []js.APIEntry { return append([]js.APIEntry(nil), js.API...) }
