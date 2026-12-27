// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import "testing"

func TestSummaryFollowsThePresentedViews(t *testing.T) {
	_, w, _ := newWorld(t, guiCaps, "", fixture())
	if s := w.Summary(); len(s.Views) != 0 || s.Layout != nil {
		t.Fatalf("in no place nothing is presented: %+v", s)
	}
	w.SetPlaces(aboard)
	s := w.Summary()
	if len(s.Views) == 0 {
		t.Fatalf("aboard, a view is presented: %+v", s)
	}
	for _, v := range s.Views {
		if v.ID == "" || v.Role == "" {
			t.Fatalf("view %+v", v)
		}
	}
	// only the game's own screen lays the client out: in the widgets and text views there is no
	// layout, so the player's widgets (chat, room) do not stand aside
	for _, view := range []string{Widgets, TextOnly} {
		if err := w.SetView(view); err != nil {
			t.Fatal(err)
		}
		if s := w.Summary(); s.Layout != nil {
			t.Fatalf("%s view: %+v", view, s)
		}
	}
	w.SetPlaces(nil)
	if s := w.Summary(); len(s.Views) != 0 {
		t.Fatalf("gone again: %+v", s)
	}
}

func TestRoleOf(t *testing.T) {
	if roleOf("map") != "map" || roleOf("vitals") != "vitals" || roleOf("bridge") != "other" {
		t.Fatal("roles")
	}
}
