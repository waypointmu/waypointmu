// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// The native window model's host wiring (16 4.9): a float dragged and resized by the window
// manager's gesture model (PanelDrag), a locked window refusing, chrome in the panels view, and
// owners' saved layouts kept on disk (wm.Options.Layouts).
func TestPanelDragAndLayouts(t *testing.T) {
	e, _ := newEngine(t)
	no := false
	var m *wm.WM
	_ = e.Do(func() {
		m = e.wmFor("w")
		if _, err := m.OpenWindow("user", wm.WindowSpec{ID: "map", Surface: wm.Float, Title: "Map", At: &wm.Point{X: "2c", Y: "2c"}, Size: wm.Size{W: "30c", H: "10c"}}, nil); err != nil {
			t.Error(err)
		}
		if _, err := m.OpenWindow("user", wm.WindowSpec{ID: "pin", Surface: wm.Float, Title: "Pin", Movable: &no, Chrome: "none", At: &wm.Point{X: "60c", Y: "25c"}, Size: wm.Size{W: "20c", H: "6c"}}, nil); err != nil {
			t.Error(err)
		}
	})
	box := func(id string) wm.Rect {
		var r wm.Rect
		_ = e.Do(func() {
			a, _ := m.Arrange(guiHead)
			for _, p := range a.Windows {
				if p.Window == id {
					r = p.Box
				}
			}
		})
		return r
	}
	b0 := box("map")
	if err := e.PanelDrag("w", "map", "title", 5, 2); err != nil {
		t.Fatal(err)
	}
	if b := box("map"); b.X != b0.X+5 || b.Y != b0.Y+2 || b.W != b0.W {
		t.Fatalf("moved %+v from %+v", b, b0)
	}
	if err := e.PanelDrag("w", "map", "se", -100, -100); err != nil {
		t.Fatal(err)
	}
	if b := box("map"); b.W != 12 || b.H != 3 {
		t.Fatalf("resize below the minimum: %+v", b)
	}
	if err := e.PanelDrag("w", "pin", "title", 5, 0); err == nil {
		t.Fatal("a window that is not movable moved")
	}
	var pv PanelsMsg
	_ = e.Do(func() { pv = panelsView("w", m) })
	for _, p := range pv.Panels {
		if p.Window == "pin" && (p.Chrome != "none" || !p.Fixed) {
			t.Fatalf("pin's chrome %+v", p)
		}
	}
	// saved layouts outlive the session
	ls := e.layoutStore("w")
	if err := ls.SaveLayout("pkg:x", "default", []byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	if b, ok, err := e.layoutStore("w").LoadLayout("pkg:x", "default"); err != nil || !ok || string(b) != `{"v":1}` {
		t.Fatalf("load %q %v %v", b, ok, err)
	}
	if _, err := os.Stat(filepath.Join(e.data, "ui-layouts")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ls.LoadLayout("pkg:x", "none"); ok || err != nil {
		t.Fatalf("missing layout: %v %v", ok, err)
	}
}

// Native Lua reaches the world's window manager (lua.Runtime.SetWM): wpmu.ui.el creates an element.
func TestLuaUIElements(t *testing.T) {
	e, r := newEngine(t)
	_ = e.Do(func() {
		_ = e.luaRuntime("w").Exec("w", `local ok, err = pcall(wpmu.ui.el.create, {kind = "label", name = "hp", text = "HP"}) wpmu.echo("el " .. tostring(ok) .. " " .. tostring(err))`)
	})
	eventually(t, r, "element created", func() bool { return r.has("el true") })
}
