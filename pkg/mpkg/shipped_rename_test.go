// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"testing"
)

// The object editor changed its id (c/waypointmu/object-editor to c/waypointmu/object-editor-client) with
// the same version. A data folder that has the old one must end with the new one only, with what the
// old one stored, and a restart must not bring either back or leave a record of the old.
func TestInstallShippedRetiresARenamedPackage(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const old, id = "c/waypointmu/object-editor", "c/waypointmu/object-editor-client"
	m.o.Std.Shipped = []string{old, id}
	done, _ := ok(t)

	oman, ofiles := clientExt(old, "1.1.5", "send")
	m.InstallShipped(repoArchive(t, repo, oman, ofiles), done)
	g := m.mustStd(t)
	st, err := g.Storage("", old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(st.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Dir, "storage.json"), []byte(`{"screen":{"k":"v"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	nman, nfiles := clientExt(id, "1.1.5", "send")
	narchive := repoArchive(t, repo, nman, nfiles)
	var said string
	m.InstallShipped(narchive, func(msg string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		said = msg
	})
	if _, found := m.stdGet("", old); found {
		t.Fatal("the old id is still installed")
	}
	if r, found := m.stdGet("", id); !found || !r.ClientWide {
		t.Fatalf("the new id is not installed client-wide: %+v %v", r, found)
	}
	if said == "" {
		t.Error("nothing told the user the old copy was removed")
	}
	if _, has := m.readShipped()[old]; has {
		t.Error("shipped.json still names the old id")
	}
	nst, err := m.mustStd(t).Storage("", id)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(nst.Dir, "storage.json")); err != nil || string(b) != `{"screen":{"k":"v"}}` {
		t.Fatalf("the old storage did not move: %q %v", b, err)
	}

	// later starts: neither comes back, and nothing more is said
	for i := 0; i < 2; i++ {
		said = ""
		m.InstallShipped(narchive, func(msg string, err error) { said = msg })
		if _, found := m.stdGet("", old); found {
			t.Fatalf("the old id came back at start %d", i+1)
		}
		if said != "" {
			t.Errorf("start %d said %q", i+1, said)
		}
	}
}

// A data folder that already has both (the state this was written for) is put right by the next start.
func TestInstallShippedRetiresARenamedPackageAlreadyBeside(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const old, id = "c/waypointmu/object-editor", "c/waypointmu/object-editor-client"
	m.o.Std.Shipped = []string{old, id}
	done, _ := ok(t)
	oman, ofiles := clientExt(old, "1.1.5", "send")
	nman, nfiles := clientExt(id, "1.1.5", "send")
	narchive := repoArchive(t, repo, nman, nfiles)
	// both installed, the old one after the new one so that nothing retires it (as before this fix)
	m.InstallShipped(narchive, done)
	m.InstallShipped(repoArchive(t, repo, oman, ofiles), done)
	if _, found := m.stdGet("", old); !found {
		t.Fatal("setup: the old id is not installed")
	}
	m.InstallShipped(narchive, done)
	if _, found := m.stdGet("", old); found {
		t.Fatal("the old id is still installed")
	}
	if _, found := m.stdGet("", id); !found {
		t.Fatal("the new id is not installed")
	}
}

// A package of the old id for a world is another package (the repository's 1.0.1): it stays.
func TestInstallShippedLeavesAWorldPackageOfTheOldID(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const old, id = "c/waypointmu/object-editor", "c/waypointmu/object-editor-client"
	m.o.Std.Shipped = []string{old, id}
	done, _ := ok(t)
	wman, wfiles := worldPkg(old, "1.0.1", "")
	repo.Add(wman, wfiles)
	m.Install(Request{World: "W", Arg: old}, done)
	nman, nfiles := clientExt(id, "1.1.5", "send")
	m.InstallShipped(repoArchive(t, repo, nman, nfiles), done)
	if r, found := m.stdGet("", old); !found || r.ClientWide {
		t.Fatalf("the world package was removed or changed: %+v %v", r, found)
	}
}

// The Offline Code Editor was parted out of the object editor as a package of its own. That is a split,
// not a rename: nothing replaces the object editor, so installing the new one must leave it in place
// (and the other way round), and no start may retire either.
func TestInstallShippedKeepsBothEditors(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const oe, off = "c/waypointmu/object-editor-client", "c/waypointmu/offline-editor-client"
	if _, has := shippedRenames[off]; has {
		t.Fatal("the offline editor is a split, it replaces no package")
	}
	m.o.Std.Shipped = []string{oe, off}
	oman, ofiles := clientExt(oe, "1.2.0", "send")
	fman, ffiles := clientExt(off, "1.0.0", "send")
	oarch := repoArchive(t, repo, oman, ofiles)
	farch := repoArchive(t, repo, fman, ffiles)
	for i := 0; i < 3; i++ {
		var said string
		m.InstallShipped(oarch, func(msg string, err error) { said = msg })
		m.InstallShipped(farch, func(msg string, err error) { said = msg })
		for _, id := range []string{oe, off} {
			if r, found := m.stdGet("", id); !found || !r.ClientWide {
				t.Fatalf("start %d: %s is not installed client-wide: %+v %v", i+1, id, r, found)
			}
			if _, has := m.readShipped()[id]; !has {
				t.Errorf("start %d: shipped.json does not name %s", i+1, id)
			}
		}
		if i > 0 && said != "" {
			t.Errorf("start %d said %q", i+1, said)
		}
	}
}
