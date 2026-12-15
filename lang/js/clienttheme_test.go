// SPDX-License-Identifier: GPL-3.0-or-later

package js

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

// The same as lang/lua/clienttheme_test.go, in JavaScript: same names, same values, same event.
func TestUIClientTheme(t *testing.T) {
	u := newUIRig(t)
	m := u.rs.o.WM("fs")
	u.mustLoad("fs", "themed", `
export function start() {
  const raw = wpmu.ui._raw;
  const seen = [ "before " + (raw.wm.theme.get().client == null ? "nil" : "set") ];
  raw.wm.data.set("seen", seen.join("\n"));
  raw.wm.on(e => {
    if (e.kind !== "theme") return;
    const t = raw.wm.theme.get();
    seen.push(["event", t.client.id, t.client.kind, t.client.colors.accent,
      t.roles.primary, t.roles.accent, t.roles.background, t.client.ansi.length].join(" "));
    raw.wm.data.set("seen", seen.join("\n"));
  });
}`)
	if err := m.SetClientTheme(dungeonClientTheme()); err != nil {
		t.Fatal(err)
	}
	u.loop.RunUntilIdle()
	got, _ := m.DataGet("pkg:themed", "seen")
	if got != "before nil\nevent dungeon dark #e8823a #e8823a #e5b04b #211c19 16" {
		t.Fatalf("got %q", got)
	}
}
