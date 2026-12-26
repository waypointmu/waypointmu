//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.arrangement: get and set of a world's placement, the permission, and whose world.
func TestArrangementAPI(t *testing.T) {
	dir := t.TempDir()
	c := &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.AllowOnce}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { done(perm.DenyAnswer) })})
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "s-alpha"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
	var offered []string
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front = c.pm, "gui"
		o.Storage = NewStores(t.TempDir()).Open
		o.ArrangementPath = func(w string) string { return wm.LayoutPath(dir, w) }
		o.WM = func(string) *wm.WM { return m }
		o.ArrangementDefault = func(world, owner string, a []byte) (bool, error) {
			offered = append(offered, world+" "+owner+" "+string(a))
			return false, nil
		}
	})
	load := func(id string, caps ...perm.Capability) *Realm {
		p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: "alpha"}
		c.pm.SetManifest(p, caps)
		for _, k := range caps {
			if err := c.pm.Grant(p, k, true); err != nil {
				t.Fatal(err)
			}
		}
		var realm *Realm
		c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"}, func(r *Realm, err error) {
			if err != nil {
				t.Fatal(err)
			}
			realm = r
		})
		c.loop.RunUntilIdle()
		return realm
	}
	none := load("none")
	if got := c.run(none, `wpmu.ui.arrangement.get()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:arrangement: %s", got)
	}
	r := load("arr", perm.UIArrangement)
	m.Profile("gui").DockTo("pkg:x/map", "left", wm.Depth{})
	doc := c.run(r, `wpmu.ui.arrangement.get()`)
	if !strings.Contains(doc, `"pkg:x/map"`) || !strings.Contains(doc, `"left"`) {
		t.Fatal(doc)
	}
	if got := c.run(r, `wpmu.ui.arrangement.set({})`); got != "true" {
		t.Fatal(got)
	}
	if len(m.Profile("gui").Edges) != 0 {
		t.Fatal("set({}) left docks")
	}
	if got := c.run(r, `wpmu.ui.arrangement.set(`+doc+`)`); got != "true" {
		t.Fatal(got)
	}
	if e := m.Profile("gui").Edges["left"]; e == nil || len(e.Slots) == 0 {
		t.Fatalf("not applied: %+v", m.Profile("gui"))
	}
	if p := wm.LoadProfile(wm.LayoutPath(dir, "alpha"), wm.DefaultProfile, "gui"); p.Edges["left"] == nil {
		t.Fatal("not kept")
	}
	if got := c.run(r, `wpmu.ui.arrangement.set({edges: {middle: {}}})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("a bad edge: %s", got)
	}
	if got := c.run(r, `wpmu.ui.arrangement.set({widgets: {root: {kind: "text"}}}, {default: true})`); got != "false" || len(offered) != 1 || !strings.HasPrefix(offered[0], `alpha pkg:arr {"widgets"`) {
		t.Fatalf("a default: %s %q", got, offered)
	}
	if got := c.run(r, `wpmu.ui.arrangement.get({world: "beta"})`); !strings.Contains(got, "own world only") {
		t.Fatalf("another world: %s", got)
	}
	if got := c.run(r, `wpmu.ui.arrangement.legacy()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("legacy from a world package: %s", got)
	}
	if got := c.run(r, `typeof wpmu.ui.layouts`); got != `"undefined"` {
		t.Fatalf("wpmu.ui.layouts is still there: %s", got)
	}
}
