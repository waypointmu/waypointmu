// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// uiRig is a JS rig with the ui model, one window manager per world and the wpmu-ui library
// loaded from disk (testdata/libs: a pinned copy of waypointmu-libs/wpmu-ui/files).
type uiRig struct {
	*rig
	trees   *ui.Trees
	wms     map[string]*wm.WM
	cmds    []string
	updates []ui.Update
}

type sinkFunc func(ui.Owner, ui.Event)

func (f sinkFunc) Callback(o ui.Owner, e ui.Event) { f(o, e) }

type cmdFunc func(string, ui.Owner, string, map[string]ui.Value)

func (f cmdFunc) RunCommand(s string, o ui.Owner, c string, a map[string]ui.Value) { f(s, o, c, a) }

func newUIRig(t *testing.T) *uiRig { t.Helper(); return newUIRigWith(t, nil) }

// newUIRigWith is newUIRig with more options set by mod.
func newUIRigWith(t *testing.T, mod func(*Options)) *uiRig {
	t.Helper()
	u := &uiRig{wms: map[string]*wm.WM{}}
	u.trees = ui.NewTrees(ui.Options{
		Events: sinkFunc(func(o ui.Owner, e ui.Event) {
			world := strings.TrimPrefix(e.Session, "s-")
			u.rs.HandleUIEvent(world, o, e)
		}),
		Commands: cmdFunc(func(_ string, _ ui.Owner, c string, _ map[string]ui.Value) { u.cmds = append(u.cmds, c) }),
	})
	u.trees.Subscribe(func(up ui.Update) { u.updates = append(u.updates, up) })
	libs := os.DirFS(filepath.Join("testdata", "libs"))
	u.rig = newRig(t, func(o *Options) {
		o.UI = u.trees
		o.Session = func(w string) string { return "s-" + w }
		o.Libraries = func(id string) (fs.FS, bool) {
			sub, err := fs.Sub(libs, id)
			return sub, err == nil
		}
		o.WM = func(world string) *wm.WM {
			if m, ok := u.wms[world]; ok {
				return m
			}
			m, err := wm.New(wm.Options{Trees: u.trees, Session: "s-" + world,
				Events: func(e wm.Event) { u.rs.WMEvent(world, e) }})
			if err != nil {
				t.Fatal(err)
			}
			m.AttachHead(wm.HeadInfo{ID: "tui80", Front: "tui", W: 80, H: 24})
			m.AttachHead(wm.HeadInfo{ID: "tui160", Front: "tui", W: 160, H: 48})
			m.AttachHead(wm.HeadInfo{ID: "reader", Front: "reader", W: 80, H: 24})
			u.wms[world] = m
			return m
		}
		if mod != nil {
			mod(o)
		}
	})
	return u
}

func (u *uiRig) gmcp(world string, v map[string]ui.Value) {
	u.t.Helper()
	u.rs.o.WM(world) // the world's WM exists before data arrives
	if err := u.trees.SetData("engine", "s-"+world, "gmcp", v); err != nil {
		u.t.Fatal(err)
	}
	u.loop.RunUntilIdle()
}

// findNode returns the first node with id in any of the world's trees.
func (u *uiRig) findNode(world string, id ui.NodeID) (*ui.Node, string) {
	for _, tr := range u.trees.Snapshot("s-" + world).Trees {
		var hit *ui.Node
		var walk func(n *ui.Node)
		walk = func(n *ui.Node) {
			if n.ID == id && hit == nil {
				hit = n
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(tr.Root)
		if hit != nil {
			return hit, tr.ID
		}
	}
	return nil, ""
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", "ui", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (run go test -run %s -update)", err, t.Name())
	}
	if string(want) != got {
		t.Fatalf("%s differs from the golden; got:\n%s", name, got)
	}
}

