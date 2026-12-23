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
	r.Add(`{"format":1,"id":"waypointmu/chatty","kind":"world","version":"1.0.0","title":"Chatty","description":"All the channels","scope":"world",`+regTargets+`,
		"attributes":{"waypointmu-client":{"widget":{"id":"chatty","name":"Chatty","region":"bottom"}}},
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "-- x"})
	r.Add(`{"format":1,"id":"waypointmu/ext-one","kind":"extension","version":"2.0.0","title":"Ext One","scope":"global",`+regTargets+`,
		"entries":[{"lang":"js","file":"main.js","priority":1}]}`, map[string]string{"main.js": "export function start() {}"})
	r.Add(`{"format":1,"id":"waypointmu/some-lib","kind":"library","version":"0.3.0","title":"Some library",`+regTargets+`,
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
	chat, ok := byID(l, "waypointmu/chatty")
	if !ok || chat.Kind != "package" || chat.PackageKind != "world" || chat.Scope != "world" || !chat.Widget ||
		chat.Version != "1.0.0" || chat.Title != "Chatty" || chat.Description != "All the channels" || chat.Name != "chatty" || chat.Namespace != "waypointmu" {
		t.Fatalf("chatty: %+v", chat)
	}
	if chat.Installed || chat.Update || chat.Shipped {
		t.Fatalf("nothing is installed: %+v", chat)
	}
	if len(chat.Platforms) != 1 || chat.Platforms[0] != "waypointmu-engine" {
		t.Fatalf("platforms: %v", chat.Platforms)
	}
	ext, _ := byID(l, "waypointmu/ext-one")
	if ext.Kind != "package" || ext.Scope != "global" || ext.Widget {
		t.Fatalf("extension: %+v", ext)
	}
	lib, _ := byID(l, "waypointmu/some-lib")
	if lib.Kind != "library" || lib.PackageKind != "library" {
		t.Fatalf("library: %+v", lib)
	}
	// packages come before libraries
	if l.Items[len(l.Items)-1].ID != "waypointmu/some-lib" {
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
		_, err := e.PackageInstall(world, "waypointmu/chatty", "")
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
	r.Add(`{"format":1,"id":"waypointmu/chatty","kind":"world","version":"1.1.0","title":"Chatty","scope":"world",`+regTargets+`,
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "-- y"})
	l, err := e.RegistryPackages()
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := byID(l, "waypointmu/chatty")
	if !chat.Installed || chat.InstalledVersion != "1.0.0" || chat.Version != "1.1.0" || !chat.Update {
		t.Fatalf("chatty: %+v", chat)
	}
	if ext, _ := byID(l, "waypointmu/ext-one"); ext.Installed {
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
