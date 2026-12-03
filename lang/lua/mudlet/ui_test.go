// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

type uiSink struct{ m **Layer }

func (s uiSink) Callback(_ ui.Owner, e ui.Event) { (*s.m).UIEvent(e) }

// newUILayer is newTestLayer with a window manager behind the layer.
func newUILayer(t *testing.T) (*lua.Runtime, *Layer, *fakeHost, *wm.WM, *ui.Trees) {
	t.Helper()
	h := newFakeHost()
	home, err := vfs.NewDir(filepath.Join(t.TempDir(), "profile"), vfs.Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = home.Close() })
	var m *Layer
	trees := ui.NewTrees(ui.Options{Events: uiSink{&m}})
	w, err := wm.New(wm.Options{Trees: trees, Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	w.AttachHead(wm.HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})
	rt := lua.New(h, lua.Options{Clock: h.clock, MaxInstructions: -1})
	t.Cleanup(rt.Close)
	m = New(Options{World: "w", Dir: testLib, Home: home, UI: func() *wm.WM { return w },
		WindowSize: func() (int, int) { return 640, 384 }})
	if err := rt.Use(m); err != nil {
		t.Fatal(err)
	}
	return rt, m, h, w, trees
}

const geyserDemo = `
local box = Geyser.Container:new({name = "box", x = 0, y = 0, width = "100%", height = "100%"})
hp = Geyser.Gauge:new({name = "hp", x = "60%", y = 0, width = "40%", height = 16}, box)
hp:setValue(70, 100, "<b>HP 70/100</b>")
hp.front:setStyleSheet([[background-color: #c00000; border-radius: 3px;]])
hp.back:setStyleSheet([[background-color: #400000;]])
title = Geyser.Label:new({name = "title", x = 0, y = 0, width = "50%", height = 32,
  message = "<center>Hello</center>"}, box)
title:setStyleSheet([[background-color: rgb(0,0,80); border: 1px solid #8080ff; color: yellow;]])
clicks = 0
title:setClickCallback(function() clicks = clicks + 1 end)
chat = Geyser.MiniConsole:new({name = "chat", x = 0, y = 48, width = "50%", height = 64, color = "black"}, box)
chat:cecho("<green>[ooc]<reset> hi there\n")
`

func TestGeyserOnTheWindowManager(t *testing.T) {
	rt, m, h, w, trees := newUILayer(t)
	if err := rt.LoadString("demo", geyserDemo); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Millisecond)
	if errs := h.errors(); len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	win, err := w.Window(m.uiOwner(), mainWinID)
	if err != nil {
		t.Fatalf("no mudlet window: %v", err)
	}
	tr, ok := trees.Tree(win.Tree)
	if !ok {
		t.Fatal("no tree")
	}
	find := func(id string) *ui.Node {
		var hit *ui.Node
		var walk func(n *ui.Node)
		walk = func(n *ui.Node) {
			if string(n.ID) == id {
				hit = n
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(tr.Root)
		return hit
	}
	title := find("w:title")
	if title == nil || title.Widget != "label" || title.Props["text"] != "Hello" || title.Props["align"] != "center" {
		t.Fatalf("title %+v", title)
	}
	if st, _ := title.Props["style"].(map[string]any); st["bg"] != "#000050" || st["fg"] != "#ffff00" {
		t.Fatalf("title style %v", title.Props["style"])
	}
	if title.Layout.X != "0px" || title.Layout.W != "320px" || title.Layout.H != "32px" {
		t.Fatalf("title layout %+v", title.Layout)
	}
	front := find("w:hp_front")
	if front == nil || front.Layout.W != "179px" && front.Layout.W != "180px" {
		t.Fatalf("gauge front %+v", front)
	}
	chat := find("w:chat")
	if chat == nil || chat.Widget != "console" {
		t.Fatalf("chat %+v", chat)
	}
	b, _ := json.Marshal(chat.Props["lines"])
	if !strings.Contains(string(b), `"t":"[ooc]"`) || !strings.Contains(string(b), `"fg":"#00ff00"`) {
		t.Fatalf("chat lines %s", b)
	}

	// a click on the label runs its callback
	if err := trees.Emit(win.Tree, "w:title", "click", map[string]any{"x": 3.0, "y": 4.0}); err != nil {
		t.Fatal(err)
	}
	if v := eval(t, rt, m, "clicks"); v.String() != "1" {
		t.Fatalf("clicks %v", v)
	}

	// an update is a patch, not a new window
	run(t, rt, m, `hp:setValue(20, 100, "HP 20/100")`)
	m.SyncUI()
	win2, _ := w.Window(m.uiOwner(), mainWinID)
	if win2.Tree != win.Tree {
		t.Fatal("the window was reopened")
	}
	tr, _ = trees.Tree(win.Tree)
	if f := find("w:hp_front"); f == nil || f.Layout.W != "51px" && f.Layout.W != "52px" {
		t.Fatalf("gauge front after setValue %+v", f)
	}

	if *update {
		b, _ := json.MarshalIndent(tr.Root, "", " ")
		if err := os.WriteFile("../../../front/tui/testdata/mudlet-geyser.json", b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// unloading the script removes what it made, and the window goes with the last of it
	if got := m.Owners()["demo"]; got < 5 {
		t.Fatalf("owners %v", m.Owners())
	}
	rt.Unload("demo")
	if n := len(m.ws.wins); n != 0 {
		t.Fatalf("%d windows left after unload", n)
	}
	if _, err := w.Window(m.uiOwner(), mainWinID); err == nil {
		t.Fatal("the mudlet window stayed open")
	}
}

func TestUserWindowAndBorders(t *testing.T) {
	rt, m, h, w, trees := newUILayer(t)
	run(t, rt, m, `
setBorderTop(32)
setBorderColor(20, 20, 60)
uw = Geyser.UserWindow:new({name = "side", titleText = "Side", docked = true, dockPosition = "right"})
uw:echo("in the user window\n")
seen = {}
registerAnonymousEventHandler("sysWindowResizeEvent", function(_, w, h) seen[#seen+1] = w .. "x" .. h end)
`)
	h.advance(time.Millisecond)
	if errs := h.errors(); len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	win, err := w.Window(m.uiOwner(), userWinID("side"))
	if err != nil {
		t.Fatalf("user window: %v", err)
	}
	if win.Spec.Surface != wm.Dock || win.Spec.Dock != "right" {
		t.Fatalf("spec %+v", win.Spec)
	}
	main, err := w.Window(m.uiOwner(), mainWinID)
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := trees.Tree(main.Tree)
	root := tr.Root
	if inset, _ := root.Props["inset"].(map[string]any); inset["top"] != 32.0 || root.Props["bg"] != "#14143c" {
		t.Fatalf("layer props %v", root.Props)
	}
	if v := eval(t, rt, m, "getBorderTop()"); v.String() != "32" {
		t.Fatalf("getBorderTop %v", v)
	}
	m.opts.WindowSize = func() (int, int) { return 800, 480 }
	m.Resized()
	if v := eval(t, rt, m, "seen[#seen]"); v.String() != "800x480" {
		t.Fatalf("resize event %v", v)
	}
}
