// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

type target struct{ loaded map[string]bool }

func (f *target) Mudlet() bool { return true }
func (f *target) LoadMudlet(r mpkg.Record, _ *mpkg.Archive, _ bool) error {
	f.loaded[r.World+"/"+r.Name] = true
	return nil
}
func (f *target) LoadWPK(mpkg.Record, []byte) error { return nil }
func (f *target) Unload(r mpkg.Record, _ bool)      { delete(f.loaded, r.World+"/"+r.Name) }
func (f *target) Owned(string) map[string]int       { return nil }

type yesAsker struct{}

func (yesAsker) Confirm(_ mpkg.Consent, f func(bool)) { f(true) }

type pkgHost struct {
	fakeHost
	m *mpkg.Manager
}

func (h *pkgHost) Packages() *mpkg.Manager { return h.m }

// A package widget's switch is the package's activation in the world: a world that has the package
// enabled already is on, and a world that never had it does not load it.
func TestPackageWidget(t *testing.T) {
	dir := t.TempDir()
	targets := map[string]*target{}
	m := mpkg.NewManager(mpkg.Options{DataDir: dir, Asker: yesAsker{}, Output: func(string, string) {},
		Target: func(w string) mpkg.Target {
			if targets[w] == nil {
				targets[w] = &target{loaded: map[string]bool{}}
			}
			return targets[w]
		}})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range map[string]string{"config.lua": "mpackage='pack'", "pack.xml": `<?xml version="1.0"?><MudletPackage version="1.001"></MudletPackage>`} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	_ = zw.Close()
	src := filepath.Join(t.TempDir(), "pack.mpackage")
	if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var ierr error
	m.Install(mpkg.Request{World: "A", Arg: src}, func(_ string, err error) { ierr = err })
	if ierr != nil {
		t.Fatal(ierr)
	}
	h := &pkgHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A", "B"}}, m: m}
	s := New(dir, FrontGUI, h)
	if err := s.Define(Def{ID: "pk", Package: "pack"}, ""); err != nil {
		t.Fatal(err)
	}
	get := func(w string) Status {
		l, err := s.List(w)
		l = own(l)
		if err != nil || len(l) != 1 {
			t.Fatal(err, l)
		}
		return l[0]
	}
	if !get("A").Enabled || get("B").Enabled {
		t.Fatalf("today's state: A %+v B %+v", get("A"), get("B"))
	}
	s.Sync("B")
	if get("B").Enabled {
		t.Fatal("Sync switched on a widget that is off")
	}
	if _, err := s.On("B", "pk", false); err != nil || !get("B").Loaded {
		t.Fatalf("on in B: %v %+v", err, get("B"))
	}
	if _, err := s.Off("A", "pk", false); err != nil || get("A").Enabled || !get("B").Enabled {
		t.Fatalf("off in A: %v", err)
	}
	if _, err := s.On("B", "pk", true); err != nil {
		t.Fatal(err)
	}
	s.Sync("C")
	if !get("C").Enabled {
		t.Fatal("all worlds: a world that connects later is off")
	}
	if _, err := s.Off("C", "pk", false); err != nil {
		t.Fatal(err)
	}
	s.Sync("C")
	if get("C").Enabled {
		t.Fatal("the world's own off did not hold against all worlds")
	}
}

// A widget that names an old first-party package id loads the package that replaced it.
func TestOldPackageIDStillWorks(t *testing.T) {
	oldPackages["c/waypointmu/oldpack"] = "pack"
	defer delete(oldPackages, "c/waypointmu/oldpack")
	dir := t.TempDir()
	m := mpkg.NewManager(mpkg.Options{DataDir: dir, Asker: yesAsker{}, Output: func(string, string) {},
		Target: func(string) mpkg.Target { return &target{loaded: map[string]bool{}} }})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range map[string]string{"config.lua": "mpackage='pack'", "pack.xml": `<?xml version="1.0"?><MudletPackage version="1.001"></MudletPackage>`} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	_ = zw.Close()
	src := filepath.Join(t.TempDir(), "pack.mpackage")
	if err := os.WriteFile(src, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	m.Install(mpkg.Request{World: "A", Arg: src}, func(string, error) {})
	h := &pkgHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A"}}, m: m}
	s := New(dir, FrontGUI, h)
	if err := s.Define(Def{ID: "pk", Package: "c/waypointmu/oldpack"}, ""); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.Get("pk"); d.Package != "pack" {
		t.Fatalf("package %q", d.Package)
	}
	if l, _ := s.List("A"); len(own(l)) != 1 || len(l) == 0 || own(l)[0].Missing != "" || !own(l)[0].Enabled {
		t.Fatalf("%+v", l)
	}
}
