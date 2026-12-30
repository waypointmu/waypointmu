package pkg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// legacyLock writes the libs.lock an earlier version kept (the tests of the move from it).
func legacyLock(t *testing.T, home string, lf LockFile) {
	t.Helper()
	b, err := json.Marshal(lf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "libs.lock"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// libs.lock moves into packages.json once, and is kept aside.
func TestLegacyLockMovesToTheIndex(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "pkgs", "tf-lib", "5.0.8")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyLock(t, home, LockFile{Schema: 1, Libs: map[string]LockEntry{"tf-lib": {Version: "5.0.8", SHA256: "ab", Dir: dir}}})
	l := &Libs{Home: home}
	lf, err := l.Lock()
	if err != nil || lf.Libs["tf-lib"].Version != "5.0.8" || lf.Libs["tf-lib"].Dir != dir {
		t.Fatalf("%v %+v", err, lf)
	}
	idx, err := gmcpkg.ReadShared(home)
	if err != nil || len(idx.Packages) != 1 || idx.Packages[0].ID != "c/waypointmu/tf-lib" || idx.Packages[0].Dir != "pkgs/tf-lib/5.0.8" {
		t.Fatalf("%v %+v", err, idx)
	}
	if _, err := os.Stat(filepath.Join(home, "libs.lock")); !os.IsNotExist(err) {
		t.Fatal("libs.lock is still read")
	}
	if _, err := os.Stat(filepath.Join(home, "libs.lock.migrated")); err != nil {
		t.Fatal(err)
	}
}

// The index holds what is for the desktop client too, and the engine's view of it leaves that out.
func TestInstallSignedAnyPlatform(t *testing.T) {
	repo := stdtest.New(t)
	engine := repo.Archive(`{"format":1,"id":"c/waypointmu/tf-lib","kind":"library","version":"5.0.8","title":"tf",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"none"},{"platform":"waypointmu-client","versions":"*","sandbox":"none"}],
		"provides":[{"id":"tf-lib","lang":"tf","module":"stdlib.tf","version":"5.0.8"}]}`, map[string]string{"stdlib.tf": "/def v = 1\n"})
	client := repo.Archive(`{"format":1,"id":"c/waypointmu/object-editor-client","kind":"library","version":"1.1.5","title":"editor",
		"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
		"provides":[{"id":"editor","lang":"lua","module":"e.lua","version":"1.1.5"}]}`, map[string]string{"e.lua": "return 1\n"})
	home := t.TempDir()
	l := &Libs{Home: home, Repo: &Repository{Roots: []gmcpkg.Object{repo.Root}}}
	got, err := l.InstallSigned([][]byte{engine, client, []byte("not a package")})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", err, got)
	}
	idx, _ := gmcpkg.ReadShared(home)
	if len(idx.Packages) != 2 {
		t.Fatalf("%+v", idx)
	}
	for _, e := range idx.Packages {
		if len(e.Manifest) == 0 || e.ManifestSHA == "" || e.Trust != gmcpkg.Sole || len(e.Files) == 0 {
			t.Fatalf("%+v", e)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "pkgs", "object-editor-client", "1.1.5", "mudpackage.json")); err != nil {
		t.Fatal(err)
	}
	// the engine finds its library; the desktop client's package is not one of its libraries
	lf, _ := l.Lock()
	if len(lf.Libs) != 1 || lf.Libs["tf-lib"].Version != "5.0.8" {
		t.Fatalf("%+v", lf.Libs)
	}
	if f, ok := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"}); !ok || f.Dir != filepath.Join(home, "pkgs", "tf-lib", "5.0.8") {
		t.Fatalf("%+v %v", f, ok)
	}
	if probs, err := l.Check(); err != nil || len(probs) != 0 {
		t.Fatalf("%v %v", err, probs)
	}
	// again: nothing to do
	if again, err := l.InstallSigned([][]byte{engine, client}); err != nil || len(again) != 0 {
		t.Fatalf("%v %v", err, again)
	}
	// a release that does not chain to the root is refused
	stranger := stdtest.New(t).Archive(`{"format":1,"id":"c/waypointmu/evil","kind":"library","version":"1.0.0","title":"x","targets":[{"platform":"waypointmu-engine","versions":"*"}],
		"provides":[{"id":"evil","lang":"tf","module":"e.tf","version":"1.0.0"}]}`, map[string]string{"e.tf": "x\n"})
	if _, err := l.InstallSigned([][]byte{stranger}); err == nil {
		t.Fatal("installed a release the root does not certify")
	}
}

