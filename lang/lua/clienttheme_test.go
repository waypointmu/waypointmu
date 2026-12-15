// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui/wm"
)

func dungeonClientTheme() wm.ClientTheme {
	c := wm.ClientTheme{ID: "dungeon", Name: "Dungeon", Kind: "dark", Colors: map[string]string{}, Ansi: make([]string, 16)}
	for _, k := range wm.ClientColors {
		c.Colors[k] = "#111111"
	}
	c.Colors["accent"], c.Colors["warn"], c.Colors["panel"] = "#e8823a", "#e5b04b", "#211c19"
	for i := range c.Ansi {
		c.Ansi[i] = "#222222"
	}
	return c
}

// A package sees the client's theme through the same names as JavaScript does
// (lang/js/clienttheme_test.go), and hears about a change as the usual "theme" event.
func TestStdClientTheme(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/theme", nil, `
function start(api)
  local raw = wpmu.ui._raw
  api:log("info", "before " .. tostring(raw.wm.theme.get().client))
  raw.wm.on(function(e)
    if e.kind ~= "theme" then return end
    local t = raw.wm.theme.get()
    api:log("info", table.concat({"event", t.client.id, t.client.kind, t.client.colors.accent,
      t.roles.primary, t.roles.accent, t.roles.background, #t.client.ansi}, " "))
  end)
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	if err := g.m.SetClientTheme(dungeonClientTheme()); err != nil {
		t.Fatal(err)
	}
	if got := g.logs(); got != "before nil\nevent dungeon dark #e8823a #e8823a #e5b04b #211c19 16\n" {
		t.Fatalf("got %q", got)
	}
}
