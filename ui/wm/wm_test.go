// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

type cmds struct{ got []string }

func (c *cmds) RunCommand(_ string, _ ui.Owner, cmd string, _ map[string]ui.Value) {
	c.got = append(c.got, cmd)
}

func newWM(t *testing.T) (*WM, *ui.Trees, *cmds, *[]Event) {
	t.Helper()
	c := &cmds{}
	trees := ui.NewTrees(ui.Options{Commands: c})
	var evs []Event
	w, err := New(Options{Trees: trees, Session: "s1", Events: func(e Event) { evs = append(evs, e) },
		CanAll: func(o ui.Owner) bool { return o == "ext:admin" }})
	if err != nil {
		t.Fatal(err)
	}
	return w, trees, c, &evs
}

func node(id, widget string, props map[string]ui.Value, kids ...*ui.Node) *ui.Node {
	return &ui.Node{ID: ui.NodeID(id), Widget: widget, Props: props, Children: kids}
}

func box(a Arrangement, id string) Placement {
	for _, p := range a.Windows {
		if p.Window == id {
			return p
		}
	}
	return Placement{Window: "?"}
}

const game = ui.Owner("pkg:fs")

func TestDocksTilesAndConsole(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 100, H: 30})
	if _, err := w.OpenWindow(game, WindowSpec{ID: "side", Surface: Dock, Dock: "right", Size: Size{W: "28c"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.OpenWindow(game, WindowSpec{ID: "chat", Surface: Dock, Dock: "bottom", Size: Size{H: "8c"}}, nil); err != nil {
		t.Fatal(err)
	}
	a, err := w.Arrange("tui")
	if err != nil {
		t.Fatal(err)
	}
	if b := box(a, "side").Box; b != (Rect{72, 0, 28, 30}) {
		t.Fatalf("right dock: %+v", b)
	}
	if b := box(a, "chat").Box; b != (Rect{0, 22, 72, 8}) {
		t.Fatalf("bottom dock takes what the right dock left: %+v", b)
	}
	if b := box(a, ConsoleID).Box; b != (Rect{0, 0, 72, 22}) {
		t.Fatalf("console gets the rest: %+v", b)
	}
}

func TestDockHiddenBelowItsMinimum(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "small", Front: "tui", W: 40, H: 20})
	w.OpenWindow(game, WindowSpec{ID: "side", Surface: Dock, Dock: "right", Size: Size{W: "28c"}, Min: Size{W: "24c"}}, nil)
	a, _ := w.Arrange("small")
	if p := box(a, "side"); !p.Hidden || p.Reason != "below-min" {
		t.Fatalf("dock on a narrow terminal: %+v", p)
	}
	if p := box(a, ConsoleID); p.Hidden || p.Box.W != 40 {
		t.Fatalf("console must keep the screen: %+v", p)
	}
}

func TestTilingRootAndScreens(t *testing.T) {
	w, _, _, evs := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 160, H: 48})
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})
	s, _ := w.Screen(game, "ops")
	if err := w.Show("", "ops"); err != nil {
		t.Fatal(err)
	}
	top, _ := w.OpenWindow(game, WindowSpec{ID: "top", Surface: Tile, Size: Size{H: "45%"}}, nil)
	if err := w.Tile(game, s.Name, "column", []string{top.Spec.ID, ConsoleID}); err != nil {
		t.Fatal(err)
	}
	a, _ := w.Arrange("tui")
	if b := box(a, "top").Box; b.Y != 0 || b.H != 11 {
		t.Fatalf("45%% of 24 rows: %+v", b)
	}
	if b := box(a, ConsoleID).Box; b.Y != 11 || b.H != 13 {
		t.Fatalf("console below: %+v", b)
	}
	// each head may look at its own screen
	if err := w.Show("tui", "main"); err != nil {
		t.Fatal(err)
	}
	a, _ = w.Arrange("tui")
	if a.Screen != "main" || box(a, "top").Window != "?" {
		t.Fatalf("tui switched to main still sees ops windows: %+v", a)
	}
	if g, _ := w.Arrange("gui"); g.Screen != "ops" {
		t.Fatalf("gui left on ops: %s", g.Screen)
	}
	if len(*evs) == 0 || (*evs)[len(*evs)-1].Kind != "screen" {
		t.Fatalf("screen events: %+v", *evs)
	}
}

