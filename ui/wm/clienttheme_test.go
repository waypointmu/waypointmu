// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestSetClientTheme(t *testing.T) {
	trees := ui.NewTrees(ui.Options{})
	events := 0
	w, err := New(Options{Trees: trees, Session: "w", Events: func(e Event) {
		if e.Kind == "theme" {
			events++
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := ClientTheme{ID: "parchment", Name: "Parchment", Kind: "light", Colors: map[string]string{}, Ansi: make([]string, 16)}
	for _, k := range ClientColors {
		c.Colors[k] = "#101010"
	}
	for i := range c.Ansi {
		c.Ansi[i] = "#202020"
	}
	c.Colors["accent"], c.Colors["link"] = "#0d6b66", "#0b5f8a"
	if err := w.SetClientTheme(c); err != nil {
		t.Fatal(err)
	}
	if r := w.Theme().Roles; r["primary"] != "#0d6b66" || r["info"] != "#0b5f8a" || len(r) != len(Roles) {
		t.Fatalf("roles %v", r)
	}
	if err := w.SetClientTheme(c); err != nil || events != 1 {
		t.Fatalf("the same theme again: err %v, %d events", err, events)
	}
	// a theme a package or the player chose keeps its own colours
	if err := w.SetTheme("user", "lcars"); err != nil {
		t.Fatal(err)
	}
	c.Colors["accent"] = "#abcdef"
	if err := w.SetClientTheme(c); err != nil {
		t.Fatal(err)
	}
	if w.Theme().Roles["primary"] != "#ff9900" {
		t.Fatalf("lcars was recoloured: %v", w.Theme().Roles)
	}
	c.Colors["ok"] = "green"
	if err := w.SetClientTheme(c); err == nil {
		t.Fatal("a bad colour was accepted")
	}
}

// The palette the game's text uses, the theme's own, and the mode travel with the client theme; a change of mode alone is a change.
func TestClientThemeOutputColours(t *testing.T) {
	w, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	c := ClientTheme{ID: "dark", Name: "Dark", Kind: "dark", Colors: map[string]string{}, Ansi: make([]string, 16), ThemeAnsi: make([]string, 16), OutputColours: "game"}
	for _, k := range ClientColors {
		c.Colors[k] = "#101010"
	}
	for i := range c.Ansi {
		c.Ansi[i], c.ThemeAnsi[i] = "#cd0000", "#aa5500"
	}
	if err := w.SetClientTheme(c); err != nil {
		t.Fatal(err)
	}
	v := w.client.value()
	if v["outputColours"] != "game" || v["themeAnsi"] == nil || v["ansi"].([]any)[1] != "#cd0000" {
		t.Fatalf("value %v", v)
	}
	c.OutputColours = "theme"
	copy(c.Ansi, c.ThemeAnsi)
	if err := w.SetClientTheme(c); err != nil || w.client.OutputColours != "theme" || w.client.Ansi[0] != "#aa5500" {
		t.Fatalf("mode change not taken: %v %+v", err, w.client)
	}
	c.ThemeAnsi = c.ThemeAnsi[:3]
	if c.Validate() == nil {
		t.Fatal("a short themeAnsi validated")
	}
	old := ClientTheme{ID: "x", Name: "x", Kind: "dark", Colors: c.Colors, Ansi: c.Ansi}
	if v := old.value(); v["outputColours"] != "game" || v["themeAnsi"] != nil {
		t.Fatalf("a host from before: %v", v)
	}
}
