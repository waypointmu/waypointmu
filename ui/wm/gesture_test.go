// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func placement(t *testing.T, w *WM, head, id string) Placement {
	t.Helper()
	a, err := w.Arrange(head)
	if err != nil {
		t.Fatal(err)
	}
	return box(a, id)
}

func TestAdjustableLockStylesAndMenu(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "adjustable", "adj", "", map[string]ui.Value{"x": "10c", "y": "5c", "width": "30c", "height": "10c", "title": "Chat"})
	spec := func() WindowSpec { return w.windows[elWinID("adj")].Spec }
	if s := spec(); s.Chrome != "" || *s.Movable != true || *s.Resizable != true {
		t.Fatalf("unlocked: %+v", s)
	}
	var evs []string
	e.On(game, "t", "adj", "*", func(ev ElementEvent) { evs = append(evs, ev.Name) })
	for style, chrome := range map[string]string{"standard": "none", "border": "border", "full": "none", "light": "title"} {
		if err := e.Window(game, "adj", "lockStyle", style); err != nil {
			t.Fatal(err)
		}
		if err := e.Window(game, "adj", "lock", nil); err != nil {
			t.Fatal(err)
		}
		if s := spec(); s.Chrome != chrome || *s.Movable || *s.Resizable {
			t.Fatalf("locked %s: %+v", style, s)
		}
		e.Window(game, "adj", "unlock", nil)
	}
	if !slices.Contains(evs, "lock") || !slices.Contains(evs, "unlock") {
		t.Fatalf("lock events: %v", evs)
	}
	// the adjustable's own menu, picked by the user at a head
	e.Window(game, "adj", "lockStyle", "standard")
	root := treeNode(t, w, elWinID("adj"), "layer")
	if root.Props["menu"] == nil || root.On["menu"].Callback == "" {
		t.Fatalf("no adjustable menu: %+v", root)
	}
	if err := trees.Emit(w.windows[elWinID("adj")].Tree, "layer", "menu", "win:lock"); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Prop(game, "adj", "locked"); v != true {
		t.Fatal("the menu's Lock did not lock")
	}
	e.Window(game, "adj", "lockStyle", "full")
	if e.AdjustableMenu(e.els["adj"]) != nil {
		t.Fatal("a fully locked adjustable still offers its menu")
	}
	e.Window(game, "adj", "unlock", nil)
	evs = nil
	e.Window(game, "adj", "dock", "left")
	if s := spec(); s.Surface != Dock || s.Dock != "left" || !slices.Contains(evs, "attach") {
		t.Fatalf("attach: %+v %v", s, evs)
	}
	e.Window(game, "adj", "float", map[string]ui.Value{"x": 0, "y": 0})
	if s := spec(); s.Surface != Float || !slices.Contains(evs, "detach") {
		t.Fatalf("detach: %+v %v", s, evs)
	}
	e.Window(game, "adj", "minimise", nil)
	if !w.windows[elWinID("adj")].Minimised {
		t.Fatal("minimise")
	}
	e.Window(game, "adj", "restore", nil)
	mustEl(t, e, game, "window", "w2", "", map[string]ui.Value{"surface": "dock", "dock": "right"})
	if err := e.Window(game, "adj", "tab", "w2"); err != nil {
		t.Fatal(err)
	}
	if a, b := spec(), w.windows[elWinID("w2")].Spec; a.TabGroup == "" || a.TabGroup != b.TabGroup || a.Dock != "right" {
		t.Fatalf("tabbed: %+v / %+v", a, b)
	}
}

