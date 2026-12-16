package wm

import "testing"

// waypoint-mapper opens {dock: "right"} with no surface; as a tile it took half the game text and no layout's edge
// could place it.
func TestAWindowThatNamesAnEdgeIsDocked(t *testing.T) {
	for _, c := range []struct {
		spec WindowSpec
		want Surface
	}{
		{WindowSpec{ID: "a", Dock: "right"}, Dock},
		{WindowSpec{ID: "b", Dock: "top"}, Dock},
		{WindowSpec{ID: "c"}, Tile},
		{WindowSpec{ID: "d", Surface: Tile, Dock: "right"}, Tile},
		{WindowSpec{ID: "e", Surface: Float, Dock: "right"}, Float},
	} {
		w, _, _, _ := newWM(t)
		win, err := w.OpenWindow(game, c.spec, nil)
		if err != nil {
			t.Fatalf("%+v: %v", c.spec, err)
		}
		if win.Spec.Surface != c.want {
			t.Errorf("surface %q dock %q opened as %s, want %s", c.spec.Surface, c.spec.Dock, win.Spec.Surface, c.want)
		}
	}
}
