// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

func chatManifest() (string, map[string]string) {
	return `{"format":1,"id":"c/waypointmu/waypoint-chat","kind":"world","version":"1.0.0","title":"Chat","scope":"world",
		"attributes":{"waypointmu-client":{"widget":` + descChat + `}},
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "v = 1"}
}

func stdWidgets(t *testing.T) (*Set, *mpkg.Manager) {
	t.Helper()
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	data := t.TempDir()
	cfg, _ := json.Marshal(map[string]any{"location": repo.Dir, "roots": []string{repo.RootFile}})
	if err := os.WriteFile(filepath.Join(data, pkg.RepositoryFile), cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	m := mpkg.NewManager(mpkg.Options{DataDir: data, Asker: yesAsker{}, Output: func(string, string) {},
		Target: func(string) mpkg.Target { return &target{loaded: map[string]bool{}} }})
	repo.Add(chatManifest())
	var err error
	m.Install(mpkg.Request{World: "A", Arg: "c/waypointmu/waypoint-chat"}, func(_ string, e error) { err = e })
	if err != nil {
		t.Fatal(err)
	}
	h := &descHost{pkgHost: pkgHost{fakeHost: fakeHost{loaded: map[string]bool{}, worlds: []string{"A", "B", "C"}}, m: m}}
	return New(data, FrontGUI, h), m
}

// A package widget has ONE source of truth, the package's own switches: its default (installed to
// run everywhere), a world's choice and an off override. The Widget Manager reads and writes the
// same record the Package Manager shows.
func TestPackageWidgetFollowsTheRealActivation(t *testing.T) {
	s, m := stdWidgets(t)
	const pk = "c/waypointmu/waypoint-chat"
	// per-world only: installed in A alone
	if st := stOf(t, s, "A", "chat"); !st.Enabled || st.All || st.Activation == nil || st.Activation.Choice != "on" {
		t.Fatalf("per-world: %+v", st)
	}
	if st := stOf(t, s, "B", "chat"); st.Enabled || st.All {
		t.Fatalf("another world: %+v", st)
	}
	// the shared default only: B and C never chose
	if err := m.SetPackageDefault(pk, true); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "B", "chat"); !st.Enabled || !st.All || st.Activation.Choice != "" {
		t.Fatalf("default only: %+v", st)
	}
	// both: A chose on and the default is on
	if st := stOf(t, s, "A", "chat"); !st.Enabled || !st.All || st.Activation.Choice != "on" {
		t.Fatalf("both: %+v", st)
	}
	// an off override in one world, the default stays on elsewhere
	if _, err := s.Off("B", "chat", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "B", "chat"); st.Enabled || !st.All || st.Activation.Choice != "off" {
		t.Fatalf("off override: %+v", st)
	}
	if st := stOf(t, s, "C", "chat"); !st.Enabled {
		t.Fatalf("others follow the default: %+v", st)
	}
	// the Package Manager reads the same record
	if a := m.PackageActivation("B", pk); a.Active || a.Choice != "off" || !a.ByDefault {
		t.Fatalf("package manager: %+v", a)
	}
	// on in all worlds drops the off overrides
	if _, err := s.On("", "chat", true); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "B", "chat"); !st.Enabled || st.Activation.Choice != "" {
		t.Fatalf("on for all: %+v", st)
	}
	// off in all worlds: no default, no world's own on
	if _, err := s.Off("", "chat", true); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"A", "B", "C"} {
		if st := stOf(t, s, w, "chat"); st.Enabled || st.All {
			t.Fatalf("off for all, %s: %+v", w, st)
		}
	}
	// on in one world only
	if _, err := s.On("C", "chat", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "C", "chat"); !st.Enabled || st.All {
		t.Fatalf("on in one world: %+v", st)
	}
}

// A stale widgets file (an old "on in all worlds") no longer overrides what the package says.
func TestPackageWidgetIgnoresAStaleAllWorldsSwitch(t *testing.T) {
	s, m := stdWidgets(t)
	if err := os.WriteFile(s.Path(), []byte(`{"schema":1,"widgets":[],"on":{"*":["chat"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "B", "chat"); st.Enabled || st.All {
		t.Fatalf("the file says all worlds, the package does not: %+v", st)
	}
	if errs := s.Sync("B"); len(errs) != 0 {
		t.Fatal(errs)
	}
	if a := m.PackageActivation("B", "c/waypointmu/waypoint-chat"); a.Active {
		t.Fatalf("Sync switched the package on from a stale file: %+v", a)
	}
}

// Removed from this world (its panel closed) while the package is on by default everywhere else:
// "turn on in this world" brings it back, and the default control never decides this world.
func TestRemovedHereWithTheDefaultOn(t *testing.T) {
	s, m := stdWidgets(t) // chat chosen in A
	const pk = "c/waypointmu/waypoint-chat"
	// B uses it too, so removing it from A keeps the library copy
	if _, err := s.On("B", "chat", false); err != nil {
		t.Fatal(err)
	}
	if err := m.SetPackageDefault(pk, true); err != nil {
		t.Fatal(err)
	}
	var rerr error
	m.Uninstall("A", pk, func(_ string, e error) { rerr = e })
	if rerr != nil {
		t.Fatal(rerr)
	}
	st := stOf(t, s, "A", "chat")
	if st.Enabled || !st.All || st.Activation == nil || !st.Activation.Removed || st.Activation.Choice != "off" {
		t.Fatalf("removed here, default on: %+v", st)
	}
	// the default control, clicked while it is already on, re-applies and leaves this world alone
	if _, err := s.SetDefault("chat", true); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "A", "chat"); st.Enabled {
		t.Fatalf("the default must not decide this world: %+v", st)
	}
	if st := stOf(t, s, "C", "chat"); !st.Enabled {
		t.Fatalf("a world that follows the default: %+v", st)
	}
	// turn on in this world
	if _, err := s.On("A", "chat", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "A", "chat"); !st.Enabled || st.Activation.Removed || st.Activation.Choice != "on" || !st.All {
		t.Fatalf("turned on here: %+v", st)
	}
	// removed again; "all worlds" (On all) clears the per-world off, removal included
	m.Uninstall("A", pk, func(string, error) {})
	if _, err := s.On("", "chat", true); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "A", "chat"); !st.Enabled || st.Activation.Choice != "" {
		t.Fatalf("on everywhere after a removal: %+v", st)
	}
}

// Two worlds: the default off leaves a world that chose "on" alone; turning this world off does
// not touch the other.
func TestDefaultAndThisWorldAreIndependent(t *testing.T) {
	s, m := stdWidgets(t) // chosen in A only
	if _, err := s.SetDefault("chat", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Off("B", "chat", false); err != nil {
		t.Fatal(err)
	}
	if a, b, c := stOf(t, s, "A", "chat"), stOf(t, s, "B", "chat"), stOf(t, s, "C", "chat"); !a.Enabled || b.Enabled || !c.Enabled {
		t.Fatalf("A %v B %v C %v", a.Enabled, b.Enabled, c.Enabled)
	}
	if _, err := s.SetDefault("chat", false); err != nil {
		t.Fatal(err)
	}
	if a, b, c := stOf(t, s, "A", "chat"), stOf(t, s, "B", "chat"), stOf(t, s, "C", "chat"); !a.Enabled || b.Enabled || c.Enabled || a.All {
		t.Fatalf("A (own choice) stays on, the rest off: A %v B %v C %v all %v", a.Enabled, b.Enabled, c.Enabled, a.All)
	}
	if a := m.PackageActivation("A", "c/waypointmu/waypoint-chat"); a.Choice != "on" {
		t.Fatalf("%+v", a)
	}
}
