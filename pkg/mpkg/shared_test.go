// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
)

// Packages an installer put in a shared folder are read where they are, and each program takes the
// ones that name it: the desktop client's is not the terminal client's, though both read one state.
func TestAdoptSharedPerPlatform(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	trustAsBuiltIn(t, repo)
	const forClient, forEngine = "c/waypointmu/editor-client", "c/waypointmu/engine-thing"
	man, files := worldPkg(forClient, "1.0.0", "")
	clientPkg := repo.Archive(strings.ReplaceAll(man, "waypointmu-engine", "waypointmu-client"), files)
	man, files = worldPkg(forEngine, "1.0.0", "")
	enginePkg := repo.Archive(man, files)

	// the installer's step: nothing but the signed files and the root
	l := &pkg.Libs{Home: m.o.DataDir, Repo: &pkg.Repository{Roots: []gmcpkg.Object{repo.Root}}}
	if got, err := l.InstallSigned([][]byte{clientPkg, enginePkg}); err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}

	// the terminal client
	done, _ := ok(t)
	m.AdoptShared(done)
	if r, found := m.stdGet("", forEngine); !found || r.Shared != "user" || r.Dir != "" {
		t.Fatalf("the engine's package: %+v %v", r, found)
	}
	if r, found := m.stdGet("", forClient); found && !m.mustStd(t).ForThisHost(r) {
		// listed as the other program's: that is all the terminal client may do with it
	} else if found {
		t.Fatalf("the desktop client's package is the terminal client's: %+v", r)
	}

	// the desktop client, the same folder
	c := NewManager(Options{DataDir: m.o.DataDir, Std: StdOptions{Platform: "waypointmu-client", Version: "0.3.1"}})
	var said string
	c.AdoptShared(func(s string, err error) {
		if err != nil {
			t.Fatal(err)
		}
		said = s
	})
	r, found := c.stdGet("", forClient)
	if !found || r.Shared != "user" || r.Path != gmcpkg.Sole {
		t.Fatalf("the client's package: %+v %v", r, found)
	}
	if !strings.Contains(said, forClient) {
		t.Fatalf("said %q", said)
	}
	if dir := c.stdFiles(r); !strings.HasPrefix(dir, filepath.Join(m.o.DataDir, "pkgs")) {
		t.Fatalf("not read in place: %s", dir)
	}
	g := c.mustStd(t)
	if loaded, err := g.Load("", forClient); err != nil || !loaded.RunsCode {
		t.Fatalf("%+v %v", loaded, err)
	}
	if !c.officialRecord(r) {
		t.Fatal("what an installer put there is not the client's own")
	}

	// it can be switched off for this program, and the other is not touched
	if err := g.SetPlatformOff("", forClient, "waypointmu-client", true); err != nil {
		t.Fatal(err)
	}
	if rec := must1(t)(g.Get("", forClient)); g.ForThisHost(rec) {
		t.Fatal("still on for the desktop client")
	}
	// and it cannot be removed by an account
	if _, err := g.Uninstall("", forClient, gmcpkg.RemoveOptions{}); err == nil {
		t.Fatal("an account removed what was installed for everyone")
	}
}

func must1(t *testing.T) func(gmcpkg.Installed, error) gmcpkg.Installed {
	return func(v gmcpkg.Installed, err error) gmcpkg.Installed {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
