// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "testing"

func TestActiveByDefaultDeclared(t *testing.T) {
	yes := map[string]any{"waypointmu-client": map[string]any{"activeByDefault": true}}
	no := map[string]any{"waypointmu-client": map[string]any{"activeByDefault": "true", "widget": map[string]any{}}}
	if !ActiveByDefaultDeclared(yes) || ActiveByDefaultDeclared(no) || ActiveByDefaultDeclared(nil) {
		t.Fatal("only a boolean true under a namespace counts")
	}
}

// A shipped world package that declares activeByDefault is on in a world that made no choice, even
// when its record was stored under the older "off by default" policy; a world's own choice, the
// player's turning the default off, and a package that does not declare it are all left alone.
func TestDeclaredActiveByDefaultBeatsAnOldRecord(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const bar, plain = "c/waypointmu/quickbar", "c/waypointmu/editor"
	m.o.Std.Shipped = []string{bar, plain}
	done, _ := ok(t)
	attrs := `,"attributes":{"waypointmu-client":{"activeByDefault":true}}`
	manBar, filesBar := worldPkg(bar, "1.0.0", attrs)
	manPlain, filesPlain := worldPkg(plain, "1.0.0", "")
	m.InstallShipped(repoArchive(t, repo, manBar, filesBar), done)
	m.InstallShipped(repoArchive(t, repo, manPlain, filesPlain), done)
	g := m.mustStd(t)
	// the record as the older policy left it
	if err := g.SetDefault(bar, false, 0); err != nil {
		t.Fatal(err)
	}
	m.stdChanged()
	if a := m.PackageActivation("W2", bar); !a.Known || !a.Active || !a.ByDefault || a.Choice != "" {
		t.Fatalf("declared, no choice: %+v", a)
	}
	if a := m.PackageActivation("W2", plain); a.Active {
		t.Fatalf("not declared: %+v", a)
	}
	// the world's own off stays off, its own on stays on
	if err := m.SwitchOffIn("W3", bar); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("W3", bar); a.Active || a.Choice != "off" {
		t.Fatalf("explicit off: %+v", a)
	}
	// the player turns it off for every world: not read as the old policy
	if err := m.SetPackageDefault(bar, false); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("W2", bar); a.Active {
		t.Fatalf("default turned off by the player: %+v", a)
	}
	if err := m.SetPackageDefault(bar, true); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("W2", bar); !a.Active {
		t.Fatalf("default turned back on: %+v", a)
	}
}
