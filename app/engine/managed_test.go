// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

func managedEngine(t *testing.T, data string, managed func(string) (string, bool)) *Engine {
	t.Helper()
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	e, err := New(Options{Emit: &recorder{}, Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true, HTTP: offlineHTTP(), Managed: managed})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e
}

// A host that declares a set (the seam) gets them managed: the registry never offers them as an update.
func TestManagedRegistryListingAndLibrary(t *testing.T) {
	r := fakeRegistry(t)
	// a registry release of cairn-lua newer than the one this build carries
	r.Add(`{"format":1,"id":"c/waypointmu/cairn-lua","kind":"library","version":"99.0.0","title":"Cairn Lua",`+regTargets+`,
		"provides":[{"id":"cairn","lang":"lua","module":"c.lua","version":"99.0.0"}]}`, map[string]string{"c.lua": "return {}"})
	e := managedEngine(t, r.DataDir(), mpkg.ManagedSet(map[string]string{"c/waypointmu/chatty": "0.9.0", "cairn-js": stdlib.Sources["js"].Version, "cairn-lua": stdlib.Sources["lua"].Version}))

	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	lua, ok := byID(l, "c/waypointmu/cairn-lua")
	if !ok || !lua.Managed || lua.Update || !lua.Installed || lua.InstalledVersion != stdlib.Sources["lua"].Version || lua.ManagedVersion != stdlib.Sources["lua"].Version {
		t.Fatalf("cairn-lua: %+v", lua)
	}
	chat, _ := byID(l, "c/waypointmu/chatty")
	if !chat.Managed || chat.ManagedVersion != "0.9.0" || chat.Update || !chat.Installed || chat.InstalledVersion != "0.9.0" {
		t.Fatalf("a host-managed package: %+v", chat)
	}
	ext, _ := byID(l, "c/waypointmu/ext-one")
	if ext.Managed || ext.Installed {
		t.Fatalf("an ordinary package is managed: %+v", ext)
	}

	managed := map[string]bool{}
	for _, it := range e.Library(nil) {
		if it.Managed {
			managed[it.ID] = true
			if it.ManagedVersion == "" {
				t.Errorf("%s: no managed version", it.ID)
			}
		}
	}
	if !managed["cairn-lua"] || !managed["cairn-js"] {
		t.Fatalf("the library does not list the Cairn libraries as managed: %v", managed)
	}
}

func TestManagedRefusedThroughEveryEngineEntry(t *testing.T) {
	r := fakeRegistry(t)
	e := managedEngine(t, r.DataDir(), mpkg.ManagedSet(map[string]string{"c/waypointmu/chatty": "0.9.0", "cairn-js": stdlib.Sources["js"].Version, "cairn-lua": stdlib.Sources["lua"].Version}))
	for _, id := range []string{"cairn-js", "c/waypointmu/chatty"} {
		for _, op := range []string{"update", "uninstall", "pin", "rollback"} {
			if _, err := e.LibraryOp(LibOp{Op: op, ID: id, World: "W"}); !errors.Is(err, mpkg.ErrManaged) {
				t.Errorf("%s %s: %v", op, id, err)
			}
		}
		if _, err := e.LibraryOp(LibOp{Op: "activate", ID: id, World: "W", Arg: "1.0.0"}); !errors.Is(err, mpkg.ErrManaged) {
			t.Errorf("activate at a version %s: %v", id, err)
		}
		if _, err := e.PackageAction("W", "update", id); !errors.Is(err, mpkg.ErrManaged) {
			t.Errorf("package update %s: %v", id, err)
		}
		if _, err := e.PackageAction("W", "uninstall", id); !errors.Is(err, mpkg.ErrManaged) {
			t.Errorf("package uninstall %s: %v", id, err)
		}
	}
	if _, err := e.PackageInstall("", "c/waypointmu/chatty", ""); !errors.Is(err, mpkg.ErrManaged) || !strings.Contains(err.Error(), "managed by the app") {
		t.Errorf("install: %v", err)
	}
	// an ordinary package is untouched by all this
	if e.IsManaged("c/waypointmu/ext-one") || e.IsManaged("cairn-tf") {
		t.Error("an ordinary package is managed")
	}
}

// The desktop declares no set: nothing is managed, whatever the id, and the listings carry no flag.
func TestNoManagedSetChangesNothing(t *testing.T) {
	r := fakeRegistry(t)
	r.Add(`{"format":1,"id":"c/waypointmu/cairn-lua","kind":"library","version":"99.0.0","title":"Cairn Lua",`+regTargets+`,
		"provides":[{"id":"cairn","lang":"lua","module":"c.lua","version":"99.0.0"}]}`, map[string]string{"c.lua": "return {}"})
	e := managedEngine(t, r.DataDir(), nil)
	for _, id := range []string{"cairn-js", "cairn-lua", "c/waypointmu/chatty", "help"} {
		if e.IsManaged(id) {
			t.Errorf("%s is managed with no set", id)
		}
	}
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range l.Items {
		if it.Managed || it.ManagedVersion != "" {
			t.Errorf("registry item %s is flagged managed", it.ID)
		}
	}
	if lua, _ := byID(l, "c/waypointmu/cairn-lua"); !lua.Update && lua.Installed {
		t.Errorf("an installed cairn-lua behind the registry lost its update: %+v", lua)
	}
	for _, it := range e.Library(nil) {
		if it.Managed || it.ManagedVersion != "" {
			t.Errorf("library item %s is flagged managed", it.ID)
		}
	}
	// the operations are not refused as managed
	for _, op := range []string{"update", "pin", "rollback"} {
		if _, err := e.LibraryOp(LibOp{Op: op, ID: "cairn-js", World: "W"}); errors.Is(err, mpkg.ErrManaged) {
			t.Errorf("%s was refused as managed with no set", op)
		}
	}
}
