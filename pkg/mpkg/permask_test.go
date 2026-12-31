// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// A shipped client-level extension that declares ui:client and ui:arrangement holds both.
func TestShippedHoldsUIClient(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	const id = "c/waypointmu/waypoint-favlayouts"
	m.o.Std.Shipped = []string{id}
	man, files := clientExt(id, "0.4.0", "waypointmu-engine/ui:arrangement", "waypointmu-engine/ui:worlds", "waypointmu-engine/ui:client", "waypointmu-engine/ui:screen")
	done, _ := ok(t)
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	if len(a.list) != 0 {
		t.Fatalf("asked: %v", a.last())
	}
	pm := perm.NewManager(perm.Options{Records: pkgRecordsTest{m}})
	for _, w := range []string{"", "W"} {
		p := m.stdPrincipal("", id)
		p.World = w
		for _, c := range []perm.Capability{perm.UIClient, perm.UIWorlds, perm.UIScreen} {
			if d := pm.Check(p, c); d != perm.Allow {
				t.Errorf("world %q %s: %v", w, c, d)
			}
		}
	}
}

// A package that declares the blank ui:bar may use the bar on input.above (perm.Covers says so).
func TestBlankBarCoversTargetedBar(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/waypoint-room"
	m.o.Std.Shipped = []string{id}
	man, files := clientExt(id, "0.1.0", "waypointmu-engine/ui:bar")
	done, _ := ok(t)
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	pm := perm.NewManager(perm.Options{Records: pkgRecordsTest{m}})
	p := m.stdPrincipal("", id)
	if d := pm.Check(p, perm.BarCap("input.above")); d != perm.Allow {
		t.Errorf("ui:bar:input.above: %v", d)
	}
	if d := pm.Check(p, perm.UIBar); d != perm.Allow {
		t.Errorf("ui:bar: %v", d)
	}
	if d := pm.Check(p, perm.UIWorld); d != perm.Allow {
		t.Errorf("ui:world: %v", d)
	}
}