func TestFloatsSnapOverlayFullscreenZAndFocus(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "h", Front: "gui", W: 100, H: 40})
	a1, _ := w.OpenWindow(game, WindowSpec{ID: "f1", Surface: Float, Size: Size{W: "20c", H: "10c"}, At: &Point{X: "1c", Y: "2c"}}, nil)
	w.OpenWindow(game, WindowSpec{ID: "f2", Surface: Float, Size: Size{W: "20c", H: "10c"}, At: &Point{X: "22c", Y: "1c"}}, nil)
	a, _ := w.Arrange("h")
	if b := box(a, "f1").Box; b.X != 0 || b.Y != 0 {
		t.Fatalf("f1 should snap to the top-left corner: %+v", b)
	}
	if b := box(a, "f2").Box; b.X != 20 || b.Y != 0 {
		t.Fatalf("f2 should snap against f1's right edge: %+v", b)
	}
	if box(a, "f1").Layer != 1 || box(a, ConsoleID).Layer != 0 {
		t.Fatal("floats draw over tiles")
	}
	if err := w.Focus(game, "", a1.Spec.ID); !errors.Is(err, ErrNoFocus) {
		t.Fatalf("a game never takes the focus (19 §3.1): %v", err)
	}
	if err := w.Focus("engine", "", a1.Spec.ID); err != nil {
		t.Fatal(err)
	}
	a, _ = w.Arrange("h")
	last := a.Windows[len(a.Windows)-1]
	if last.Window != "f1" || a.Focus != "f1" {
		t.Fatalf("focus raises: last=%s focus=%s", last.Window, a.Focus)
	}
	w.OpenWindow(game, WindowSpec{ID: "dlg", Surface: Overlay}, nil)
	a, _ = w.Arrange("h")
	if p := box(a, "dlg"); p.Layer != 2 || p.Box != (Rect{20, 10, 60, 20}) {
		t.Fatalf("overlay centred 60%%x50%%: %+v", p)
	}
	w.OpenWindow(game, WindowSpec{ID: "ws", Surface: Fullscreen}, nil)
	a, _ = w.Arrange("h")
	if p := box(a, "ws"); p.Box != (Rect{0, 0, 100, 40}) || p.Hidden {
		t.Fatalf("fullscreen: %+v", p)
	}
	if p := box(a, ConsoleID); !p.Hidden || p.Reason != "covered" {
		t.Fatalf("console covered by the workspace (F2 peeks): %+v", p)
	}
}

func TestTabsMinimiseAndRestore(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "h", Front: "tui", W: 100, H: 30})
	w.OpenWindow(game, WindowSpec{ID: "chat", Surface: Dock, Dock: "bottom", Size: Size{H: "8c"}, TabGroup: "comms"}, nil)
	w.OpenWindow(game, WindowSpec{ID: "ooc", Surface: Dock, Dock: "bottom", Size: Size{H: "8c"}}, nil)
	if err := w.Op(game, "ooc", "tab", "chat"); err != nil {
		t.Fatal(err)
	}
	a, _ := w.Arrange("h")
	if p := box(a, "chat"); !p.Hidden || p.TabOf != "ooc" {
		t.Fatalf("the newer tab is in front: %+v", p)
	}
	w.Op(game, "chat", "raise", nil)
	a, _ = w.Arrange("h")
	if p := box(a, "ooc"); !p.Hidden || p.TabOf != "chat" {
		t.Fatalf("raising chat brings its tab forward: %+v", p)
	}
	w.Op(game, "chat", "minimise", nil)
	a, _ = w.Arrange("h")
	if p := box(a, "chat"); !p.Hidden || p.Reason != "minimised" {
		t.Fatalf("minimised: %+v", p)
	}
	if p := box(a, "ooc"); p.Hidden {
		t.Fatalf("its tab shows when it is minimised: %+v", p)
	}
	w.Op(game, "chat", "restore", nil)
	if a, _ = w.Arrange("h"); box(a, "chat").Reason == "minimised" {
		t.Fatal("restore")
	}
}

func TestHeadFallbackAndVariants(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 160, H: 48})
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})
	w.AttachHead(HeadInfo{ID: "reader", Front: "reader", W: 80, H: 24})
	ext := ui.Owner("ext:tools")
	w.OpenWindow(ext, WindowSpec{ID: "pop", Surface: OSWindow, Size: Size{W: "30c", H: "10c"}}, nil)
	w.OpenWindow(game, WindowSpec{ID: "chat", Surface: Dock, Dock: "bottom", Size: Size{H: "6c"},
		Variants: map[string]WindowSpec{"reader": {Surface: Tab}, "narrow": {Size: Size{H: "4c"}}}}, nil)
	g, _ := w.Arrange("gui")
	if box(g, "pop").Surface != OSWindow || box(g, "chat").Box.H != 6 {
		t.Fatalf("gui: %+v %+v", box(g, "pop"), box(g, "chat"))
	}
	tu, _ := w.Arrange("tui")
	if box(tu, "pop").Surface != Float {
		t.Fatalf("tui: window falls back to float, got %s", box(tu, "pop").Surface)
	}
	if box(tu, "chat").Box.H != 4 {
		t.Fatalf("narrow variant: %+v", box(tu, "chat"))
	}
	r, _ := w.Arrange("reader")
	if box(r, "pop").Surface != Tile || box(r, "chat").Surface != Tab {
		t.Fatalf("reader: %s %s", box(r, "pop").Surface, box(r, "chat").Surface)
	}
}

