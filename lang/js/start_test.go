//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/perm"
)

// The start contract: start(gnext) with gnext.package.id and gnext.world; the deprecated start(ctx)
// fields stay on gnext (ctx, pkg); gnext.subscribe accepts only the installed manifest's list.

// A package started with start(gnext) reads gnext.package.id and gnext.world.
func TestStartReceivesGNext(t *testing.T) {
	g := newRig(t, nil)
	_, err := g.load("w", "nexus", map[string]string{"main.js": `export function start(gnext) {
  wpmu.events.raise("start", gnext.package.id, gnext.world, typeof gnext.data, gnext.ctx.pkg.id);
}`})
	if err != nil {
		t.Fatalf("load: %v; logs %v", err, g.logs)
	}
	r, ok := g.bus.find("start")
	if !ok {
		t.Fatalf("start did not run; logs %v", g.logs)
	}
	if r.args[0] != "nexus" || r.args[1] != "w" || r.args[2] != "function" || r.args[3] != "nexus" {
		t.Fatalf("start(gnext) saw %v", r.args)
	}
}

// A package written for start(ctx) still reads ctx.pkg.id and ctx.world from its one argument.
func TestStartLegacyCtxAlias(t *testing.T) {
	g := newRig(t, nil)
	_, err := g.load("w", "old", map[string]string{"main.js": `export function start(ctx) {
  wpmu.events.raise("old", ctx.pkg.id, ctx.world, globalThis.gnext.ctx.edition, globalThis.gnext.ctx.session);
}`})
	if err != nil {
		t.Fatalf("load: %v; logs %v", err, g.logs)
	}
	r, ok := g.bus.find("old")
	if !ok {
		t.Fatalf("start did not run; logs %v", g.logs)
	}
	if r.args[0] != "old" || r.args[1] != "w" || r.args[2] != "0.3" || r.args[3] != "w" {
		t.Fatalf("start(ctx) saw %v", r.args)
	}
}

// gnext.subscribe accepts exactly the manifest's <subscribe> list, read by LoadFS. A package whose
// manifest declares nothing is refused; the script cannot widen the list.
func TestSubscribeFromManifest(t *testing.T) {
	g := newRig(t, nil)
	tx := &gnTx{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: tx})
	gc := gnext.New(gm, gnext.Options{Clock: g.clk})
	g.rs.o.GNext = gc
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}

	src := `export function start(gnext) {
  try { gnext.subscribe("Space.Contacts"); wpmu.events.raise("sub", "ok"); }
  catch (e) { wpmu.events.raise("sub", e.message); }
  try { gnext.subscribe("Space.Other"); wpmu.events.raise("other", "ok"); }
  catch (e) { wpmu.events.raise("other", e.message); }
}`
	fsys := fstest.MapFS{"main.js": {Data: []byte(src)}}
	load := func(id string, subscribe []string) *raised {
		t.Helper()
		g.bus.got = nil
		var lerr error
		done := false
		g.rs.World("w").LoadFS(perm.Principal{Kind: perm.WorldPkg, ID: id}, fsys, "main.js", subscribe, func(_ *Realm, err error) { lerr, done = err, true })
		g.loop.RunUntilIdle()
		if !done || lerr != nil {
			t.Fatalf("load %s: done=%v err=%v logs %v", id, done, lerr, g.logs)
		}
		r, ok := g.bus.find("sub")
		if !ok {
			t.Fatalf("start did not run for %s; logs %v", id, g.logs)
		}
		return &r
	}

	r := load("declares", []string{"Space.Contacts"})
	if r.args[0] != "ok" {
		t.Fatalf("declared package refused: %v", r.args)
	}
	if o, _ := g.bus.find("other"); !strings.Contains(o.args[0].(string), "not_subscribable") {
		t.Fatalf("undeclared package accepted: %v", o.args)
	}

	r = load("declares-nothing", nil)
	if !strings.Contains(r.args[0].(string), "not_subscribable") {
		t.Fatalf("package with no <subscribe> accepted Space.Contacts: %v", r.args)
	}
}
