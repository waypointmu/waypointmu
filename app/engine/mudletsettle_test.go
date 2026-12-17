// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// a package laid out as GUIFlex is: adjustable containers attached to every border, with labels,
// buttons and gauges in them.
const settlePkgXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001"><ScriptPackage><Script isActive="yes" isFolder="no"><name>layout</name><script>
G = G or {}
G.Right = Adjustable.Container:new({name = "G.Right", x = "-25%", y = 0, width = "25%", height = "100%", attached = "right"})
G.Left = Adjustable.Container:new({name = "G.Left", x = 0, y = 0, width = "25%", height = "100%", attached = "left"})
G.Top = Adjustable.Container:new({name = "G.Top", x = "25%", y = 0, width = "50%", height = "10%", attached = "top"})
G.Bottom = Adjustable.Container:new({name = "G.Bottom", x = "25%", y = "90%", width = "50%", height = "10%", attached = "bottom"})
G.Buttons = Geyser.HBox:new({name = "G.Buttons", x = 0, y = 0, width = "100%", height = "100%"}, G.Top)
for i = 1, 6 do Geyser.Label:new({name = "G.Button" .. i, message = "B" .. i}, G.Buttons) end
G.Gauges = Geyser.HBox:new({name = "G.Gauges", x = 0, y = 0, width = "100%", height = "100%"}, G.Bottom)
G.Health = Geyser.Gauge:new({name = "G.Health"}, G.Gauges)
G.Health:setValue(70, 100, "HP")
G.Info = Geyser.Label:new({name = "G.Info", x = 0, y = 0, width = "100%", height = "100%", message = "info"}, G.Right)
</script><eventHandlerList/></Script></ScriptPackage></MudletPackage>`

// A static layout of adjustable containers settles: once the window has said its size, the
// engine sends the window no more model patches or layouts (no redraw loop between Geyser's
// border constraints and the window's size), and saying the same size again changes nothing.
func TestMudletLayoutSettles(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
	e.SetMudletMetrics(1400, 760, 8.4, 18, 14)
	xml := filepath.Join(t.TempDir(), "settle.xml")
	if err := os.WriteFile(xml, []byte(settlePkgXML), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go answerConsents(e, stop, make(chan PkgConsent, 4))
	defer close(stop)
	if msg, err := e.PackageInstall("mud", xml, ""); err != nil {
		t.Fatalf("install: %v (%s)", err, msg)
	}
	eventually(t, r, "the layout drawn", func() bool {
		tr, ok := mudletTree(e, "mud", "mudlet")
		return ok && findNode(tr.Root, "w:G.Info") != nil
	})
	changes := func() int {
		return len(r.named("model.update")) + len(r.named("model.layout")) + len(r.named("model.snapshot"))
	}
	// what a window does: say its size whenever its pane changes (the same size every time)
	settled := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		e.SetMudletMetrics(1400, 760, 8.4, 18, 14)
		before := changes()
		time.Sleep(400 * time.Millisecond)
		if changes() == before {
			settled = true
			break
		}
	}
	if !settled {
		t.Fatal("the layout never settled")
	}
	before := changes()
	for range 5 {
		e.SetMudletMetrics(1400, 760, 8.4, 18, 14)
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	if n := changes() - before; n != 0 {
		t.Fatalf("%d model changes in a second of a static layout", n)
	}
	// a real resize is one burst, then quiet again
	e.SetMudletMetrics(1200, 700, 8.4, 18, 14)
	time.Sleep(600 * time.Millisecond)
	mid := changes()
	if mid == before {
		t.Fatal("a resize changed nothing")
	}
	time.Sleep(600 * time.Millisecond)
	if n := changes() - mid; n != 0 {
		t.Fatalf("%d model changes after a resize settled", n)
	}
}
