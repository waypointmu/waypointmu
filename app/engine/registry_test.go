// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

const regTargets = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}]`

// registryEngine is an engine whose registry is a fake one in a folder (no network).
func registryEngine(t *testing.T, data string) *Engine {
	t.Helper()
	t.Setenv("TFLIBDIR", "")
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	e, err := New(Options{Emit: &recorder{}, Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true, HTTP: offlineHTTP()})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e
}

func fakeRegistry(t *testing.T) *stdtest.Repo {
	t.Helper()
	r := stdtest.New(t)
	r.Add(`{"format":1,"id":"c/waypointmu/chatty","kind":"world","version":"1.0.0","title":"Chatty","description":"All the channels","scope":"world",`+regTargets+`,
		"attributes":{"waypointmu-client":{"widget":{"id":"chatty","name":"Chatty","region":"bottom"}}},
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "-- x"})
	r.Add(`{"format":1,"id":"c/waypointmu/ext-one","kind":"extension","version":"2.0.0","title":"Ext One","scope":"global",`+regTargets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`, map[string]string{"main.js": "export function start() {}"})
	r.Add(`{"format":1,"id":"c/waypointmu/some-lib","kind":"library","version":"0.3.0","title":"Some library",`+regTargets+`,
		"provides":[{"id":"some","lang":"js","module":"some.js","version":"0.3.0"}]}`, map[string]string{"some.js": "export {}"})
	return r
}

func byID(l RegistryListing, id string) (RegistryItem, bool) {
	for _, it := range l.Items {
		if it.ID == id {
			return it, true
		}
	}
	return RegistryItem{}, false
}

func TestRegistryPackagesListsTheSignedIndex(t *testing.T) {
	r := fakeRegistry(t)
	e := registryEngine(t, r.DataDir())
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 3 {
		t.Fatalf("items: %+v", l.Items)
	}
	chat, ok := byID(l, "c/waypointmu/chatty")
	if !ok || chat.Kind != "package" || chat.PackageKind != "world" || chat.Scope != "world" || !chat.Widget ||
		chat.Version != "1.0.0" || chat.Title != "Chatty" || chat.Description != "All the channels" || chat.Name != "chatty" || chat.Namespace != "c/waypointmu" {
		t.Fatalf("chatty: %+v", chat)
	}
	if chat.Installed || chat.Update || chat.Shipped {
		t.Fatalf("nothing is installed: %+v", chat)
	}
	if len(chat.Platforms) != 1 || chat.Platforms[0] != "waypointmu-engine" {
		t.Fatalf("platforms: %v", chat.Platforms)
	}
	ext, _ := byID(l, "c/waypointmu/ext-one")
	if ext.Kind != "package" || ext.Scope != "global" || ext.Widget {
		t.Fatalf("extension: %+v", ext)
	}
	lib, _ := byID(l, "c/waypointmu/some-lib")
	if lib.Kind != "library" || lib.PackageKind != "library" {
		t.Fatalf("library: %+v", lib)
	}
	// packages come before libraries
	if l.Items[len(l.Items)-1].ID != "c/waypointmu/some-lib" {
		t.Fatalf("order: %+v", l.Items)
	}
}

func TestRegistryPackagesMarksWhatIsInstalledAndWhatHasAnUpdate(t *testing.T) {
	r := fakeRegistry(t)
	e := registryEngine(t, r.DataDir())
	world := "w1"
	// install the old chatty from the registry (the question is answered yes), then publish a newer one
	done := make(chan error, 1)
	go func() {
		_, err := e.PackageInstall(world, "c/waypointmu/chatty", "")
		done <- err
	}()
	var q PkgConsent
	for i := 0; i < 400; i++ {
		if l := e.PendingPackageConsents(); len(l) > 0 {
			q = l[0]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if q.ID == 0 && len(e.PendingPackageConsents()) == 0 {
		t.Fatal("no install question")
	}
	if err := e.AnswerPackageConsent(q.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.Add(`{"format":1,"id":"c/waypointmu/chatty","kind":"world","version":"1.1.0","title":"Chatty","scope":"world",`+regTargets+`,
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "-- y"})
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := byID(l, "c/waypointmu/chatty")
	if !chat.Installed || chat.InstalledVersion != "1.0.0" || chat.Version != "1.1.0" || !chat.Update {
		t.Fatalf("chatty: %+v", chat)
	}
	if ext, _ := byID(l, "c/waypointmu/ext-one"); ext.Installed {
		t.Fatalf("ext: %+v", ext)
	}
}

