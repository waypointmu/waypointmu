package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func TestApplyClientThemePerWorld(t *testing.T) {
	mk := func(id string) wm.ClientTheme {
		c := wm.ClientTheme{ID: id, Name: id, Kind: "dark", Colors: map[string]string{}, Ansi: make([]string, 16)}
		for _, k := range wm.ClientColors {
			c.Colors[k] = "#123456"
		}
		for i := range c.Ansi {
			c.Ansi[i] = "#123456"
		}
		return c
	}
	e := &Engine{}
	e.clientTheme = clientThemes{def: mk("dark"), byWorld: map[string]wm.ClientTheme{"keep": mk("dungeon")}}
	trees := ui.NewTrees(ui.Options{})
	for world, want := range map[string]string{"keep": "dungeon", "other": "dark"} {
		seen := ""
		m, err := wm.New(wm.Options{Trees: trees, Session: world})
		if err != nil {
			t.Fatal(err)
		}
		m.Listen(func(ev wm.Event) { seen = ev.Kind })
		e.applyClientTheme(world, m)
		data, _ := trees.Data(world, "theme")
		got := data.(map[string]ui.Value)["client"].(map[string]any)["id"]
		if got != want || seen != "theme" {
			t.Fatalf("%s: client %v (want %s), event %q", world, got, want, seen)
		}
	}
}
