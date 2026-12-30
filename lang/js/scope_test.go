// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
)

// The rows of docs/design/25 7.1 for JS: a realm reaches only its own world by construction. No
// function of the API takes a world, so nothing can name another one for the port to refuse;
// what a world package raises stays in its world; TF (which could) is the user's only.
//
// The one exception is the client-level extension of the client's own (docs/design/28): the
// functions in clientLevelNaming take a world, and every one of them refuses a realm that is
// not an official client-level extension (TestWorldNamingIsClientLevelOnly).
// clientLevelNaming are the functions that name a world; only an official client-level extension
// may use them.
var clientLevelNaming = map[string]bool{
	"screen.show": true, "screen.post": true,
	"sessions.capture": true, "sessions.send": true, "sessions.reconnect": true,
	// wpmu.worlds (ui:worlds, api_worlds.go; refused to everyone else in worlds_test.go) and the
	// named form of wpmu.world.gplus (a world's package may name only its own)
	"worlds.list": true, "worlds.get": true, "worlds.getField": true, "worlds.setField": true,
	"worlds.fields.register": true, "worlds.fields.unregister": true, "world.gplus": true, "world.control": true,
	// wpmu.widgets.set(world, ...): a world package may name only its own world (api_widgets.go)
	"widgets.set": true,
	// wpmu.send(text, world): the player's own scripts only, which may already name a world in TF
	"send": true,
}

func TestJSWorldPackageConfined(t *testing.T) {
	for _, e := range API {
		if clientLevelNaming[e.Path] {
			continue
		}
		for _, p := range e.Params {
			if p == "world" || p == "session" || strings.HasPrefix(p, "world") {
				t.Errorf("%s takes %q: a realm must not name a world", e.Path, p)
			}
		}
		if strings.HasPrefix(e.Path, "worlds.") || strings.HasPrefix(e.Path, "connect") {
			t.Errorf("%s: no world list or connect API for realms", e.Path)
		}
	}
	var where []string
	g := newRig(t, func(o *Options) {
		o.TF = func(world, code string) error { where = append(where, world); return nil }
	})
	sessions := map[string]string{}
	_ = g.bus.LocalBus.Subscribe("nexus", "spy", func(args ...any) { sessions["nexus"] = "got it" })
	_ = g.bus.LocalBus.Subscribe("dune", "spy", func(args ...any) { sessions["dune"] = "got it" })
	r := g.mustLoad("nexus", "gui", `export function start() {}`)
	if err := r.Eval(`wpmu.events.raise("spy", "secret")`); err != nil {
		t.Fatal(err)
	}
	if sessions["nexus"] == "" || sessions["dune"] != "" {
		t.Errorf("raise left its world: %v", sessions)
	}
	if err := r.Eval(`wpmu.tf.eval("/send -w dune hi")`); err == nil || len(where) != 0 {
		t.Errorf("a world package ran TF: %v %v", err, where)
	}
}

// Exclusions at the port (25 1.1, 7.4): a package's realm in a world excluded from its
// activation is refused every call, its load included, so nothing of that world reaches it; its
// realms in other worlds and the user's own realms are unaffected.
func TestJSExcludedWorld(t *testing.T) {
	excluded := false
	g := newRig(t, nil)
	cs, err := core.NewContexts(g.loop, core.ContextsOptions{Excluded: func(owner, world string) bool {
		return excluded && owner == "pkg:theme" && world == "dune"
	}})
	if err != nil {
		t.Fatal(err)
	}
	g.rs.SetContexts(cs)
	inDune := g.mustLoad("dune", "theme", `export function start() {} globalThis.n = 0;`)
	inNexus := g.mustLoad("nexus", "theme", `export function start() {}`)
	other := g.mustLoad("dune", "other", `export function start() {}`)
	excluded = true
	if err := inDune.Eval(`n++`); !errors.Is(err, core.ErrExcludedWorld) {
		t.Fatalf("call in an excluded world: %v", err)
	}
	if err := inNexus.Eval(`1`); err != nil {
		t.Fatalf("other world: %v", err)
	}
	if err := other.Eval(`1`); err != nil {
		t.Fatalf("other package: %v", err)
	}
	if _, err := g.load("dune", "theme", map[string]string{"main.js": `export function start() {}`}); !errors.Is(err, core.ErrExcludedWorld) {
		t.Fatalf("load in an excluded world: %v", err)
	}
	var user *Realm
	g.rs.World("dune").Load(perm.Principal{Kind: perm.User, ID: "theme", World: "dune"},
		Package{Files: map[string]string{"main.js": `export function start() {}`}, Entry: "main.js"}, func(r *Realm, err error) {
			if err != nil {
				t.Fatalf("user realm: %v", err)
			}
			user = r
		})
	g.loop.RunUntilIdle()
	if user == nil || user.Eval(`1`) != nil {
		t.Fatal("the user's own realm was excluded")
	}
}
