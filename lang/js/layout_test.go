//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// layoutRig is a clientRig with window managers per world and a layouts folder.
type layoutRig struct {
	*clientRig
	dir string
	wms map[string]*wm.WM
}

func newLayoutRig(t *testing.T) *layoutRig {
	l := &layoutRig{dir: t.TempDir(), wms: map[string]*wm.WM{}}
	l.clientRig = &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.AllowOnce}
	l.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { done(perm.DenyAnswer) })})
	trees := ui.NewTrees(ui.Options{})
	l.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front = l.pm, "gui"
		o.Storage = NewStores(t.TempDir()).Open
		o.LayoutsPath = func(w string) string { return wm.LayoutPath(l.dir, w) }
		o.WM = func(w string) *wm.WM {
			if m := l.wms[w]; m != nil {
				return m
			}
			m, err := wm.New(wm.Options{Trees: trees, Session: "s-" + w})
			if err != nil {
				t.Fatal(err)
			}
			m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
			l.wms[w] = m
			return m
		}
	})
	return l
}

func (l *layoutRig) worldPkg(world, id, src string, caps ...perm.Capability) *Realm {
	l.t.Helper()
	p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: world}
	l.pm.SetManifest(p, caps)
	for _, c := range caps {
		if err := l.pm.Grant(p, c, true); err != nil {
			l.t.Fatal(err)
		}
	}
	var realm *Realm
	var lerr error
	l.rs.World(world).Load(p, Package{Files: map[string]string{"main.js": src}, Entry: "main.js"}, func(r *Realm, err error) { realm, lerr = r, err })
	l.loop.RunUntilIdle()
	if lerr != nil {
		l.t.Fatal(lerr)
	}
	return realm
}

func TestLayoutSaveLoadListRemoveExport(t *testing.T) {
	l := newLayoutRig(t)
	r := l.worldPkg("alpha", "lay", `export function start() {}`, perm.UILayout)
	m := l.rs.o.WM("alpha")
	m.Profile("gui").DockTo("pkg:x/map", "left", wm.Depth{})
	if got := l.run(r, `wpmu.ui.layouts.save("combat")`); got != "null" {
		t.Fatal(got)
	}
	m.Profile("gui").DockTo("pkg:x/map", "right", wm.Depth{})
	if got := l.run(r, `wpmu.ui.layouts.list()`); got != `["combat"]` {
		t.Fatal(got)
	}
	l.bus.got = nil
	if got := l.run(r, `wpmu.ui.layouts.load("combat")`); got != "null" {
		t.Fatal(got)
	}
	if e := m.Profile("gui").Edges["left"]; e == nil || len(e.Slots) == 0 {
		t.Fatalf("combat not applied: %+v", m.Profile("gui"))
	}
	// remembered for later: the automatic profile of the world holds it now
	if p := wm.LoadProfile(wm.LayoutPath(l.dir, "alpha"), wm.DefaultProfile, "gui"); p.Edges["left"] == nil {
		t.Fatal("not remembered in the default profile")
	}
	doc := l.run(r, `wpmu.ui.layouts.export("combat")`)
	if !strings.Contains(doc, `"combat"`) {
		t.Fatal(doc)
	}
	if got := l.run(r, `wpmu.ui.layouts.remove("combat")`); got != "null" {
		t.Fatal(got)
	}
	if got := l.run(r, `wpmu.ui.layouts.list()`); got != `[]` {
		t.Fatal(got)
	}
	if got := l.run(r, `wpmu.ui.layouts.import(`+doc+`)`); got != `["combat"]` {
		t.Fatal(got)
	}
	if got := l.run(r, `wpmu.ui.layouts.import(JSON.stringify(`+doc+`))`); got != `["combat"]` {
		t.Fatalf("text import: %s", got)
	}
}

