// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// A click on an action bar button is the player's own act: what its callback sends goes out from a
// display that is not the session's primary one; what a timer of the same package sends does not.
func TestSlotClickIsTheUsersSend(t *testing.T) {
	e, _ := newEngine(t)
	const win, key = "@relay/s1", "game.example:4000 @relay"
	link := &primaryLink{}
	run := e.AttachedRunner("relay", func(rid string) string { return "@relay/" + rid })
	run.SetLink(link)
	var loaded bool
	_ = e.Do(func() {
		run.Session(key, proto.SessionInfo{ID: "s1", Name: "game", Host: "game.example", Port: 4000, State: proto.StateConnected})
		rs, err := e.jsRuntimes()
		if err != nil {
			t.Fatal(err)
		}
		src := `export function start(api) {
  wpmu.ui.bar.set("exits", {title: "Exits", items: [{id: "n", label: "North", run: () => api.send("north")}]});
  wpmu.timer.after(50, () => api.send("from a timer"));
}`
		p := perm.Principal{Kind: perm.WorldPkg, ID: "exits", World: key}
		e.sc.pm.SetManifest(p, []perm.Capability{perm.UIBar})
		_ = e.sc.pm.Grant(p, perm.UIBar, true)
		rs.World(key).Load(p, js.Package{Files: map[string]string{"main.js": src}, Entry: "main.js",
			Std: &js.PackageInfo{ID: "exits", Allowed: func(string) bool { return true }}},
			func(_ *js.Realm, err error) {
				if err != nil {
					t.Error(err)
				}
				loaded = err == nil
			})
	})
	for i := 0; i < 100 && !loaded; i++ {
		time.Sleep(10 * time.Millisecond)
		_ = e.Do(func() {})
	}
	if !loaded {
		t.Fatal("package did not load")
	}
	if b := e.Slots(win); len(b) != 1 || b[0].Items[0].Label != "North" {
		t.Fatalf("bars of the tab: %+v", b)
	}
	e.Head().Activate(win, gui.Activation{Tree: slotTree, Event: "click",
		Value: map[string]any{"package": "exits", "slot": "input.above", "entry": "exits", "item": "n"}})
	var sent bool
	_ = e.Do(func() { sent = link.got("north") })
	if !sent {
		t.Fatalf("the click's send was dropped: %v", link.sent)
	}
	// the same callback run outside a click (no typed scope) is automatic and is dropped
	_ = e.Do(func() { _ = e.sc.rs.RunSlot(key, "exits", "input.above", "exits", "n") })
	if n := len(link.sent); n != 1 {
		t.Fatalf("a bar callback outside a click sent: %v", link.sent)
	}
	time.Sleep(120 * time.Millisecond)
	_ = e.Do(func() {})
	if link.got("from a timer") {
		t.Fatalf("a timer's send went out from a secondary display: %v", link.sent)
	}
}