func TestRegistryPackagesOfflineIsAPlainError(t *testing.T) {
	data := t.TempDir()
	b, _ := json.Marshal(map[string]any{"location": filepath.Join(t.TempDir(), "gone")})
	if err := os.WriteFile(filepath.Join(data, "repository.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	e := registryEngine(t, data)
	l, err := e.RegistryPackages()
	if err == nil || !strings.HasPrefix(err.Error(), "cannot read the package registry") {
		t.Fatalf("error: %v", err)
	}
	if l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("items must be an empty list: %+v", l.Items)
	}
}

func TestRegistryPackagesRefusesAnIndexThatDoesNotVerify(t *testing.T) {
	r := fakeRegistry(t)
	e := registryEngine(t, r.DataDir())
	// tamper with the signed index
	p := filepath.Join(r.Dir, "index.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "All the channels", "Something else", 1)+" "), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RegistryPackages(); err == nil {
		t.Fatal("a tampered index was listed")
	}
}

// detailRegistry is a registry with a library, packages that need it, and one that declares
// permissions and ships a changelog.
func detailRegistry(t *testing.T) *stdtest.Repo {
	t.Helper()
	r := stdtest.New(t)
	r.Add(`{"format":1,"id":"c/waypointmu/base-lib","kind":"library","version":"1.2.0","title":"Base",`+regTargets+`,
		"provides":[{"id":"base","lang":"js","module":"b.js","version":"1.2.0"}]}`, map[string]string{"b.js": "export {}"})
	r.Add(`{"format":1,"id":"c/waypointmu/chatty","kind":"world","version":"1.0.0","title":"Chatty","scope":"world",`+regTargets+`,
		"requires":[{"id":"c/waypointmu/base-lib","version":"^1.0"}],
		"permissions":[{"name":"send","reason":"types the commands you click"},{"name":"lines","reason":"keeps its settings"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`,
		map[string]string{"main.lua": "-- x", "CHANGELOG.md": "## 1.0.0\n- first\n"})
	r.Add(`{"format":1,"id":"c/waypointmu/other","kind":"world","version":"0.1.0","title":"Other","scope":"world",`+regTargets+`,
		"requires":[{"id":"c/waypointmu/base-lib","version":"^1.0"},{"id":"c/waypointmu/chatty","version":"*"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "-- o"})
	return r
}

func TestRegistryPackagesCarryRequiresSignerAndDependents(t *testing.T) {
	r := detailRegistry(t)
	e := registryEngine(t, r.DataDir())
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := byID(l, "c/waypointmu/chatty")
	if len(chat.Requires) != 1 || chat.Requires[0].ID != "c/waypointmu/base-lib" || chat.Requires[0].Range != "^1.0" || chat.Requires[0].Kind != "library" {
		t.Fatalf("requires: %+v", chat.Requires)
	}
	if chat.Signer == nil || chat.Signer.KeyID == "" || !chat.Signer.Certified {
		t.Fatalf("signer: %+v", chat.Signer)
	}
	if _, perr := time.Parse(time.RFC3339, chat.PublishedAt); perr != nil {
		t.Fatalf("publishedAt %q: %v", chat.PublishedAt, perr)
	}
	// permissions and changelog are not in the listing: they need the archive
	if len(chat.Permissions) != 0 || chat.Changelog != "" {
		t.Fatalf("listing opened an archive: %+v", chat)
	}
	base, _ := byID(l, "c/waypointmu/base-lib")
	if strings.Join(base.Dependents, ",") != "c/waypointmu/chatty,c/waypointmu/other" || len(base.Requires) != 0 {
		t.Fatalf("base: %+v", base)
	}
	if c, _ := byID(l, "c/waypointmu/chatty"); strings.Join(c.Dependents, ",") != "c/waypointmu/other" {
		t.Fatalf("chatty dependents: %v", c.Dependents)
	}
}

func installYes(t *testing.T, e *Engine, world, id string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { _, err := e.PackageInstall(world, id, ""); done <- err }()
	for i := 0; i < 400; i++ {
		if l := e.PendingPackageConsents(); len(l) > 0 {
			if err := e.AnswerPackageConsent(l[0].ID, true); err != nil {
				t.Fatal(err)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRegistryDependentsIncludeInstalledPackagesAndTheReportRows(t *testing.T) {
	r := detailRegistry(t)
	e := registryEngine(t, r.DataDir())
	installYes(t, e, "w1", "c/waypointmu/chatty")
	// the registry now drops nothing; chatty (installed) needs base-lib (installed with it)
	rep, err := e.RemotePackageReport("w1")
	if err != nil {
		t.Fatal(err)
	}
	var chatRow, baseRow *struct{ reqs, deps string }
	for _, row := range rep.Packages {
		var reqs []string
		for _, n := range row.Requires {
			reqs = append(reqs, n.ID)
		}
		v := &struct{ reqs, deps string }{strings.Join(reqs, ","), strings.Join(row.Dependents, ",")}
		switch {
		case strings.HasSuffix(row.ID, "chatty"):
			chatRow = v
		case strings.HasSuffix(row.ID, "base-lib"):
			baseRow = v
		}
	}
	if chatRow == nil || !strings.Contains(chatRow.reqs, "base-lib") {
		t.Fatalf("chatty row: %+v", chatRow)
	}
	if baseRow == nil || !strings.Contains(baseRow.deps, "chatty") {
		t.Fatalf("base-lib row: %+v", baseRow)
	}
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	base, _ := byID(l, "c/waypointmu/base-lib")
	if !strings.Contains(strings.Join(base.Dependents, ","), "c/waypointmu/chatty") {
		t.Fatalf("dependents: %v", base.Dependents)
	}
}

func TestRegistryItemDetailReadsArchiveOnceAndCaches(t *testing.T) {
	r := detailRegistry(t)
	e := registryEngine(t, r.DataDir())
	it, err := e.RegistryItemDetail("c/waypointmu/chatty")
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Permissions) != 2 || it.Permissions[0].Name != "send" || it.Permissions[0].Reason == "" || it.Permissions[1].Name != "lines" {
		t.Fatalf("permissions: %+v", it.Permissions)
	}
	if it.ID != "c/waypointmu/chatty" || it.Version != "1.0.0" || !strings.Contains(it.Changelog, "first") || it.Signer == nil || it.Signer.KeyID == "" || len(it.Requires) != 1 {
		t.Fatalf("detail: %+v", it)
	}
	// remove the archive from the registry: a second look is served from the cache
	blobs, _ := filepath.Glob(filepath.Join(r.Dir, "blob", "*"))
	for _, b := range blobs {
		_ = os.Remove(b)
	}
	again, err := e.RegistryItemDetail("c/waypointmu/chatty")
	if err != nil || len(again.Permissions) != 2 || !strings.Contains(again.Changelog, "first") {
		t.Fatalf("cached: %+v %v", again, err)
	}
	// a package that was never opened has no archive now: a plain error, not a panic
	if _, err := e.RegistryItemDetail("c/waypointmu/other"); err == nil {
		t.Fatal("a missing archive was read")
	}
	if _, err := e.RegistryItemDetail("c/waypointmu/nothing"); err == nil || !strings.Contains(err.Error(), "does not list") {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestRegistryItemDetailRefusesATamperedArchive(t *testing.T) {
	r := detailRegistry(t)
	e := registryEngine(t, r.DataDir())
	blobs, _ := filepath.Glob(filepath.Join(r.Dir, "blob", "*"))
	for _, b := range blobs {
		if err := os.WriteFile(b, []byte("not the archive"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.RegistryItemDetail("c/waypointmu/chatty"); err == nil {
		t.Fatal("a tampered archive was read")
	}
}

func TestRegistryPackagesWithoutTheNewFieldsStillList(t *testing.T) {
	// the original fake registry has no requires, permissions or changelog
	r := fakeRegistry(t)
	e := registryEngine(t, r.DataDir())
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	c, _ := byID(l, "c/waypointmu/chatty")
	if len(c.Requires) != 0 || len(c.Dependents) != 0 || c.Changelog != "" || len(c.Permissions) != 0 {
		t.Fatalf("chatty: %+v", c)
	}
	b, _ := json.Marshal(c)
	for _, k := range []string{`"requires"`, `"permissions"`, `"changelog"`, `"dependents"`} {
		if strings.Contains(string(b), k) {
			t.Fatalf("%s should be absent: %s", k, b)
		}
	}
	d, err := e.RegistryItemDetail("c/waypointmu/chatty")
	if err != nil || len(d.Permissions) != 0 || d.Changelog != "" {
		t.Fatalf("detail: %+v %v", d, err)
	}
}

// A library installs and updates for the whole client: no world is asked for, none is open.
func TestRegistryLibraryInstallsAndUpdatesWithNoWorld(t *testing.T) {
	r := detailRegistry(t)
	e := registryEngine(t, r.DataDir())
	installYes(t, e, "", "c/waypointmu/base-lib")
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := byID(l, "c/waypointmu/base-lib"); !b.Installed || b.InstalledVersion != "1.2.0" {
		t.Fatalf("base-lib: %+v", b)
	}
	r.Add(`{"format":1,"id":"c/waypointmu/base-lib","kind":"library","version":"1.3.0","title":"Base",`+regTargets+`,
		"provides":[{"id":"base","lang":"js","module":"b.js","version":"1.3.0"}]}`, map[string]string{"b.js": "export {}"})
	installYes(t, e, "", "c/waypointmu/base-lib") // the Updates tab's path: the same install, asked again
	l, err = e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := byID(l, "c/waypointmu/base-lib"); b.InstalledVersion != "1.3.0" || b.Update {
		t.Fatalf("base-lib after update: %+v", b)
	}
	// a package file still goes into a world
	if _, err := e.PackageInstall("", "/tmp/x.mudcpk", ""); err == nil {
		t.Fatal("a file with no world must still ask for a world")
	}
}
