// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

var update = flag.Bool("update", false, "rewrite the golden files")

type noCmds struct{}

func (noCmds) RunCommand(string, ui.Owner, string, map[string]ui.Value) {}

const game = ui.Owner("pkg:fs")

func nd(id, widget string, props map[string]ui.Value, kids ...*ui.Node) *ui.Node {
	n := &ui.Node{ID: ui.NodeID(id), Widget: widget, Props: props, Children: kids}
	switch widget {
	case "row", "col", "stack", "grid":
		n.Layout.Dir = widget
	case "split":
		n.Layout.Dir, _ = props["dir"].(string)
	}
	return n
}

func newWM(t testing.TB, w, h float64) (*wm.WM, *ui.Trees) {
	t.Helper()
	trees := ui.NewTrees(ui.Options{Commands: noCmds{}})
	m, err := wm.New(wm.Options{Trees: trees, Session: "s1", Events: func(wm.Event) {}})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "tui", Front: "tui", W: w, H: h})
	return m, trees
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// lcarsOps is the design's first example: an LCARS operations screen with gauges bound to ship
// data, a radar, verbs as buttons and the console below.
func lcarsOps(t testing.TB, w, h float64) *wm.WM {
	m, _ := newWM(t, w, h)
	must(t, m.SetTheme(game, "lcars"))
	s, err := m.Screen(game, "ops")
	must(t, err)
	frame := nd("f", "frame", map[string]ui.Value{
		"top":    []ui.Value{"{ship}", "GALAXY CLASS", "OPS"},
		"bottom": []ui.Value{"OPS CONSOLE", "CORE 97%"},
		"nav": []ui.Value{
			map[string]ui.Value{"label": "SENSORS", "show": "sensors"}, map[string]ui.Value{"label": "POWER", "show": "power"},
			map[string]ui.Value{"label": "TACTICAL", "show": "tactical"}, map[string]ui.Value{"label": "OPS", "show": "ops"}},
		"current": "ops", "log": true, "vars": map[string]ui.Value{"ship": "SS BOOTY KING"}})
	_, err = m.SetFrame(game, s.Name, frame)
	must(t, err)
	must(t, m.Show("", "ops"))
	root := nd("ops", "col", nil,
		nd("g", "row", nil,
			nd("hull", "gauge", map[string]ui.Value{"label": "HULL", "value": 82.0, "max": 100.0}),
			nd("shields", "gauge", map[string]ui.Value{"label": "SHIELDS", "value": 61.0, "max": 100.0})),
		nd("radar", "radar", map[string]ui.Value{"range": 100.0, "contacts": []ui.Value{
			map[string]ui.Value{"bearing": 45.0, "range": 60.0}, map[string]ui.Value{"bearing": 200.0, "range": 30.0}}}),
		nd("btns", "row", nil,
			nd("scan", "button", map[string]ui.Value{"text": "SCAN"}),
			nd("hail", "button", map[string]ui.Value{"text": "HAIL"}),
			nd("red", "button", map[string]ui.Value{"text": "RED ALERT", "tone": "alert"}),
			nd("tgt", "label", map[string]ui.Value{"text": "NO TARGET"})))
	root.Children[1].Layout.H = "1fr"
	root.Children[0].Layout.Gap = "2c"
	root.Children[2].Layout.Gap = "1c"
	win, err := m.OpenWindow(game, wm.WindowSpec{ID: "opsw", Title: "OPERATIONS", Surface: wm.Tile, Size: wm.Size{H: "50%"}}, root)
	must(t, err)
	must(t, m.Tile(game, s.Name, "column", []string{win.Spec.ID, wm.ConsoleID}))
	return m
}