const lcarsOps = `
export function start() {
  const { Frame, Stack, Grid, Gauge, Button, Radar, Label, verb, themes } = wpmu.ui;
  const wm = wpmu.ui.wm;
  wm.setTheme(themes.lcars);
  const ops = wm.screen("operations", s => {
    s.frame = Frame({ elbows: ["tl", "bl"], top: ["{ship}", "{class}", "{game}", "{mode}"],
                      bottom: ["OPS CONSOLE", "CORE {core}%   HULL {hull}%"],
                      nav: [ { label: "SENSORS", show: "sensors" }, { label: "POWER", show: "power" },
                             { label: "TACTICAL", show: "tactical" }, { label: "OPS", show: "operations" } ],
                      log: true }).bind("vars", "gmcp:Ship.Info");
    s.tile("column",
      wm.window({ id: "ops.top", surface: "tile", size: { h: "45%" } },
        Grid({ cols: "1fr 1fr 2fr", gap: "1c" },
          Gauge({ id: "hull", label: "HULL" }).bind("value", "gmcp:Ship.Damage.hull.cur").bind("max", "gmcp:Ship.Damage.hull.max"),
          Gauge({ id: "shields", label: "SHIELDS" }).bind("value", "gmcp:Ship.Shields.cur").bind("max", "gmcp:Ship.Shields.max"),
          Radar({ id: "radar", rings: 4, kind: "dish" }).bind("contacts", "gmcp:Space.Contacts.list")
            .on("pick", e => { wm.find("ops.target").text = "TARGET: " + e.contact.name; wpmu.ui.data.set("ops.target", e.contact.id); }),
          Stack({ dir: "row", gap: "1c" },
            Button({ id: "scan", text: "SCAN",  verb: verb("scan {target}", { target: "data:ops.target" }) }),
            Button({ id: "hail", text: "HAIL",  verb: verb("hail {target}", { target: "data:ops.target" }) }),
            Button({ id: "red", text: "RED ALERT", role: "alert", verb: verb("alert red") })),
          Label({ id: "ops.target", text: "NO TARGET" }))),
      wm.console);
  });
  wpmu.events.on("Ship.Alert", a => { wm.theme.state = a.level; });
  wm.show(ops);
}`