func TestHitTestAndDrag(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 100, H: 40})
	e := w.Elements()
	mustEl(t, e, game, "adjustable", "adj", "", map[string]ui.Value{"x": "20c", "y": "10c", "width": "30c", "height": "10c"})
	mustEl(t, e, game, "label", "in", "adj", map[string]ui.Value{"x": "2c", "y": "2c", "width": "5c", "height": "2c"})
	mustEl(t, e, game, "window", "side", "", map[string]ui.Value{"surface": "dock", "dock": "right", "width": "20c"})
	mustEl(t, e, game, "label", "top", "", map[string]ui.Value{"x": "0", "y": "0", "width": "4c", "height": "1c"})
	mustEl(t, e, game, "label", "ghost", "", map[string]ui.Value{"x": "5c", "y": "0", "width": "4c", "height": "1c", "clickthrough": true})
	pb := placement(t, w, "tui", elWinID("adj")).Box
	if pb != (Rect{20, 10, 30, 10}) {
		t.Fatalf("float box: %+v", pb)
	}
	zone := func(x, y float64) (string, string) {
		hits, err := w.HitTest("tui", x, y)
		if err != nil || len(hits) == 0 {
			return "", ""
		}
		return hits[0].Window + "/" + hits[0].Element, hits[0].Zone
	}
	for _, c := range []struct {
		x, y       float64
		what, zone string
	}{
		{20, 10, "el:adj/", "nw"}, {49, 19, "el:adj/", "se"}, {30, 10, "el:adj/", "title"}, {20, 15, "el:adj/", "w"},
		{49, 15, "el:adj/", "e"}, {30, 19, "el:adj/", "s"}, {23, 12.5, "el:adj/in", "body"}, {30, 15, "el:adj/", "body"},
		{80, 20, "el:side/", "divider"}, {90, 20, "el:side/", "body"},
		{1, 0, "elmain:pkg:fs/top", "body"}, {6, 0, "console/", "body"},
	} {
		what, z := zone(c.x, c.y)
		if what != c.what || z != c.zone {
			t.Errorf("(%v,%v): %s %s, want %s %s", c.x, c.y, what, z, c.what, c.zone)
		}
	}
	if at, _ := e.At("engine", "tui", 23*8, 12.5*16); !slices.Equal(at, []string{"in", "adj"}) {
		t.Fatalf("elements at: %v", at)
	}
	// move by the title, then cancel: the layout from before comes back exactly
	before := w.Profile("tui").Clone()
	d, err := w.BeginDrag("tui", 30, 10)
	if err != nil || d.Action != "move" {
		t.Fatalf("begin: %v %+v", err, d)
	}
	var moved []ElementEvent
	e.On(game, "t", "adj", "move", func(ev ElementEvent) { moved = append(moved, ev) })
	if r, err := d.Move(35, 12); err != nil || r != (Rect{25, 12, 30, 10}) {
		t.Fatalf("move: %+v %v", r, err)
	}
	if pb := placement(t, w, "tui", elWinID("adj")).Box; pb != (Rect{25, 12, 30, 10}) {
		t.Fatalf("after the move: %+v", pb)
	}
	if len(moved) == 0 {
		t.Fatal("the element did not hear its move")
	}
	d.Cancel()
	if got := w.Profile("tui"); len(got.Floats) != len(before.Floats) {
		t.Fatalf("cancel kept the move: %+v", got)
	}
	if pb := placement(t, w, "tui", elWinID("adj")).Box; pb != (Rect{20, 10, 30, 10}) {
		t.Fatalf("after cancel: %+v", pb)
	}
	// resize from the south-east corner, never below the minimum
	d, _ = w.BeginDrag("tui", 49, 19)
	if r, _ := d.Move(10, 0); r.W != minFloatW || r.H != minFloatH {
		t.Fatalf("resize clamps to the minimum: %+v", r)
	}
	if r, _ := d.Move(59, 24); r != (Rect{20, 10, 40, 15}) {
		t.Fatalf("resize: %+v", r)
	}
	d.End()
	// a dock's divider changes its depth; the world keeps its floor
	d, err = w.BeginDrag("tui", 80, 20)
	if err != nil || d.Action != "depth" {
		t.Fatalf("divider: %v %+v", err, d)
	}
	if r, _ := d.Move(70, 20); r.W != 30 {
		t.Fatalf("depth: %+v", r)
	}
	d.End()
	if pb := placement(t, w, "tui", elWinID("side")).Box; pb.W != 30 {
		t.Fatalf("dock after the drag: %+v", pb)
	}
	// its title drags it to another edge
	d, _ = w.BeginDrag("tui", 85, 0)
	if d == nil || d.Action != "redock" {
		t.Fatalf("redock: %+v", d)
	}
	d.Move(2, 20)
	if d.Target != "left" {
		t.Fatalf("target: %s", d.Target)
	}
	d.End()
	if p := placement(t, w, "tui", elWinID("side")); p.Edge != "left" {
		t.Fatalf("after the re-dock: %+v", p)
	}
}

