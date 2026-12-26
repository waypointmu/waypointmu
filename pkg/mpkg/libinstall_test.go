// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
)

func libManifest(ver string) string {
	return `{"format":1,"id":"c/waypointmu/layout-core","kind":"library","version":"` + ver + `","title":"layout core",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"provides":[{"id":"layout-core","lang":"js","version":"` + ver + `","module":"layout.js"}]}`
}

func libFile(t *testing.T, dir string, repo interface {
	Archive(string, map[string]string) []byte
}, ver string) string {
	t.Helper()
	f := filepath.Join(dir, "layout-core-"+ver+".mudcpk")
	if err := os.WriteFile(f, repo.Archive(libManifest(ver), map[string]string{"layout.js": "export const v='" + ver + "'"}), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func libsOf(m *Manager) *pkg.Libs { return &pkg.Libs{Home: m.o.DataDir} }

// A library installed from a file goes into the library index, like one the installer or the
// repository puts there, and the install says so.
func TestStdInstallLibraryFromFile(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	f := libFile(t, t.TempDir(), repo, "0.1.3")
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: f}, done)
	if !strings.Contains(*msg, "Installed c/waypointmu/layout-core 0.1.3") {
		t.Fatalf("said %q", *msg)
	}
	lf, err := libsOf(m).Lock()
	if err != nil {
		t.Fatal(err)
	}
	e, found := lf.Libs["layout-core"]
	if !found || e.Version != "0.1.3" {
		t.Fatalf("index: %+v", lf.Libs)
	}
	if st, err := os.Stat(e.Dir); err != nil || !st.IsDir() {
		t.Fatalf("no files at %s: %v", e.Dir, err)
	}
	if !strings.Contains(e.Dir, filepath.Join("pkgs", "layout-core", "0.1.3")) {
		t.Fatalf("dir %s", e.Dir)
	}
	// the package manager lists it from the index, and not as a package of the standard
	for _, r := range m.stdRecords() {
		if r.ID == "c/waypointmu/layout-core" {
			t.Fatalf("listed as a package: %+v", r)
		}
	}
}

// A newer library from a file replaces the older one in the index, whether the older came from
// the installer (a copy the program carries) or from an earlier file.
func TestStdInstallLibraryUpgradesShipped(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	l := &pkg.Libs{Home: m.o.DataDir, Repo: &pkg.Repository{Roots: []gmcpkg.Object{repo.Root}}}
	old := repo.Archive(libManifest("0.1.2"), map[string]string{"layout.js": "export const v='0.1.2'"})
	if got, err := l.InstallSigned([][]byte{old}); err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	done, _ := ok(t)
	m.AdoptShared(done)

	f := libFile(t, t.TempDir(), repo, "0.1.3")
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: f}, done)
	if strings.Contains(*msg, "administrator") || !strings.Contains(*msg, "0.1.3") {
		t.Fatalf("said %q", *msg)
	}
	lf, err := libsOf(m).Lock()
	if err != nil {
		t.Fatal(err)
	}
	if e := lf.Libs["layout-core"]; e.Version != "0.1.3" {
		t.Fatalf("the index still has %+v", e)
	}
}

// A newer package from a file over a copy that came with the client lands in the person's own
// layer, and the answer is not an administrator error. Switching off for yourself still works.
func TestStdInstallOverSharedCopyForUser(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	l := &pkg.Libs{Home: m.o.DataDir, Repo: &pkg.Repository{Roots: []gmcpkg.Object{repo.Root}}}
	man, files := worldPkg("c/waypointmu/vitals", "1.0.0", "")
	if _, err := l.InstallSigned([][]byte{repo.Archive(man, files)}); err != nil {
		t.Fatal(err)
	}
	// the installer only puts waypointmu libraries in the index; a world package is adopted from there
	done, _ := ok(t)
	m.AdoptShared(done)
	man, files = worldPkg("c/waypointmu/vitals", "1.1.0", "")
	f := filepath.Join(t.TempDir(), "vitals.mudcpk")
	if err := os.WriteFile(f, repo.Archive(man, files), 0o644); err != nil {
		t.Fatal(err)
	}
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: f}, done)
	r, found := m.stdGet("", "c/waypointmu/vitals")
	if !found || r.Version != "1.1.0" {
		t.Fatalf("%q %+v %v", *msg, r, found)
	}
}

