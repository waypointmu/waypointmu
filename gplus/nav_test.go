// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// Nav and show reach only what the places the player has now route (SPEC.3 3.2.20).
func TestNavIsWhereThePlayerIs(t *testing.T) {
	files := fixture()
	files["gmcp.xml"] = `<gmcp format="1">
	  <routes>
	    <route kind="ship" view="chrome" region="chrome"/>
	    <route kind="ship" view="deck"/>
	    <route kind="console" id="helm" view="helm" priority="2"/>
	    <route kind="console" id="tactical" view="tactical" priority="3"/>
	    <route kind="console" id="science" view="science"/>
	    <route kind="room" view="corridor"/>
	    <route kind="room" id="sickbay" view="medical"/>
	  </routes>
	  <views>` + func() (out string) {
		for _, v := range []string{"chrome", "deck", "helm", "tactical", "science", "corridor", "medical", "unrouted"} {
			out += `<view name="` + v + `"><layout file="layouts/floor.layout.xml" requires=""/></view>`
		}
		return out
	}() + `</views></gmcp>`
	_, w, _ := newWorld(t, guiCaps, "", files)
	names := func() (out []string) {
		for _, n := range w.Model().Nav {
			out = append(out, n.Name)
		}
		doc, _ := w.Local("dev/example/ship", NavPackage)
		if rows := doc.(map[string]any)["views"].([]any); len(rows) != len(out) {
			t.Error("the Nav data differs from the tabs", rows, out)
		}
		return out
	}
	for _, c := range []struct {
		places []gnext.Place
		want   []string
	}{
		{nil, nil},
		{[]gnext.Place{{Kind: "console", ID: "science"}}, []string{"science"}},
		// a console with two functions, aboard a ship
		{[]gnext.Place{{Kind: "ship", ID: "bk"}, {Kind: "console", ID: "helm"}, {Kind: "console", ID: "tactical"}}, []string{"deck", "helm", "tactical"}},
		// a route for the room's id replaces the one for any room
		{[]gnext.Place{{Kind: "room", ID: "sickbay"}}, []string{"medical"}},
		{[]gnext.Place{{Kind: "room", ID: "hall"}}, []string{"corridor"}},
	} {
		w.SetPlaces(c.places)
		if got := names(); !slices.Equal(got, c.want) {
			t.Errorf("at %v: %v, want %v", c.places, got, c.want)
		}
		for _, v := range []string{"deck", "helm", "tactical", "science", "corridor", "medical", "unrouted", "chrome"} {
			if err := w.ShowView("dev/example/ship", "", v); (err == nil) != slices.Contains(c.want, v) {
				t.Errorf("at %v: show %s: %v", c.places, v, err)
			}
		}
	}
}