func TestGameVersusExtensionLimits(t *testing.T) {
	c := &cmds{}
	trees := ui.NewTrees(ui.Options{Commands: c})
	w, _ := New(Options{Trees: trees, Session: "s", Limits: Limits{Windows: 2, Nodes: 5, Bindings: 2}, CanAll: func(o ui.Owner) bool { return o == "ext:admin" }})
	if _, err := w.OpenWindow(game, WindowSpec{Surface: OSWindow}, nil); !errors.Is(err, ErrGameOSWin) {
		t.Fatalf("game opening an OS window: %v", err)
	}
	for _, op := range []string{"close", "minimise"} {
		if err := w.Op(game, ConsoleID, op, nil); !errors.Is(err, ErrConsole) {
			t.Fatalf("game %s console: %v", op, err)
		}
	}
	if err := w.Op(game, ConsoleID, "surface", Float); !errors.Is(err, ErrConsole) {
		t.Fatalf("game floating the console: %v", err)
	}
	mine, err := w.OpenWindow(game, WindowSpec{ID: "a"}, node("r", "stack", nil, node("x", "label", map[string]ui.Value{"text": "1"})))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Window("pkg:other", "a"); !errors.Is(err, ErrNotYours) {
		t.Fatalf("another package finding my window: %v", err)
	}
	if _, err := w.Window("ext:admin", "a"); err != nil {
		t.Fatalf("ui:all grant: %v", err)
	}
	// nodes: 2 used, 4 more would be 6 > 5
	big := node("b", "stack", nil, node("b1", "label", nil), node("b2", "label", nil), node("b3", "label", nil))
	if err := w.Patch(game, mine.Tree, []ui.Patch{{Op: ui.OpInsert, Node: "r", Sub: big, Index: -1}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("node limit: %v", err)
	}
	// bindings
	for i, prop := range []string{"text", "tip"} {
		if err := w.Bind(game, mine.Tree, "x", prop, "gmcp:Char.Name", nil); err != nil {
			t.Fatalf("binding %d: %v", i, err)
		}
	}
	if err := w.Bind(game, mine.Tree, "x", "label", "gmcp:Char.Name", nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("binding limit: %v", err)
	}
	w.OpenWindow(game, WindowSpec{ID: "b"}, nil)
	if _, err := w.OpenWindow(game, WindowSpec{ID: "c"}, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("window limit: %v", err)
	}
	if _, err := w.OpenWindow("ext:tools", WindowSpec{ID: "os", Surface: OSWindow}, nil); err != nil {
		t.Fatalf("extension OS window: %v", err)
	}
}

func TestBindingsComputedAndVerbs(t *testing.T) {
	w, trees, c, _ := newWM(t)
	root := node("r", "stack", nil,
		node("hp", "gauge", map[string]ui.Value{"value": 0.0, "label": "HP"}),
		node("go", "button", map[string]ui.Value{"text": "SCAN"}))
	root.Children[1].On = map[string]ui.Action{"click": {Command: "scan {target}", Args: map[string]ui.Value{"target": "@" + DataRoot(game) + ".ops.target"}}}
	win, err := w.OpenWindow(game, WindowSpec{ID: "ops"}, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []struct{ prop, src string }{{"value", "gmcp:Char.Vitals.hp"}, {"max", "gmcp:Char.Vitals.maxhp"}} {
		if err := w.Bind(game, win.Tree, "hp", b.prop, b.src, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Bind(game, win.Tree, "hp", "fill", "=value < max / 4 ? 'alert' : 'primary'", nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Bind(game, win.Tree, "hp", "text", "=pct(hp, maxhp) + '%'", map[string]string{"hp": "gmcp:Char.Vitals.hp", "maxhp": "gmcp:Char.Vitals.maxhp"}); err != nil {
		t.Fatal(err)
	}
	var ups []ui.Update
	trees.Subscribe(func(u ui.Update) { ups = append(ups, u) })
	if err := trees.SetData("engine", "s1", "gmcp", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": 20.0, "maxhp": 100.0}}}); err != nil {
		t.Fatal(err)
	}
	if len(ups) != 1 {
		t.Fatalf("one data change is one update per tree, got %d", len(ups))
	}
	tr, _ := trees.Tree(win.Tree)
	g := tr.Root.Children[0]
	if g.Props["value"] != 20.0 || g.Props["fill"] != "alert" || g.Props["text"] != "20%" {
		t.Fatalf("bound and computed props: %v", g.Props)
	}
	trees.SetData("engine", "s1", "gmcp", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": 80.0, "maxhp": 100.0}}})
	tr, _ = trees.Tree(win.Tree)
	if f := tr.Root.Children[0].Props["fill"]; f != "primary" {
		t.Fatalf("computed fill follows the data: %v", f)
	}
	// verbs read data at the moment of the press
	if err := w.DataSet(game, "ops.target", "kronos"); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.DataGet(game, "ops.target"); v != "kronos" {
		t.Fatalf("data get: %v", v)
	}
	if err := trees.Emit(win.Tree, "go", "click", nil); err != nil {
		t.Fatal(err)
	}
	if len(c.got) != 1 || c.got[0] != "scan kronos" {
		t.Fatalf("verb: %v", c.got)
	}
}

func TestLCARSThemeAndRedAlert(t *testing.T) {
	w, trees, _, evs := newWM(t)
	if err := w.SetTheme(game, "lcars"); err != nil {
		t.Fatal(err)
	}
	d, _ := trees.Data("s1", "theme")
	roles := d.(map[string]ui.Value)["roles"].(map[string]ui.Value)
	if roles["primary"] != "#ff9900" || roles["background"] != "#000000" {
		t.Fatalf("lcars roles: %v", roles)
	}
	if err := w.SetState("red"); err != nil {
		t.Fatal(err)
	}
	d, _ = trees.Data("s1", "theme")
	roles = d.(map[string]ui.Value)["roles"].(map[string]ui.Value)
	if roles["primary"] != "#cc4444" || d.(map[string]ui.Value)["state"] != "red" {
		t.Fatalf("red alert palette: %v", d)
	}
	last := (*evs)[len(*evs)-1]
	if last.Kind != "theme" || last.State != "red" || last.Sound != "lcars.redalert" {
		t.Fatalf("red alert event: %+v", last)
	}
	if err := w.SetState("purple"); err == nil {
		t.Fatal("unknown state accepted")
	}
	// a package's theme is kept, but the player's choice wins
	if err := w.SetTheme("user", "plain"); err != nil {
		t.Fatal(err)
	}
	if w.ThemeName() != "plain" {
		t.Fatalf("player's theme: %s", w.ThemeName())
	}
	ext := LCARS().Extend("lcars-blue", Theme{Roles: map[string]string{"primary": "#3366ff"}})
	if _, err := w.Register(game, *ext); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.ThemeByName("lcars-blue"); got.Resolved("red")["primary"] != "#cc4444" || got.Resolved("normal")["primary"] != "#3366ff" {
		t.Fatalf("extended theme: %v", got.Roles)
	}
	if _, err := w.Register(game, Theme{Name: "bad", Roles: map[string]string{"primary": "orange"}}); err == nil {
		t.Fatal("bad theme accepted")
	}
}

func TestElementVariantsPerHead(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 160, H: 48})
	w.AttachHead(HeadInfo{ID: "reader", Front: "reader", W: 80, H: 24})
	lbl := node("l", "label", map[string]ui.Value{"text": "▐ HULL ▌", "variants": map[string]ui.Value{
		"reader": map[string]ui.Value{"text": "Hull"}, "gui": map[string]ui.Value{"visible": false}}})
	w.OpenWindow(game, WindowSpec{ID: "w"}, node("r", "stack", nil, lbl))
	find := func(head string) *ui.Node {
		_, vs, _, err := w.Views(head)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vs {
			if v.Window == "w" {
				return v.Root.Children[0]
			}
		}
		t.Fatalf("%s: window w not visible", head)
		return nil
	}
	if n := find("reader"); n.Props["text"] != "Hull" {
		t.Fatalf("reader variant: %v", n.Props)
	}
	if n := find("gui"); !n.Layout.Hidden {
		t.Fatalf("gui variant hides it: %+v", n.Layout)
	}
}

func TestRenderCellsDegradesLCARS(t *testing.T) {
	w, _, _, _ := newWM(t)
	w.SetTheme(game, "lcars")
	w.AttachHead(HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})
	s, _ := w.Screen(game, "ops")
	frame := node("f", "frame", map[string]ui.Value{"top": []ui.Value{"{ship}"}, "bottom": []ui.Value{"OPS"},
		"nav": []ui.Value{map[string]ui.Value{"label": "OPS", "show": "ops"}}, "current": "ops", "log": true,
		"vars": map[string]ui.Value{"ship": "SS BOOTY KING"}})
	if _, err := w.SetFrame(game, s.Name, frame); err != nil {
		t.Fatal(err)
	}
	w.Show("", "ops")
	out, err := w.RenderCells("tui")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SS BOOTY KING", "▐ OPS", "◀▌", "[LOG - EXPAND]", "(game text)", "▀▀"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
}
