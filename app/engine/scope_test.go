// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Doc 25 phase F and A in the client: principals from the activation, the port's exclusions and
// confinement wired before the first runtime, extension manifests checked, scope changes as
// re-activations, the every-world answer.
func TestScopeWiring(t *testing.T) {
	e, _ := newEngine(t)
	var p, pkgP perm.Principal
	var excl, conf bool
	_ = e.Do(func() {
		e.luaRuntime("w1") // the package manager comes first: its exclusions are the port's
		excl = e.excludedFn.Load() != nil
		conf = e.confinedAt("w1", "pkg:foo") && !e.confinedAt("w1", "console")
		p = e.principal("w1", "console")
		pkgP = e.principal("w1", "pkg:foo")
	})
	if !excl || !conf {
		t.Fatalf("exclusions %v, confinement %v", excl, conf)
	}
	if p.Kind != perm.User || pkgP.Kind != perm.WorldPkg || pkgP.World != "w1" {
		t.Fatalf("principals %+v %+v", p, pkgP)
	}

	var m mpkg.ExtManifest
	_ = json.Unmarshal([]byte(`{"id":"x","scope":"world","permissions":["worlds:read"]}`), &m)
	if err := checkExtManifest(m); err == nil {
		t.Fatal("a world-scoped extension declaring worlds:read was accepted")
	}
	_ = json.Unmarshal([]byte(`{"id":"x","scope":"global","permissions":["worlds:read"]}`), &m)
	if err := checkExtManifest(m); err != nil {
		t.Fatalf("client-wide: %v", err)
	}

	if _, err := e.LibraryOp(LibOp{Op: "scope", ID: "nope", Arg: "global", Approved: true}); err == nil || !strings.Contains(err.Error(), "no package") {
		t.Fatalf("rescope of a missing package: %v", err)
	}
	if err := e.AnswerPermission(99, "everyworld"); err == nil || !strings.Contains(err.Error(), "already answered") {
		t.Fatalf("everyworld: %v", err)
	}
}

// lua_force_mudlet reaches the resolver: the world's own setting, else the TF variable (16 P3).
func TestForceMudlet(t *testing.T) {
	e, _ := newEngine(t)
	var got string
	_ = e.Do(func() {
		e.in.SetVar("lua_force_mudlet", "Geyser")
		got = e.forceMudlet("w")
	})
	if got != "Geyser" {
		t.Fatalf("forceMudlet %q", got)
	}
}
