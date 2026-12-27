// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "testing"

// A package's real switches: its default (installed to run everywhere), a world's own choice and
// an off override, read as one thing the Package Manager and the Widget Manager share.
func TestPackageActivationModel(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: "c/waypointmu/vitals"}, done)
	const id = "c/waypointmu/vitals"

	// installed into W alone: W chose it, other worlds follow no default
	if a := m.PackageActivation("W", id); !a.Known || !a.Active || a.ByDefault || a.Choice != "on" {
		t.Fatalf("per-world only: %+v", a)
	}
	if a := m.PackageActivation("X", id); a.Active || a.ByDefault || a.Choice != "" {
		t.Fatalf("another world: %+v", a)
	}
	// installed to run everywhere: worlds with no choice follow the default
	if err := m.SetPackageDefault(id, true); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("X", id); !a.Active || !a.ByDefault || a.Choice != "" {
		t.Fatalf("all-worlds default only: %+v", a)
	}
	if a := m.PackageActivation("W", id); !a.Active || !a.ByDefault || a.Choice != "on" {
		t.Fatalf("both: %+v", a)
	}
	// an explicit off in one world wins over the default there only
	if _, err := m.Disable("X", id); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("X", id); a.Active || !a.ByDefault || a.Choice != "off" {
		t.Fatalf("off override: %+v", a)
	}
	if a := m.PackageActivation("Y", id); !a.Active {
		t.Fatalf("other worlds still follow the default: %+v", a)
	}
	// clearing the off choices makes X follow the default again
	if err := m.ClearPackageChoices(id, "off"); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("X", id); !a.Active || a.Choice != "" {
		t.Fatalf("after clearing: %+v", a)
	}
	// default off: worlds with no choice are off, W keeps its own on
	if err := m.SetPackageDefault(id, false); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation("Y", id); a.Active || a.ByDefault {
		t.Fatalf("default off: %+v", a)
	}
	if a := m.PackageActivation("W", id); !a.Active {
		t.Fatalf("W kept its own choice: %+v", a)
	}
	if a := m.PackageActivation("W", "c/waypointmu/none"); a.Known {
		t.Fatalf("unknown: %+v", a)
	}
}

// An attached world's choices kept under one of its other names (a tab id an earlier build wrote)
// read as its key's own while the key has none; the key's own choice wins; the stored record is
// not rewritten.
func TestPackageActivationAliasMigration(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	done, _ := ok(t)
	const id, tab, key = "c/waypointmu/vitals", "@home/s1", "trek.example:4201 @home"
	m.Install(Request{World: "Z", Arg: id}, done)
	if err := m.SetPackageDefault(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Disable(tab, id); err != nil { // written under the tab by an old build
		t.Fatal(err)
	}
	if a := m.PackageActivation(key, id); !a.Active {
		t.Fatalf("unmapped, the key follows the default: %+v", a)
	}
	m.o.WorldKey = func(n string) string {
		if n == tab {
			return key
		}
		return n
	}
	for _, w := range []string{key, tab} {
		if a := m.PackageActivation(w, id); a.Active || a.Choice != "off" {
			t.Fatalf("%s: %+v", w, a)
		}
	}
	if raw := m.stdRecordsRaw(); len(raw) == 0 || raw[0].Worlds[key].Active != nil {
		t.Fatalf("the stored record was rewritten: %+v", raw)
	}
	// a choice made by the key wins over the old tab's, and writes land under the key
	if _, err := m.stdEnable(tab, id); err != nil {
		t.Fatal(err)
	}
	if a := m.PackageActivation(key, id); !a.Active || a.Choice != "on" {
		t.Fatalf("after on: %+v", a)
	}
}