// An uninstaller removes what the installer put in, the desktop client's package too.
func TestRetireTakesEveryProgramsPackages(t *testing.T) {
	repo := stdtest.New(t)
	engine := repo.Archive(`{"format":1,"id":"c/waypointmu/tf-lib","kind":"library","version":"5.0.8","title":"tf",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"none"}],
		"provides":[{"id":"tf-lib","lang":"tf","module":"stdlib.tf","version":"5.0.8"}]}`, map[string]string{"stdlib.tf": "x\n"})
	client := repo.Archive(`{"format":1,"id":"c/waypointmu/object-editor-client","kind":"library","version":"1.1.5","title":"editor",
		"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
		"provides":[{"id":"editor","lang":"lua","module":"e.lua","version":"1.1.5"}]}`, map[string]string{"e.lua": "return 1\n"})
	home := t.TempDir()
	l := &Libs{Home: home, Repo: &Repository{Roots: []gmcpkg.Object{repo.Root}}}
	if _, err := l.InstallSigned([][]byte{engine, client}); err != nil {
		t.Fatal(err)
	}
	gone, err := l.Retire("object-editor-client", "tf-lib", "absent")
	if err != nil || len(gone) != 2 {
		t.Fatalf("%v %v", gone, err)
	}
	if idx, _ := gmcpkg.ReadShared(home); len(idx.Packages) != 0 {
		t.Fatalf("%+v", idx)
	}
	for _, n := range []string{"object-editor-client", "tf-lib"} {
		if _, err := os.Stat(filepath.Join(home, "pkgs", n)); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", n)
		}
	}
}

// The desktop client ships two packages of its own beside the engine's: the object editor and the
// Offline Code Editor parted out of it. Both install and both go on retire; neither is an engine library.
func TestInstallSignedBothEditors(t *testing.T) {
	repo := stdtest.New(t)
	mk := func(id, v, mod string) []byte {
		return repo.Archive(`{"format":1,"id":"`+id+`","kind":"library","version":"`+v+`","title":"editor",
			"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
			"provides":[{"id":"editor","lang":"lua","module":"e.lua","version":"`+v+`"}]}`, map[string]string{"e.lua": "return 1\n"})
	}
	home := t.TempDir()
	l := &Libs{Home: home, Repo: &Repository{Roots: []gmcpkg.Object{repo.Root}}}
	got, err := l.InstallSigned([][]byte{mk("c/waypointmu/object-editor-client", "1.2.0", ""), mk("c/waypointmu/offline-editor-client", "1.0.0", "")})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", err, got)
	}
	for name, v := range map[string]string{"object-editor-client": "1.2.0", "offline-editor-client": "1.0.0"} {
		if _, err := os.Stat(filepath.Join(home, "pkgs", name, v, "mudpackage.json")); err != nil {
			t.Fatal(err)
		}
	}
	if lf, _ := l.Lock(); len(lf.Libs) != 0 {
		t.Fatalf("a desktop client package is an engine library: %+v", lf.Libs)
	}
	gone, err := l.Retire("object-editor-client", "offline-editor-client")
	if err != nil || len(gone) != 2 {
		t.Fatalf("%v %v", gone, err)
	}
}

// A withheld library is not installed from an archive or asked of the registry, and nor is a
// package installed for it by its package id.
func TestWithheldIsNotInstalled(t *testing.T) {
	repo := stdtest.New(t)
	tf := repo.Archive(`{"format":1,"id":"c/waypointmu/tf-lib","kind":"library","version":"5.0.8","title":"tf",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"none"}],
		"provides":[{"id":"tf-lib","lang":"tf","module":"stdlib.tf","version":"5.0.8"}]}`, map[string]string{"stdlib.tf": "/def v = 1\n"})
	home := t.TempDir()
	l := &Libs{Home: home, Repo: &Repository{Roots: []gmcpkg.Object{repo.Root}}, Withheld: []string{"tf-lib"}}
	if got, err := l.InstallSigned([][]byte{tf}); err != nil || len(got) != 0 {
		t.Fatalf("signed: %v %v", got, err)
	}
	if got, err := l.InstallShipped(t.Context(), [][]byte{tf}); err != nil || len(got) != 0 {
		t.Fatalf("shipped: %v %v", got, err)
	}
	if _, err := l.Resolve(t.Context(), []Need{{ID: "tf-lib", Range: "*"}}); !errors.Is(err, ErrWithheld) {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := l.Install(t.Context(), Missing{Need: Need{ID: "tf-lib", Range: "*"}}); !errors.Is(err, ErrWithheld) {
		t.Fatalf("install: %v", err)
	}
	if !IsWithheld(l.Withheld, "c/waypointmu/TF-lib") || IsWithheld(l.Withheld, "cairn-tf") {
		t.Fatal("names")
	}
	if _, err := os.Stat(filepath.Join(home, "pkgs", "tf-lib")); !os.IsNotExist(err) {
		t.Fatal("put there")
	}
}
