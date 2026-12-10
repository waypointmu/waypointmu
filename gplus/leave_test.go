package gplus

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// A new Player.Place replaces what was shown: a view whose place is gone is removed, another kind of
// place swaps it, and a Place that routes nowhere leaves only the text.
func TestLeavingAPlaceClearsItsView(t *testing.T) {
	_, w, _ := newWorld(t, guiCaps, "", fixture())
	views := func() []string {
		var out []string
		for _, s := range w.Model().Screens {
			out = append(out, s.View)
		}
		return out
	}
	w.SetPlaces(aboard)
	if got := views(); !slices.Equal(got, []string{"chrome"}) {
		t.Fatalf("at the console: %v", got)
	}
	// walked out: a room, aboard no ship
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "corridor"}})
	if got := views(); !slices.Equal(got, []string{"hall"}) {
		t.Fatalf("in a room: %v", got)
	}
	for _, away := range [][]gnext.Place{{{Kind: "nowhere", ID: "x"}}, {}} {
		w.SetPlaces(aboard)
		w.SetPlaces(away)
		m := w.Model()
		if len(m.Screens) != 0 || m.Presentation != TextOnly || !m.Textport.Supplied {
			t.Fatalf("%v: %d screens, %s, %+v", away, len(m.Screens), m.Presentation, m.Textport)
		}
	}
}