func TestLayoutPermissionsAndNaming(t *testing.T) {
	l := newLayoutRig(t)
	none := l.worldPkg("alpha", "nolay", `export function start() {}`)
	if got := l.run(none, `wpmu.ui.layouts.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:layout: %s", got)
	}
	r := l.worldPkg("alpha", "lay", `export function start() {}`, perm.UILayout)
	if got := l.run(r, `wpmu.ui.layouts.list({world: "beta"})`); !strings.Contains(got, "own world only") {
		t.Fatalf("world package naming another world: %s", got)
	}
	for _, bad := range []string{`""`, `"default"`, `"a/b"`, `"..x"`, `"x".repeat(65)`, `" x"`, `"a\u0000b"`} {
		if got := l.run(r, `wpmu.ui.layouts.save(`+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("save(%s): %s", bad, got)
		}
	}
	// a client-level extension: unofficial or without ui:worlds is refused; official names the world
	un := l.extension(false, "third/party", `export function start() {}`, perm.UILayout, perm.UIWorlds)
	if got := l.run(un, `wpmu.ui.layouts.list({world: "alpha"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("unofficial extension: %s", got)
	}
	noWorlds := l.extension(true, "waypointmu/a", `export function start() {}`, perm.UILayout)
	if got := l.run(noWorlds, `wpmu.ui.layouts.list({world: "alpha"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:worlds: %s", got)
	}
	ok := l.extension(true, "waypointmu/favlayouts", `export function start() {}`, perm.UILayout, perm.UIWorlds)
	if got := l.run(ok, `wpmu.ui.layouts.list()`); !strings.Contains(got, "names the world") {
		t.Fatalf("no world: %s", got)
	}
	l.rs.o.WM("beta").Profile("gui").DockTo("pkg:x/y", "top", wm.Depth{})
	if got := l.run(ok, `wpmu.ui.layouts.save("night", {world: "beta"})`); got != "null" {
		t.Fatal(got)
	}
	if got := l.run(ok, `wpmu.ui.layouts.list({world: "beta"})`); got != `["night"]` {
		t.Fatal(got)
	}
	if got := l.run(ok, `wpmu.ui.layouts.load("night", {world: "alpha"})`); !strings.Contains(got, "no saved layout") {
		t.Fatalf("other world's layout: %s", got)
	}
	// a world not opened yet: the file alone changes
	if got := l.run(ok, `wpmu.ui.layouts.load("night", {world: "beta"})`); got != "null" {
		t.Fatal(got)
	}
}

func TestLayoutChangedEvent(t *testing.T) {
	l := newLayoutRig(t)
	r := l.worldPkg("alpha", "lay", `export function start() { wpmu.events.on("layout.changed", (e) => wpmu.events.raise("seen", e.world, e.name, e.op)); }`, perm.UILayout)
	l.run(r, `wpmu.ui.layouts.save("a")`)
	got, ok := l.bus.find("seen")
	if !ok || got.args[0] != "alpha" || got.args[1] != "a" || got.args[2] != "save" {
		t.Fatalf("event: %v %v", ok, got)
	}
}

// Garbage imports never panic or write a file with bad content.
func TestLayoutImportGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	rnd := rand.New(rand.NewSource(1))
	good := `{"version":1,"world":"w","profiles":{"x":{"gui":{"edges":{"left":{"depth":{"frac":0.2},"slots":[{"fr":1,"tabs":["a"]}]}}}}}}`
	cases := []string{"", "null", "[]", "{}", "{", `{"version":2}`, `{"version":1,"profiles":{}}`,
		`{"version":1,"profiles":{"default":{"gui":{}}}}`, `{"version":1,"profiles":{"../x":{"gui":{}}}}`,
		`{"version":1,"profiles":{"x":{"nope":{}}}}`, `{"version":1,"profiles":{"x":{"gui":{"edges":{"up":{}}}}}}`,
		`{"version":1,"profiles":{"x":{"gui":{"edges":{"left":{"depth":{"frac":9}}}}}}}`,
		`{"version":1,"profiles":{"x":{"gui":{"floats":[{"key":""}]}}}}`,
		strings.Repeat("a", wm.MaxLayoutImport+1), strings.Repeat("[", 100000)}
	for i := 0; i < 300; i++ {
		b := []byte(good)
		for j := 0; j < 1+rnd.Intn(4); j++ {
			b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
		}
		cases = append(cases, string(b))
	}
	for _, c := range cases {
		names, err := wm.ImportLayoutData(path, "w", []byte(c))
		if err == nil {
			// whatever was accepted validates and names are legal
			for _, n := range names {
				if wm.CheckLayoutName(n) != nil {
					t.Fatalf("accepted name %q from %q", n, c)
				}
			}
		}
	}
	if _, err := wm.ImportLayoutData(path, "w", []byte(good)); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"x"`) {
		t.Fatalf("good import not stored: %v", err)
	}
}