// plainMUD is the second example: a plain MUD with an inventory dock on the right and a chat dock
// at the bottom around the console.
func plainMUD(t testing.TB, w, h float64) *wm.WM {
	m, _ := newWM(t, w, h)
	inv := nd("inv", "col", nil,
		nd("hp", "gauge", map[string]ui.Value{"label": "HP", "value": 34.0, "max": 120.0}),
		nd("mp", "gauge", map[string]ui.Value{"label": "MP", "value": 90.0, "max": 100.0}),
		nd("items", "list", map[string]ui.Value{"rows": []ui.Value{"a rusty sword", "3 loaves of bread", "a torch"}, "selectable": true}))
	_, err := m.OpenWindow(game, wm.WindowSpec{ID: "inv", Title: "Inventory", Surface: wm.Dock, Dock: "right", Size: wm.Size{W: "28c"}}, inv)
	must(t, err)
	chat := nd("chat", "log", map[string]ui.Value{"rows": []ui.Value{"[ooc] Ann: hi all", "[ooc] Bo: o/", "[guild] Cy: raid at 8"}})
	_, err = m.OpenWindow(game, wm.WindowSpec{ID: "chat", Title: "Chat", Surface: wm.Dock, Dock: "bottom", Size: wm.Size{H: "7c"}}, chat)
	must(t, err)
	return m
}

// objectEditor is the third example: the object editor workspace, full screen.
func objectEditor(t testing.TB, w, h float64) *wm.WM {
	m, _ := newWM(t, w, h)
	root := nd("ws", "workspace", map[string]ui.Value{"title": "Object editor"},
		nd("mb", "menubar", map[string]ui.Value{"menus": []ui.Value{"&File", "&Edit", "&Object", "&Help"}}),
		nd("body", "split", map[string]ui.Value{"dir": "row", "ratio": 0.3},
			nd("attrs", "tree", map[string]ui.Value{"nodes": []ui.Value{"#12 Sword", "DESC", "SUCC", "ON_GET"}}),
			nd("ed", "editor", map[string]ui.Value{"value": "@pemit %#=You pick up [name(me)].\n&count me=[add(v(count),1)]", "lang": "mushcode"})),
		nd("sb", "statusbar", map[string]ui.Value{"segments": []ui.Value{"#12 Sword", "ON_GET", "saved"}}))
	root.Children[0].Layout.H = "1c"
	root.Children[2].Layout.H = "1c"
	root.Children[1].Layout.H = "1fr"
	root.Children[1].Children[0].Layout.W = "30%"
	root.Children[1].Children[1].Layout.W = "1fr"
	_, err := m.OpenWindow(game, wm.WindowSpec{ID: "objed", Title: "Object editor", Surface: wm.Fullscreen}, root)
	must(t, err)
	return m
}

var examples = []struct {
	name  string
	build func(testing.TB, float64, float64) *wm.WM
}{{"lcars_ops", lcarsOps}, {"plain_mud", plainMUD}, {"object_editor", objectEditor}}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		must(t, os.MkdirAll("testdata", 0o755))
		must(t, os.WriteFile(p, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v (run with -update)", p, err)
	}
	if string(want) != got {
		t.Errorf("%s differs from golden:\n%s", p, got)
	}
}

func caps(depth, w, h int) display.Caps {
	return display.Caps{Frontend: display.TUI, Depth: depth, Cols: w, Rows: h, UTF8: true, Mouse: "sgr"}
}

var depths = []struct {
	name  string
	depth int
}{{"24", display.Depth24}, {"256", display.Depth256}, {"16", display.Depth16}, {"mono", display.DepthMono}}

func TestGoldenScreens(t *testing.T) {
	for _, ex := range examples {
		for _, sz := range [][2]int{{80, 24}, {160, 48}} {
			m := ex.build(t, float64(sz[0]), float64(sz[1]))
			sc, err := SceneFromWM(m, "tui")
			must(t, err)
			buf, _ := Compose(sc)
			size := itoa(sz[0]) + "x" + itoa(sz[1])
			golden(t, ex.name+"_"+size+".txt", buf.String())
			for _, d := range depths {
				var out bytes.Buffer
				r := NewRenderer(&out, caps(d.depth, sz[0], sz[1]))
				must(t, r.Render(sc))
				golden(t, ex.name+"_"+size+"_"+d.name+".ansi", out.String())
			}
			var rd bytes.Buffer
			c := caps(display.Depth24, sz[0], sz[1])
			c.Reader = true
			r := NewRenderer(&rd, c)
			must(t, r.Render(sc))
			golden(t, ex.name+"_"+size+"_reader.txt", rd.String())
		}
	}
}

func itoa(i int) string { return ui.Format(float64(i)) }

func TestDepthsUseTheirColourForm(t *testing.T) {
	sc, err := SceneFromWM(lcarsOps(t, 80, 24), "tui")
	must(t, err)
	render := func(d int) string {
		var out bytes.Buffer
		must(t, NewRenderer(&out, caps(d, 80, 24)).Render(sc))
		return out.String()
	}
	if s := render(display.Depth24); !strings.Contains(s, "38;2;255;153;0") {
		t.Fatal("24-bit: the LCARS primary #ff9900 as 38;2")
	}
	if s := render(display.Depth256); strings.Contains(s, "38;2;") || !strings.Contains(s, "38;5;") {
		t.Fatal("256: only 38;5 colours")
	}
	if s := render(display.Depth16); strings.Contains(s, "38;5;") || strings.Contains(s, "38;2;") {
		t.Fatal("16: only 30-37/90-97 colours")
	}
	if s := render(display.DepthMono); strings.Contains(s, ";3") && strings.Contains(s, "38;") {
		t.Fatal("mono: no colours")
	}
}

func TestRedAlertRepaintsInRed(t *testing.T) {
	m := lcarsOps(t, 80, 24)
	sc, _ := SceneFromWM(m, "tui")
	var out bytes.Buffer
	r := NewRenderer(&out, caps(display.Depth24, 80, 24))
	must(t, r.Render(sc))
	must(t, m.SetState("red"))
	sc, _ = SceneFromWM(m, "tui")
	out.Reset()
	must(t, r.Render(sc))
	if !strings.Contains(out.String(), "38;2;204;68;68") {
		t.Fatalf("red alert primary #cc4444 not written")
	}
}

func TestDamageTrackingWritesOnlyChangedCells(t *testing.T) {
	m := lcarsOps(t, 80, 24)
	sc, _ := SceneFromWM(m, "tui")
	var out bytes.Buffer
	r := NewRenderer(&out, caps(display.Depth24, 80, 24))
	must(t, r.Render(sc))
	full := r.Written
	out.Reset()
	must(t, r.Render(sc))
	if r.Written != 0 || out.Len() != 0 {
		t.Fatalf("same scene repainted %d cells (%d bytes)", r.Written, out.Len())
	}
	// one gauge changes: only its bar and percentage are written
	tree, _ := m.WindowTree("opsw")
	must(t, m.Patch(game, tree, []ui.Patch{{Op: ui.OpSetProp, Node: "hull", Prop: "value", Value: 40.0}}))
	sc, _ = SceneFromWM(m, "tui")
	must(t, r.Render(sc))
	if r.Written == 0 || r.Written > full/10 {
		t.Fatalf("one gauge update wrote %d cells (full %d)", r.Written, full)
	}
	if strings.Contains(out.String(), "\x1b[2J") {
		t.Fatal("an update must not clear the screen")
	}
}

func TestSynchronizedUpdate(t *testing.T) {
	sc, _ := SceneFromWM(plainMUD(t, 80, 24), "tui")
	var out bytes.Buffer
	c := caps(display.Depth24, 80, 24)
	c.Features.Sync = true
	must(t, NewRenderer(&out, c).Render(sc))
	s := out.String()
	if !strings.HasPrefix(s, "\x1b[?2026h") || !strings.HasSuffix(s, "\x1b[?2026l") {
		t.Fatal("frame not wrapped in mode 2026")
	}
}

func TestKeyboardNavigationAndHints(t *testing.T) {
	sc, _ := SceneFromWM(lcarsOps(t, 80, 24), "tui")
	var out bytes.Buffer
	r := NewRenderer(&out, caps(display.Depth24, 80, 24))
	must(t, r.Render(sc))
	ts := r.Targets()
	var names []string
	for _, tg := range ts {
		names = append(names, tg.Label)
	}
	got := strings.Join(names, ",")
	if !strings.Contains(got, "SENSORS") || !strings.Contains(got, "SCAN,HAIL,RED ALERT") {
		t.Fatalf("targets in keyboard order: %s", got)
	}
	tab := Event{Kind: KeyEvent, Key: KeyTab}
	for range len(ts) - 2 { // walk to SCAN
		_, err := r.Handle(tab)
		must(t, err)
	}
	f, _ := r.Focused()
	idx := 0
	for i, tg := range ts {
		if tg.Node == f.Node && tg.Widget == f.Widget {
			idx = i
		}
	}
	if idx != len(ts)-3 {
		t.Fatalf("focus after %d tabs at %d (%s)", len(ts)-2, idx, f.Label)
	}
	acts, err := r.Handle(Event{Kind: KeyEvent, Key: KeyEnter})
	must(t, err)
	if len(acts) != 1 || acts[0].Event != "click" || acts[0].Node != f.Node {
		t.Fatalf("enter activates the focused target: %+v", acts)
	}
	_, err = r.Handle(Event{Kind: KeyEvent, Key: KeyBacktab})
	must(t, err)
	if g, _ := r.Focused(); g.Node == f.Node {
		t.Fatal("shift-tab did not move back")
	}
	// Alt-; shows hints; typing a hint activates its target
	out.Reset()
	_, err = r.Handle(Event{Kind: KeyEvent, Key: KeyRune, Rune: ';', Mod: ModAlt})
	must(t, err)
	if out.Len() == 0 {
		t.Fatal("hints not drawn")
	}
	want := ts[2]
	acts, err = r.Handle(Event{Kind: KeyEvent, Key: KeyRune, Rune: rune(hintLabel(2)[0])})
	must(t, err)
	if len(acts) != 1 || acts[0].Node != want.Node || acts[0].Widget != want.Widget {
		t.Fatalf("hint %s activates %s: %+v", hintLabel(2), want.Label, acts)
	}
}

func TestWindowSwitchingKeys(t *testing.T) {
	sc, _ := SceneFromWM(plainMUD(t, 80, 24), "tui")
	r := NewRenderer(&bytes.Buffer{}, caps(display.Depth24, 80, 24))
	must(t, r.Render(sc))
	acts, err := r.Handle(Event{Kind: KeyEvent, Key: KeyF6})
	must(t, err)
	if len(acts) != 1 || acts[0].Event != "focus" || acts[0].Window == "" {
		t.Fatalf("F6 focuses a window: %+v", acts)
	}
}

func TestMouseHitTesting(t *testing.T) {
	sc, _ := SceneFromWM(lcarsOps(t, 80, 24), "tui")
	r := NewRenderer(&bytes.Buffer{}, caps(display.Depth24, 80, 24))
	must(t, r.Render(sc))
	var hail Target
	for _, tg := range r.Targets() {
		if tg.Node == "hail" {
			hail = tg
		}
	}
	if hail.Rect.W == 0 {
		t.Fatal("hail button not a target")
	}
	acts, err := r.Handle(Event{Kind: MouseEvent, Button: 1, Pressed: true, X: hail.Rect.X + 1, Y: hail.Rect.Y})
	must(t, err)
	if len(acts) != 1 || acts[0].Node != "hail" || acts[0].Event != "click" {
		t.Fatalf("click on HAIL: %+v", acts)
	}
	acts, _ = r.Handle(Event{Kind: MouseEvent, Button: 1, Pressed: false, X: hail.Rect.X + 1, Y: hail.Rect.Y})
	if len(acts) != 0 {
		t.Fatal("a release activates nothing")
	}
}