func TestUserCloseHidesTheElement(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "window", "uw", "", nil)
	var closed bool
	e.On(game, "t", "uw", "close", func(ElementEvent) { closed = true })
	if err := w.Op("engine", elWinID("uw"), "close", nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Prop(game, "uw", "hidden"); v != true || !closed {
		t.Fatalf("hidden %v, close event %v", v, closed)
	}
	if err := e.Set(game, "uw", map[string]ui.Value{"hidden": false}); err != nil {
		t.Fatal(err)
	}
	if win := w.windows[elWinID("uw")]; win == nil || win.Hidden {
		t.Fatalf("shown again: %+v", win)
	}
}

func TestLayoutSaveAndRestore(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "adjustable", "adj", "", map[string]ui.Value{"x": "10c", "y": "5c", "width": "30c", "height": "10c", "autoSave": false})
	mustEl(t, e, game, "vbox", "box", "adj", nil)
	mustEl(t, e, game, "gauge", "hp", "box", map[string]ui.Value{"vstretch": 2})
	mustEl(t, e, game, "gauge", "mp", "box", nil)
	if err := e.SaveLayout(game, "combat", nil); err != nil {
		t.Fatal(err)
	}
	e.Window(game, "adj", "dock", "left")
	e.Window(game, "adj", "lock", nil)
	e.Set(game, "hp", map[string]ui.Value{"vstretch": nil})
	e.Move(game, "mp", "box", 0)
	var changes int
	e.On(game, "t", "", "change", func(ElementEvent) { changes++ })
	applied, ok, err := e.LoadLayout(game, "combat", false)
	if err != nil || !ok || len(applied) != 4 {
		t.Fatalf("load: %v %v %v", applied, ok, err)
	}
	if s := w.windows[elWinID("adj")].Spec; s.Surface != Float || s.At.X != "10c" || *s.Movable != true {
		t.Fatalf("restored window: %+v", s)
	}
	if v, _ := e.Prop(game, "hp", "vstretch"); v != 2.0 {
		t.Fatalf("restored vstretch: %v", v)
	}
	if kids, _ := e.Children(game, "box"); !slices.Equal(kids, []string{"hp", "mp"}) {
		t.Fatalf("restored order: %v", kids)
	}
	if _, ok, _ := e.LoadLayout(game, "nosuch", false); ok {
		t.Fatal("a missing layout loaded")
	}
	// restoring with create makes what is missing
	l, _ := e.Snapshot(game, nil)
	w.CloseOwner(game)
	if _, err := e.Restore(game, l, true); err != nil {
		t.Fatal(err)
	}
	if k, ok := e.Exists("mp"); !ok || k != "gauge" {
		t.Fatal("restore with create did not make mp")
	}
	if p, _ := e.Ancestors(game, "mp"); !slices.Equal(p, []string{"box", "adj"}) {
		t.Fatalf("mp's parents: %v", p)
	}
	// another package cannot restore into these
	if _, err := e.Restore("pkg:other", l, false); err == nil {
		t.Fatal("another package restored into game's elements")
	}
}

func TestAdjustableAutoSave(t *testing.T) {
	w, _, _, _ := newWM(t)
	e := w.Elements()
	mustEl(t, e, game, "adjustable", "a", "", map[string]ui.Value{"x": 0, "y": 0, "width": 100, "height": 100})
	e.Window(game, "a", "minimise", nil)
	b, ok, _ := w.layouts().LoadLayout(game, "default")
	if !ok || !bytesContain(b, `"minimised":true`) {
		t.Fatalf("auto-saved: %s", b)
	}
	e.Window(game, "a", "restore", nil)
	e.Set(game, "a", map[string]ui.Value{"x": 50})
	if _, _, err := e.LoadLayout(game, "", false); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.Prop(game, "a", "x"); v != "50px" {
		t.Fatalf("the last change was saved: %v", v)
	}
}

func bytesContain(b []byte, s string) bool { return strings.Contains(string(b), s) }

// A float-only window is never docked; it still floats and moves.
func TestFloatOnlyIsNotDocked(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 100, H: 40})
	mustEl(t, w.Elements(), game, "window", "pad", "", map[string]ui.Value{"surface": "float"})
	win, ok := w.windowByKey(w.PanelKey(w.windows[elWinID("pad")]))
	if !ok {
		t.Fatal("no window")
	}
	win.Spec.Dockable = ptrTo(false)
	if err := w.UserPlace("tui", w.PanelKey(win), "dock", "left"); err == nil {
		t.Fatal("docked")
	}
	if err := w.UserPlace("tui", w.PanelKey(win), "float", Rect{0.1, 0.1, 0.2, 0.2}); err != nil {
		t.Fatal(err)
	}
}