func TestUIExampleLCARSOps(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("fs", "ops", lcarsOps)
	u.gmcp("fs", map[string]ui.Value{
		"Ship": map[string]ui.Value{
			"Info":    map[string]ui.Value{"ship": "SS BOOTY KING", "class": "GALAXY CLASS", "game": "FSPACE", "mode": "OPS", "core": 97.0, "hull": 82.0},
			"Damage":  map[string]ui.Value{"hull": map[string]ui.Value{"cur": 82.0, "max": 100.0}},
			"Shields": map[string]ui.Value{"cur": 61.0, "max": 100.0},
		},
		"Space": map[string]ui.Value{"Contacts": map[string]ui.Value{"list": []ui.Value{
			map[string]ui.Value{"id": "kronos", "name": "IKS KRONOS"}, map[string]ui.Value{"id": "ent", "name": "USS ENTERPRISE"}}}},
	})
	if n, _ := u.findNode("fs", "hull"); n == nil || n.Props["value"] != 82.0 || n.Props["max"] != 100.0 {
		t.Fatalf("hull gauge bound to GMCP: %+v", n)
	}
	if n, _ := u.findNode("fs", "red"); n == nil || n.Props["style"].(map[string]ui.Value)["fill"] != "alert" {
		t.Fatalf("red alert button uses the alert role: %+v", n)
	}
	m := u.wms["fs"]
	if m.ThemeName() != "lcars" {
		t.Fatalf("theme %s", m.ThemeName())
	}
	golden(t, "lcars_ops_80x24.txt", render(t, m, "tui80"))
	golden(t, "lcars_ops_160x48.txt", render(t, m, "tui160"))

	// A pick on the radar: one handler, one atomic update of the window's tree.
	_, tree := u.findNode("fs", "radar")
	before := len(u.updates)
	if err := u.trees.Emit(tree, "radar", "pick", map[string]ui.Value{"id": "kronos", "name": "IKS KRONOS"}); err != nil {
		t.Fatal(err)
	}
	u.loop.RunUntilIdle()
	n := 0
	for _, up := range u.updates[before:] {
		if up.Tree == tree {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("one handler should be one update of the tree, got %d", n)
	}
	if lbl, _ := u.findNode("fs", "ops.target"); lbl.Props["text"] != "TARGET: IKS KRONOS" {
		t.Fatalf("label after pick: %v", lbl.Props)
	}
	// The verb reads the package data at the moment of the press.
	if err := u.trees.Emit(tree, "scan", "click", nil); err != nil {
		t.Fatal(err)
	}
	if len(u.cmds) != 1 || u.cmds[0] != "scan kronos" {
		t.Fatalf("verb: %v", u.cmds)
	}
	// Red alert from a game event swaps the palette everywhere.
	u.bus.Raise("s-fs", "Ship.Alert", map[string]any{"level": "red"})
	u.loop.RunUntilIdle()
	if m.State() != "red" {
		t.Fatalf("theme state: %s (logs %v)", m.State(), u.logs)
	}
	d, _ := u.trees.Data("s-fs", "theme")
	if d.(map[string]ui.Value)["roles"].(map[string]ui.Value)["primary"] != "#cc4444" {
		t.Fatalf("red palette: %v", d)
	}
}

const plainMud = `
export function start() {
  const { Stack, Label, List, Gauge, Console, computed } = wpmu.ui;
  const wm = wpmu.ui.wm;
  wm.window({ id: "side", title: "Character", surface: "dock", dock: "right", size: { w: "28c" }, min: { w: "20c" } },
    Stack({ dir: "column", gap: "1c" },
      Gauge({ id: "hp", label: "HP", style: { fill: computed("value < max / 4 ? 'alert' : 'primary'") } })
        .bind("value", "gmcp:Char.Vitals.hp").bind("max", "gmcp:Char.Vitals.maxhp"),
      Gauge({ id: "mp", label: "MP", style: { fill: "info" } })
        .bind("value", "gmcp:Char.Vitals.mp").bind("max", "gmcp:Char.Vitals.maxmp"),
      Label({ id: "room", style: { weight: "bold" } }).bind("text", "gmcp:Room.Info.name"),
      List({ id: "inv", title: "Inventory", item: "name", verbFor: "look {id}" })
        .bind("items", "gmcp:Char.Items.List.items")));
  const chat = wm.window({ id: "chat", title: "Chat", surface: "dock", dock: "bottom", size: { h: "6c" },
                           tabGroup: "comms", minimisable: true },
    Console({ id: "chat.log", scrollback: 2000 }));
  wpmu.events.on("channel", line => { wm.find("chat.log").append(line); });
  chat.variants({ reader: { surface: "tab" } });
}`

func TestUIExamplePlainMudDock(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("mud", "side", plainMud)
	u.gmcp("mud", map[string]ui.Value{
		"Char": map[string]ui.Value{
			"Vitals": map[string]ui.Value{"hp": 20.0, "maxhp": 100.0, "mp": 40.0, "maxmp": 100.0},
			"Items": map[string]ui.Value{"List": map[string]ui.Value{"items": []ui.Value{
				map[string]ui.Value{"id": "3", "name": "a rusty sword"}, map[string]ui.Value{"id": "4", "name": "3 copper coins"}}}},
		},
		"Room": map[string]ui.Value{"Info": map[string]ui.Value{"name": "The Market Square"}},
	})
	hp, tree := u.findNode("mud", "hp")
	if hp.Props["fill"] != "alert" {
		t.Fatalf("computed fill at 20/100: %v", hp.Props)
	}
	u.gmcp("mud", map[string]ui.Value{"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": 92.0, "maxhp": 100.0, "mp": 40.0, "maxmp": 100.0}}})
	if hp, _ = u.findNode("mud", "hp"); hp.Props["fill"] != "primary" {
		t.Fatalf("computed fill at 92/100: %v", hp.Props)
	}
	u.bus.Raise("s-mud", "channel", "[ooc] Ana: anyone up for the crypt run?")
	u.loop.RunUntilIdle()
	if c, _ := u.findNode("mud", "chat.log"); len(c.Props["lines"].([]ui.Value)) != 1 {
		t.Fatalf("chat append: %v (logs %v)", c.Props, u.logs)
	}
	u.gmcp("mud", map[string]ui.Value{
		"Char": map[string]ui.Value{"Vitals": map[string]ui.Value{"hp": 92.0, "maxhp": 100.0, "mp": 40.0, "maxmp": 100.0},
			"Items": map[string]ui.Value{"List": map[string]ui.Value{"items": []ui.Value{
				map[string]ui.Value{"id": "3", "name": "a rusty sword"}, map[string]ui.Value{"id": "4", "name": "3 copper coins"}}}}},
		"Room": map[string]ui.Value{"Info": map[string]ui.Value{"name": "The Market Square"}},
	})
	_, inv := u.findNode("mud", "inv")
	if err := u.trees.Emit(inv, "inv", "select", map[string]ui.Value{"id": "3", "name": "a rusty sword"}); err != nil {
		t.Fatal(err)
	}
	if len(u.cmds) != 1 || u.cmds[0] != "look 3" {
		t.Fatalf("list verb: %v", u.cmds)
	}
	_ = tree
	m := u.wms["mud"]
	a, err := m.Arrange("reader")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range a.Windows {
		if p.Window == "chat" && p.Surface != wm.Tab {
			t.Fatalf("reader gets chat as a tab, got %s", p.Surface)
		}
	}
	golden(t, "plain_mud_80x24.txt", render(t, m, "tui80"))
	golden(t, "plain_mud_160x48.txt", render(t, m, "tui160"))
}

