// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"
)

// The browser runs the app's own copy of a library from the page and has no record of it: a package that needs
// it must still install (the plan lists the library as a new dependency), and the app's copy stays the one used.
func TestInstallNeedingAManagedLibraryWithNoRecord(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const id = "c/waypointmu/needs-core"
	repo.Add(libManifest("0.1.3"), map[string]string{"layout.js": "export const v='0.1.3'"})
	m.o.Managed = ManagedSet(map[string]string{"c/waypointmu/layout-core": "0.1.5"})
	repo.Add(worldPkg(id, "1.0.0", `,"requires":[{"id":"c/waypointmu/layout-core","version":"^0.1.0"}]`))
	done, msg := ok(t)
	m.Install(Request{World: "", Arg: id, LibraryOnly: true}, done)
	if !strings.Contains(*msg, "Installed "+id) {
		t.Fatalf("said %q", *msg)
	}
	for _, r := range m.stdRecords() {
		if r.ID == "c/waypointmu/layout-core" {
			t.Fatalf("the app's library was given a record of another version: %+v", r)
		}
	}
	// but asking for the managed package itself is still refused
	var err error
	m.Install(Request{World: "", Arg: "c/waypointmu/layout-core", LibraryOnly: true}, func(_ string, e error) { err = e })
	if err == nil || !strings.Contains(err.Error(), "managed by the app") {
		t.Fatalf("direct install: %v", err)
	}
}