// Updating a copy that came installed for everyone from the repository puts the newer one in the
// account's own layer: no "ask the administrator". Removing the shared copy is still refused.
func TestStdUpdateOverSharedCopy(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	l := &pkg.Libs{Home: m.o.DataDir, Repo: &pkg.Repository{Roots: []gmcpkg.Object{repo.Root}}}
	man, files := worldPkg("c/waypointmu/vitals", "1.0.0", "")
	if _, err := l.InstallSigned([][]byte{repo.Archive(man, files)}); err != nil {
		t.Fatal(err)
	}
	done, _ := ok(t)
	m.AdoptShared(done)
	if r, _ := m.stdGet("", "c/waypointmu/vitals"); r.Shared == "" {
		t.Fatalf("not shared: %+v", r)
	}
	man, files = worldPkg("c/waypointmu/vitals", "1.2.0", "")
	repo.Add(man, files)
	done, msg := ok(t)
	m.stdUpdate("", "c/waypointmu/vitals", done)
	if strings.Contains(*msg, "administrator") {
		t.Fatalf("said %q", *msg)
	}
	if r, _ := m.stdGet("", "c/waypointmu/vitals"); r.Version != "1.2.0" {
		t.Fatalf("%q %+v", *msg, r)
	}
	if _, err := m.mustStd(t).Uninstall("", "c/waypointmu/vitals", gmcpkg.RemoveOptions{}); err != nil && !strings.Contains(err.Error(), "administrator") {
		t.Fatalf("%v", err)
	}
}

// The state says 0.1.3 and the library index says 0.1.2 (a half install): installing again, and the
// start-up repair, bring the index to 0.1.3, and the install is not refused as "installed already".
func halfInstalled(t *testing.T) (*Manager, string, func() string) {
	m, _, _, repo := stdSetup(t)
	l := &pkg.Libs{Home: m.o.DataDir, Repo: &pkg.Repository{Roots: []gmcpkg.Object{repo.Root}}}
	old := repo.Archive(libManifest("0.1.2"), map[string]string{"layout.js": "export const v='0.1.2'"})
	if _, err := l.InstallSigned([][]byte{old}); err != nil {
		t.Fatal(err)
	}
	f := libFile(t, t.TempDir(), repo, "0.1.3")
	// the state alone, as the broken build left it: commit without the index
	g := m.mustStd(t)
	p, err := g.PrepareFiles(t.Context(), gmcpkg.FileRequest{Paths: []string{f}, NoActivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Commit(gmcpkg.Approval{Run: []string{"c/waypointmu/layout-core"}}); err != nil {
		t.Fatal(err)
	}
	if err := g.SetOption("", "c/waypointmu/layout-core", pkg.LibOption, []byte("true")); err != nil {
		t.Fatal(err)
	}
	m.stdChanged()
	idx := func() string {
		lf, err := libsOf(m).Lock()
		if err != nil {
			t.Fatal(err)
		}
		return lf.Libs["layout-core"].Version
	}
	if idx() != "0.1.2" {
		t.Fatalf("setup: index %s", idx())
	}
	return m, f, idx
}

func TestStdInstallRepairsHalfInstalledLibrary(t *testing.T) {
	m, f, idx := halfInstalled(t)
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: f}, done)
	if idx() != "0.1.3" || strings.Contains(*msg, "not installed") {
		t.Fatalf("index %s, said %q", idx(), *msg)
	}
}

func TestHealLibrariesAtStart(t *testing.T) {
	m, _, idx := halfInstalled(t)
	done, msg := ok(t)
	m.HealLibraries(done)
	if idx() != "0.1.3" || !strings.Contains(*msg, "layout-core 0.1.3") {
		t.Fatalf("index %s, said %q", idx(), *msg)
	}
	done, msg = ok(t)
	m.HealLibraries(done)
	if *msg != "" {
		t.Fatalf("said again: %q", *msg)
	}
}

// The hidden library records do not make a success check fail, and listing hides them.
func TestStdLibraryRecordsStayHidden(t *testing.T) {
	m, f, _ := halfInstalled(t)
	if _, ok := m.stdGet("", "c/waypointmu/layout-core"); ok {
		t.Fatal("a library is listed as a package")
	}
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: f}, done)
	if !strings.Contains(*msg, "0.1.3") {
		t.Fatalf("said %q", *msg)
	}
}