const objectEditor = `
export function start() {
  const { Tree, Editor, Statusbar } = wpmu.ui;
  const ws = wpmu.ui.workspace({
    title: "Object Editor",
    menus: [ { label: "File", items: [ { label: "Save", key: "C-s", command: "save" },
                                       { label: "Close", key: "Esc", command: "close" } ] },
             { label: "Object", items: [ { label: "Fetch #dbref", key: "F3", command: "fetch" } ] } ],
    panes: { dir: "row", children: [
      { id: "attrs", size: "26c", element: Tree({ id: "attr.tree", items: [ { name: "DESCRIBE" }, { name: "LOCK" }, { name: "ON_OPEN" } ] }) },
      { id: "code",  size: "1fr", element: Editor({ id: "attr.code", language: "mushcode",
          value: "A tall door of [ansi(hy,brass)] stands here.\nIt is [if(hasflag(me,open),open,closed)]." }) } ] },
    status: Statusbar([ { id: "obj", text: "#12 Brass Door" }, { id: "state", text: "clean" }, { text: "F1 Help  Alt-; links" } ]),
  });
  ws.on("command", async ({ command }) => {
    if (command === "save") ws.status("state", "saved");
    if (command === "fetch") {
      const dbref = await ws.prompt("Object", "#12");
      ws.find("attr.tree").set({ items: [ { name: "DESCRIBE" }, { name: "SUCC" } ] });
      ws.status("obj", dbref);
    }
  });
  globalThis.wsTree = ws.tree;
}`

func TestUIExampleObjectEditorWorkspace(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("mush", "objedit", objectEditor)
	_, tree := u.findNode("mush", "attr.tree")
	if tree == "" {
		t.Fatal("workspace not mounted")
	}
	if err := u.trees.Emit(tree, "ws.menubar", "command", "save"); err != nil {
		t.Fatal(err)
	}
	u.loop.RunUntilIdle()
	sb, _ := u.findNode("mush", "ws.statusbar")
	segs := sb.Props["segments"].([]ui.Value)
	if segs[1].(map[string]ui.Value)["text"] != "saved" {
		t.Fatalf("status after save: %v (logs %v)", segs, u.logs)
	}
	tr, _ := u.trees.Tree(tree)
	for _, size := range [][2]int{{80, 24}, {160, 48}} {
		out, err := wm.RenderTree(tr.Root, size[0], size[1], "tui", false)
		if err != nil {
			t.Fatal(err)
		}
		golden(t, "object_editor_"+itoa(size[0])+"x"+itoa(size[1])+".txt", out)
	}
}

// TestUILibraryShape records the public wpmu.ui surface the wpmu-ui library installs, with
// core.APIVersion (the API-shape golden covers the host functions; this covers the library).
func TestUILibraryShape(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("w", "shape", `export function start() {
  const keys = (o) => Object.keys(o).filter(k => k !== "_raw").sort();
  const proto = (c) => Object.getOwnPropertyNames(c.prototype).filter(k => k !== "constructor" && !k.startsWith("_")).sort();
  wpmu.events.raise("shape", JSON.stringify({ ui: keys(wpmu.ui),
    Element: proto(wpmu.ui.Element), Container: proto(wpmu.ui.Container), Window: proto(wpmu.ui.Window),
    Screen: proto(wpmu.ui.Screen), Theme: proto(wpmu.ui.Theme), WindowManager: proto(wpmu.ui.WindowManager) }));
}`)
	got, ok := u.bus.find("shape")
	if !ok {
		t.Fatalf("no shape (logs %v)", u.logs)
	}
	golden(t, "library_shape.json", got.args[0].(string)+"\n")
}

func render(t *testing.T, m *wm.WM, head string) string {
	t.Helper()
	out, err := m.RenderCells(head)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }
