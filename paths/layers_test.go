// SPDX-License-Identifier: GPL-3.0-or-later

package paths

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func dirs(c []Candidate) []string {
	var out []string
	for _, x := range c {
		out = append(out, x.Dir)
	}
	return out
}

func TestSystemPlaces(t *testing.T) {
	lin := envOf("linux", "/home/a", nil)
	if lin.SystemConfigDir() != "/etc/wpmu" {
		t.Error(lin.SystemConfigDir())
	}
	// libraries are never under /etc: they follow the POSIX layout
	for _, s := range lin.SystemShares() {
		if s.Dir == "/etc/wpmu" {
			t.Error("libraries must not live in /etc")
		}
	}
	if got := lin.SystemShares(); !reflect.DeepEqual(got, []Place{{LayerSystem, "/usr/local/share/waypointmu"}, {LayerDistro, "/usr/share/waypointmu"}}) {
		t.Errorf("shares %v", got)
	}
	win := envOf("windows", `C:\Users\a`, map[string]string{"ProgramData": `D:\PD`})
	if win.SystemConfigDir() != `D:\PD\WaypointMU` {
		t.Error(win.SystemConfigDir())
	}
}

func TestPkgHomesOrder(t *testing.T) {
	e := envOf("linux", "/home/a", nil)
	got := e.PkgHomes()
	want := []Place{{LayerUser, "/home/a/.wpmu"}, {LayerSystem, "/usr/local/share/waypointmu"}, {LayerDistro, "/usr/share/waypointmu"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if PkgsDir("/home/a/.wpmu") != "/home/a/.wpmu/pkgs" {
		t.Error("pkgs dir")
	}
}

func TestLibSearchPrecedence(t *testing.T) {
	e := envOf("linux", "/home/a", nil)
	// a system package won: user override, the package, then the administrator's override
	got := e.LibSearch("tf-lib", "/usr/local/share/waypointmu/pkgs/tf-lib/5.0.8", LayerSystem)
	want := []string{"/home/a/.wpmu/lib/tf-lib", "/usr/local/share/waypointmu/pkgs/tf-lib/5.0.8", "/usr/local/share/waypointmu/lib/tf-lib"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("system winner\n got %v\nwant %v", got, want)
	}
	// the user's own, newer package won: the administrator's patch is not applied to it
	got = e.LibSearch("tf-lib", "/home/a/.wpmu/pkgs/tf-lib/5.0.9", LayerUser)
	want = []string{"/home/a/.wpmu/lib/tf-lib", "/home/a/.wpmu/pkgs/tf-lib/5.0.9"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("user winner\n got %v\nwant %v", got, want)
	}
	// a distribution's package takes the administrator's override too
	if got := e.LibSearch("x", "/usr/share/waypointmu/pkgs/x/1", LayerDistro); len(got) != 3 {
		t.Errorf("distro winner %v", got)
	}
	// no package at all: overrides alone still work
	if got := e.LibSearch("x", "", ""); !reflect.DeepEqual(got, []string{"/home/a/.wpmu/lib/x"}) {
		t.Errorf("no package %v", got)
	}
}

func TestProgramLibsOrder(t *testing.T) {
	e := envOf("linux", "/home/a", nil)
	e.Exe = "/home/a/.local/bin/wpmu"
	got := dirs(e.ProgramLibs())
	want := []string{
		"/home/a/.local/lib/wpmu", "/home/a/.local/lib/gtf", "/home/a/.local/share/waypointmu/libs/wpmu-lib",
		"/home/a/.wpmu/lib/wpmu", "/home/a/lib/wpmu", "/home/a/lib/gtf",
		"/usr/local/lib/wpmu", "/usr/local/lib/gtf", "/usr/lib/wpmu", "/usr/lib/gtf",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %v\nwant %v", got, want)
	}
	// whatever the person chose for the program, the folder beside it is found first
	e.Exe = "/opt/x/bin/wpmu"
	if got := dirs(e.ProgramLibs()); got[0] != "/opt/x/lib/wpmu" {
		t.Errorf("relocated: %v", got)
	}
	// a developer override leads
	e2 := envOf("linux", "/home/a", map[string]string{"WPMU_LIBDIR": "/dev/lib"})
	if got := dirs(e2.ProgramLibs()); got[0] != "/dev/lib" {
		t.Errorf("override %v", got)
	}
}

func TestShippedDirs(t *testing.T) {
	e := envOf("linux", "/home/a", map[string]string{"WPMU_SHIPPED": "/dev/ship"})
	e.Exe = "/usr/local/bin/wpmu"
	got := e.ShippedDirs()
	for _, want := range []string{"/dev/ship", "/usr/local/bin/libs", "/home/a/.wpmu/libs", "/usr/local/share/waypointmu/libs", "/usr/share/waypointmu/libs"} {
		found := false
		for _, g := range got {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s in %v", want, got)
		}
	}
	if got[0] != "/dev/ship" {
		t.Errorf("the override leads: %v", got)
	}
}

func TestExistsUsesTheFakeDisk(t *testing.T) {
	e := envOf("linux", "/h", nil)
	e.Stat = func(p string) (fs.FileInfo, error) {
		if p == "/there" {
			return os.Stat("/")
		}
		return nil, fs.ErrNotExist
	}
	if !e.Exists("/there") || e.Exists("/nowhere") || !e.IsDir("/there") {
		t.Error("fake disk not used")
	}
}

func TestSafeSystemFile(t *testing.T) {
	dir := t.TempDir()
	f := dir + "/common.rc"
	if err := os.WriteFile(f, []byte(";"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := trustedOwner
	trustedOwner = os.Getuid() // the test's own user stands in for root
	defer func() { trustedOwner = old }()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SafeSystemFile(f); err != nil {
		t.Errorf("a file only its owner can write is safe: %v", err)
	}
	os.Chmod(f, 0o666)
	if err := SafeSystemFile(f); err == nil {
		t.Error("a file others can write must not be run")
	}
	os.Chmod(f, 0o644)
	os.Chmod(dir, 0o777)
	if err := SafeSystemFile(f); err == nil {
		t.Error("a file in a folder others can write must not be run")
	}
	os.Chmod(dir, 0o755)
	trustedOwner = old + 12345
	if err := SafeSystemFile(f); err == nil {
		t.Error("a file not owned by root must not be run")
	}
}

func mkLib(t *testing.T, dir, version string) {
	t.Helper()
	if err := os.MkdirAll(dir+"/wpmu", 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/wpmu/startup.tf", []byte(";"), 0o644)
	if version != "" {
		os.WriteFile(dir+"/VERSION", []byte(version+"\n"), 0o644)
	}
}

func TestProgramLibVersionRule(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir() + "/bin"
	os.MkdirAll(bin, 0o755)
	e := envOf("linux", home, nil)
	e.Exe = bin + "/wpmu"
	beside := filepath.Join(filepath.Dir(bin), "lib", "wpmu")
	user := home + "/.wpmu/lib/wpmu"

	// nothing installed
	if w, _ := e.ProgramLib("0.3.0"); w != nil {
		t.Fatalf("found %+v", w)
	}
	// a folder for another version is skipped: mismatched scripts are never mixed
	mkLib(t, beside, "0.2.0")
	w, all := e.ProgramLib("0.3.0")
	if w != nil || !strings.Contains(all[0].Why, "0.2.0") {
		t.Fatalf("stale folder taken: %+v", all[0])
	}
	// the user's matching copy is used instead
	mkLib(t, user, "0.3.0")
	if w, _ := e.ProgramLib("0.3.0"); w == nil || w.Dir != user {
		t.Fatalf("want the user's, got %+v", w)
	}
	// the folder beside the program wins once it matches
	mkLib(t, beside, "0.3.0")
	if w, _ := e.ProgramLib("0.3.0"); w == nil || w.Dir != beside {
		t.Fatalf("want the one beside the program, got %+v", w)
	}
	// an install by another tool that records no version is accepted, and says so
	os.Remove(beside + "/VERSION")
	w, _ = e.ProgramLib("0.3.0")
	if w == nil || w.Dir != beside || w.Why == "" {
		t.Fatalf("an unversioned folder is accepted with a remark: %+v", w)
	}
	// install.json's version counts when there is no VERSION file
	os.WriteFile(beside+"/install.json", []byte(`{"version":"0.9.9"}`), 0o644)
	if w, _ := e.ProgramLib("0.3.0"); w == nil || w.Dir != user {
		t.Fatalf("install.json's version must be checked: %+v", w)
	}
}