func TestWideRunesAndClipping(t *testing.T) {
	b := NewBuffer(6, 1)
	b.Clip(Rect{0, 0, 5, 1})
	n := b.Text(0, 0, 0, "日本語", Style{})
	if n != 4 || b.String() != "日本  " {
		t.Fatalf("wide runes clipped at the edge: %q used %d", b.String(), n)
	}
	b.Set(1, 0, 'x', Style{}) // over the right half of 日
	if got := b.String(); got != " x本  " {
		t.Fatalf("overwriting half a wide rune: %q", got)
	}
}

func TestHeadFollowsSnapshotAndPatches(t *testing.T) {
	m, trees := newWM(t, 80, 24)
	_, err := m.OpenWindow(game, wm.WindowSpec{ID: "side", Title: "Side", Surface: wm.Dock, Dock: "right", Size: wm.Size{W: "20c"}},
		nd("c", "col", nil, nd("hp", "gauge", map[string]ui.Value{"label": "HP", "value": 50.0}),
			nd("quaff", "button", map[string]ui.Value{"text": "Quaff"})))
	must(t, err)
	var out bytes.Buffer
	h := NewHead("tui", &out, caps(display.Depth24, 80, 24), nil)
	lay, err := LayoutFromWM(m, "tui")
	must(t, err)
	snap := trees.Snapshot("s1")
	must(t, h.Deliver([]head.Message{{Class: head.Model, Payload: snap}, {Class: head.State, Payload: lay}}))
	if !strings.Contains(out.String(), "HP") {
		t.Fatal("head did not draw the snapshot")
	}
	tree, _ := m.WindowTree("side")
	tr, _ := snap.Tree(tree)
	out.Reset()
	up := ui.Update{Tree: tree, Seq: tr.Seq + 1, Patches: []ui.Patch{{Op: ui.OpSetProp, Tree: tree, Node: "hp", Prop: "value", Value: 10.0}}}
	must(t, h.Deliver([]head.Message{{Class: head.Model, Payload: up}}))
	if !strings.Contains(out.String(), "10%") {
		t.Fatalf("patch not drawn: %q", out.String())
	}
	resynced := ""
	h.OnResync = func(tr string) { resynced = tr }
	must(t, h.Deliver([]head.Message{{Class: head.Model, Payload: ui.Update{Tree: tree, Seq: 99}}}))
	if resynced != tree {
		t.Fatal("an out-of-sequence update must ask for a resync")
	}
	var got []Activation
	h.OnActivate = func(a []Activation) { got = a }
	must(t, h.HandleInput(Event{Kind: KeyEvent, Key: KeyTab}))
	must(t, h.HandleInput(Event{Kind: KeyEvent, Key: KeyEnter}))
	if len(got) != 1 || got[0].Node != "quaff" {
		t.Fatal("input not routed")
	}
}

func BenchmarkFullRepaint(b *testing.B) {
	sc, _ := SceneFromWM(lcarsOps(b, 160, 48), "tui")
	var out bytes.Buffer
	r := NewRenderer(&out, caps(display.Depth24, 160, 48))
	b.ReportAllocs()
	for b.Loop() {
		r.Invalidate()
		out.Reset()
		if err := r.Render(sc); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkOneGaugeUpdate(b *testing.B) {
	m := lcarsOps(b, 160, 48)
	tree, _ := m.WindowTree("opsw")
	var out bytes.Buffer
	r := NewRenderer(&out, caps(display.Depth24, 160, 48))
	sc, _ := SceneFromWM(m, "tui")
	if err := r.Render(sc); err != nil {
		b.Fatal(err)
	}
	v := 0.0
	b.ReportAllocs()
	for b.Loop() {
		v = float64(int(v+7) % 100)
		if err := m.Patch(game, tree, []ui.Patch{{Op: ui.OpSetProp, Node: "hull", Prop: "value", Value: v}}); err != nil {
			b.Fatal(err)
		}
		sc, _ := SceneFromWM(m, "tui")
		out.Reset()
		if err := r.Render(sc); err != nil {
			b.Fatal(err)
		}
	}
}
