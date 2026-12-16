//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.windowSize and mainSize: {w, h} in cells on the size head; null for no window, no head.
func TestWindowSizes(t *testing.T) {
	c := &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.AllowOnce}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { done(perm.DenyAnswer) })})
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "s-alpha"})
	if err != nil {
		t.Fatal(err)
	}
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front = c.pm, "tui"
		o.Storage = NewStores(t.TempDir()).Open
		o.WM = func(string) *wm.WM { return m }
	})
	p := perm.Principal{Kind: perm.WorldPkg, ID: "sizes", World: "alpha"}
	var r *Realm
	c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"}, func(x *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		r = x
	})
	c.loop.RunUntilIdle()
	if got := c.run(r, `wpmu.ui.mainSize()`); got != "null" {
		t.Fatalf("no head: %s", got)
	}
	m.AttachHead(wm.HeadInfo{ID: "tui", Front: "tui", W: 100, H: 30})
	if got := c.run(r, `wpmu.ui.mainSize()`); got != `{"h":30,"w":100}` {
		t.Fatalf("main size: %s", got)
	}
	if got := c.run(r, `wpmu.ui.windowSize("console")`); got != `{"h":30,"w":100}` {
		t.Fatalf("console size: %s", got)
	}
	if got := c.run(r, `wpmu.ui.windowSize("nope")`); got != "null" {
		t.Fatalf("no such window: %s", got)
	}
}
