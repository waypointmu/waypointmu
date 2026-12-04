// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/pkg"
)

func writePack(t *testing.T, name, version string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), name+".mpackage")
	cfg := "mpackage='" + name + "'"
	if version != "" {
		cfg += "\nversion='" + version + "'"
	}
	if err := os.WriteFile(src, makeZip(t, map[string]string{"config.lua": cfg, name + ".xml": sampleXML}), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

func install(t *testing.T, m *Manager, world, arg string) string {
	t.Helper()
	var msg string
	var gotErr error
	m.Install(Request{World: world, Arg: arg}, func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil {
		t.Fatalf("install %s in %s: %v", arg, world, gotErr)
	}
	return msg
}

func finish(t *testing.T) (Done, *string, *error) {
	var msg string
	var e error
	return func(s string, err error) { msg, e = s, err }, &msg, &e
}

func readJSON(t *testing.T, p string, v any) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestLibraryDedupeAndSchema2(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := writePack(t, "pack", "1.0")
	install(t, m, "W", src)
	install(t, m, "V", src)
	e, ok := m.Library().Entry("pack")
	if !ok || len(e.Versions) != 1 || e.Kind != KindMudlet || e.Trust != TrustUser {
		t.Fatalf("library: %+v", e)
	}
	v := e.Versions[0]
	if v.Key != "1.0" || v.Path != filepath.Join(m.o.DataDir, "packages", "library", "pack", "1.0") || v.Tree == "" {
		t.Fatalf("version: %+v", v)
	}
	st, err := os.Stat(filepath.Join(v.Path, "pack.xml"))
	if err != nil || st.Mode().Perm()&0o222 != 0 {
		t.Errorf("library copy should be read-only: %v %v", err, st.Mode())
	}
	var d diskIndex
	readJSON(t, m.indexPath("W"), &d)
	if d.Schema != 2 || len(d.Activations) != 1 || d.Activations[0].Version != "1.0" || d.Activations[0].State != StateActive ||
		d.Activations[0].Data != "" || len(d.Packages) != 0 {
		t.Fatalf("index schema 2: %+v", d)
	}
	r, _ := m.Get("V", "pack")
	if r.LibKey != "1.0" || r.World != "V" || r.Trust != TrustUser || r.Path != v.Path || r.Data != m.DataDir("V", "pack") || ft.loaded["pack"] != 2 { // one fake runtime for both worlds
		t.Fatalf("record: %+v", r)
	}
	if got := m.LibraryState("pack"); got != LibActive {
		t.Errorf("state %q", got)
	}
	// a restart reads the same records back from the library
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	r2, _ := m2.Get("V", "pack")
	if r2.Version != "1.0" || r2.SHA256 != r.SHA256 || r2.Path != r.Path || r2.Info["mpackage"] != "pack" {
		t.Fatalf("after restart: %+v", r2)
	}
	// uninstalling in one world keeps the copy for the other; the last world removes it
	done, _, gotErr := finish(t)
	m.Uninstall("W", "pack", done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	if _, err := os.Stat(v.Path); err != nil {
		t.Fatalf("library copy removed while V uses it: %v", err)
	}
	m.Uninstall("V", "pack", done)
	if _, err := os.Stat(v.Path); !os.IsNotExist(err) {
		t.Errorf("library copy left: %v", err)
	}
	if _, ok := m.Library().Entry("pack"); ok {
		t.Error("library entry left")
	}
}

func TestLibrarySameNameDifferentFiles(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "pack", "1.0"))
	other := filepath.Join(t.TempDir(), "pack.mpackage")
	_ = os.WriteFile(other, makeZip(t, map[string]string{"config.lua": "mpackage='pack'\nversion='1.0'", "pack.xml": sampleXML, "extra.txt": "x"}), 0o644)
	install(t, m, "V", other)
	e, _ := m.Library().Entry("pack")
	if len(e.Versions) != 2 || e.Versions[0].Key == e.Versions[1].Key || !strings.HasPrefix(e.Versions[1].Key, "1.0-") {
		t.Fatalf("versions: %+v %+v", e.Versions[0], e.Versions[1])
	}
}

func TestBrokenLibraryCopy(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "pack", "1"))
	e, _ := m.Library().Entry("pack")
	f := filepath.Join(e.Versions[0].Path, "pack.xml")
	_ = os.Chmod(f, 0o644)
	_ = os.WriteFile(f, []byte("changed"), 0o644)
	m2 := NewManager(Options{DataDir: m.o.DataDir, Target: func(string) Target { return ft }})
	if got := m2.LibraryState("pack"); got != LibBroken {
		t.Errorf("state %q", got)
	}
	ft.loaded = map[string]int{}
	m2.Attach("W", ft)
	if ft.loaded["pack"] != 0 {
		t.Error("a broken package was loaded")
	}
	if st, why := m2.ActivationState("W", "pack"); st != ActFailed || !strings.Contains(why, "changed since it was installed") {
		t.Errorf("activation: %s %s", st, why)
	}
}

func TestSuspendBreachStopAndOrder(t *testing.T) {
	stopped := false
	dir := t.TempDir()
	ft := &fakeTarget{loaded: map[string]int{}}
	m := NewManager(Options{DataDir: dir, Target: func(string) Target { return ft }, Asker: answer(true), Stopped: func(string) bool { return stopped }})
	install(t, m, "W", writePack(t, "a", "1"))
	install(t, m, "W", writePack(t, "b", "1"))
	install(t, m, "V", writePack(t, "a", "1"))
	m.Attach("W", ft)
	if st, _ := m.ActivationState("W", "a"); st != ActRunning {
		t.Fatalf("running: %s", st)
	}
	if _, err := m.Suspend("a", "user"); err != nil || ft.loaded["a"] != 0 || m.LibraryState("a") != LibSuspended {
		t.Fatalf("suspend: %v %v %s", err, ft.loaded, m.LibraryState("a"))
	}
	if st, _ := m.ActivationState("W", "a"); st != ActWaiting {
		t.Errorf("suspended activation: %s", st)
	}
	if _, err := m.Enable("V", "a"); err == nil {
		t.Error("a suspended package was enabled")
	}
	if _, err := m.Resume("a"); err != nil || ft.loaded["a"] == 0 {
		t.Fatalf("resume: %v %v", err, ft.loaded)
	}
	if r, _ := m.Get("W", "a"); !r.Enabled {
		t.Error("resume lost the activation")
	}
	// a breach is per activation
	if err := m.MarkBreached("W", "b"); err != nil || ft.loaded["b"] != 0 {
		t.Fatal(err)
	}
	if st, _ := m.ActivationState("W", "b"); st != ActBreached {
		t.Errorf("breached: %s", st)
	}
	m.Attach("W", ft)
	if ft.loaded["b"] != 0 {
		t.Error("a breached package was attached")
	}
	if _, err := m.ReEnable("W", "b"); err != nil || ft.loaded["b"] != 1 {
		t.Errorf("re-enable: %v %v", err, ft.loaded)
	}
	stopped = true
	if st, _ := m.ActivationState("W", "b"); st != ActStopped {
		t.Errorf("stopped: %s", st)
	}
	stopped = false
	// deactivate keeps the activation, listed and inactive
	if _, err := m.Deactivate("W", "a"); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.ActivationState("W", "a"); st != ActInactive {
		t.Errorf("inactive: %s", st)
	}
	// order
	if err := m.Order("W", "b", 1); err != nil {
		t.Fatal(err)
	}
	m2 := NewManager(Options{DataDir: dir})
	l := m2.List("W")
	if len(l) != 2 || l[0].Name != "b" || l[1].Name != "a" {
		t.Fatalf("order: %+v", l)
	}
	// an upgrade (a newer record of the same name) keeps the position
	first := *m.index("W").find("b")
	first.Installed = first.Installed.Add(1e12)
	m.index("W").put(&first)
	if l := m.List("W"); l[0].Name != "b" {
		t.Errorf("put moved b: %+v", l)
	}
}

func TestAdoptGamePackage(t *testing.T) {
	pkgZip := makeZip(t, map[string]string{"config.lua": "mpackage='nexus-ui'\nversion='2'", "ui.xml": sampleXML})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(pkgZip) }))
	defer srv.Close()
	ft := &fakeTarget{loaded: map[string]int{}}
	m := NewManager(Options{DataDir: t.TempDir(), Target: func(string) Target { return ft }, Asker: answer(true),
		Fetch:      func() *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) },
		PushPolicy: func(string) perm.PushPolicy { return perm.PushAutomatic }})
	m.Offer("Nexus", GameOffer{Version: "2", URL: srv.URL + "/nexus-ui.mpackage"})
	r, ok := m.Get("Nexus", "nexus-ui")
	if !ok || r.Trust != TrustGame || r.Origin != OriginGame {
		t.Fatalf("game record: %+v", r)
	}
	e, _ := m.Library().Entry("nexus-ui")
	if e.Trust != TrustGame || len(e.Versions) != 1 || !hasKey(e.Versions[0].OriginWorlds, "nexus") {
		t.Fatalf("entry: %+v", e)
	}
	if n := m.AdoptionNotice("Nexus", "nexus-ui"); n != "" {
		t.Errorf("no notice in its own world: %q", n)
	}
	if n := m.AdoptionNotice("Achaea", "nexus-ui"); !strings.Contains(n, "game of world nexus") {
		t.Errorf("notice: %q", n)
	}
	// a rule or a global scope is refused for a game package
	if err := m.Library().SetAutoAdd("nexus-ui", &AutoAddRule{All: true}); err == nil {
		t.Error("rule on a game package")
	}
	if err := m.SetScope("nexus-ui", ScopeGlobal, true); err == nil {
		t.Error("game package made global")
	}
	done, msg, gotErr := finish(t)
	m.Activate("Achaea", "nexus-ui", ActivateOptions{}, done)
	if *gotErr != nil || !strings.Contains(*msg, "active in Achaea") {
		t.Fatalf("activate: %q %v", *msg, *gotErr)
	}
	a, _ := m.Get("Achaea", "nexus-ui")
	if a.Trust != TrustUser || !hasKey(a.AdoptedFrom, "nexus") || a.LibKey != r.LibKey || a.Data != m.DataDir("Achaea", "nexus-ui") {
		t.Fatalf("adopted: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(a.Path, "ui.xml")); err != nil {
		t.Errorf("library copy: %v", err)
	}
	if st, err := os.Stat(a.Data); err != nil || !st.IsDir() {
		t.Errorf("world data folder: %v", err)
	}
	// the origin world drops it: the copy stays for Achaea
	m.Uninstall("Nexus", "nexus-ui", done)
	if _, ok := m.Library().Entry("nexus-ui"); !ok {
		t.Fatal("library copy removed while an adopting world uses it")
	}
	m.Uninstall("Achaea", "nexus-ui", done)
	if _, ok := m.Library().Entry("nexus-ui"); ok {
		t.Error("library copy kept with nobody using it")
	}
}

func TestUninstallEverywhere(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := writePack(t, "pack", "1")
	install(t, m, "W", src)
	install(t, m, "V", src)
	_ = os.WriteFile(filepath.Join(m.DataDir("W", "pack"), "settings.txt"), []byte("mine"), 0o644)
	done, msg, gotErr := finish(t)
	m.UninstallEverywhere("pack", true, done)
	if *gotErr != nil || !strings.Contains(*msg, "everywhere") || !strings.Contains(*msg, "data was kept") {
		t.Fatalf("%q %v", *msg, *gotErr)
	}
	if len(m.List("W"))+len(m.List("V")) != 0 || ft.loaded["pack"] != 0 {
		t.Errorf("left: %v %v %v", m.List("W"), m.List("V"), ft.loaded)
	}
	if _, ok := m.Library().Entry("pack"); ok {
		t.Error("library entry left")
	}
	if b, _ := os.ReadFile(filepath.Join(m.DataDir("W", "pack"), "settings.txt")); string(b) != "mine" {
		t.Error("world data not kept")
	}
	install(t, m, "W", src)
	m.UninstallEverywhere("pack", false, done)
	if _, err := os.Stat(m.DataDir("W", "pack")); !os.IsNotExist(err) {
		t.Errorf("world data left: %v", err)
	}
}

func TestScopeAndGlobalActivation(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "theme", "1"))
	if err := m.ActivateGlobal("theme"); err == nil {
		t.Error("world package activated client-wide")
	}
	if err := m.SetScope("theme", ScopeGlobal, false); err == nil {
		t.Error("client-wide without the client-level approval")
	}
	if err := m.SetScope("theme", ScopeGlobal, true); err != nil {
		t.Fatal(err)
	}
	e, _ := m.Library().Entry("theme")
	if e.Scope != ScopeGlobal || e.GlobalApproved.IsZero() {
		t.Fatalf("entry: %+v", e)
	}
	if err := m.ActivateGlobal("theme"); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(m.GlobalDataDir("theme")); err != nil || !st.IsDir() || m.GlobalDataDir("theme") != filepath.Join(m.o.DataDir, "packages", "global", "theme") {
		t.Errorf("global data folder: %v", err)
	}
	if err := m.SetGlobalExcluded("theme", "Dune", true); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.ActivationState("Dune", "theme"); st != ActExcluded {
		t.Errorf("excluded: %s", st)
	}
	if st, _ := m.ActivationState("Achaea", "theme"); st != ActWaiting {
		t.Errorf("global, no runtime yet: %s", st)
	}
	if err := m.SetScope("theme", ScopeWorld, false); err == nil {
		t.Error("narrowed while active client-wide")
	}
	_ = m.DeactivateGlobal("theme")
	if err := m.SetScope("theme", ScopeWorld, false); err != nil {
		t.Fatal(err)
	}
	// the global activation keeps the library copy when the last world drops it
	done, _, _ := finish(t)
	_ = m.SetScope("theme", ScopeGlobal, true)
	_ = m.ActivateGlobal("theme")
	m.Uninstall("W", "theme", done)
	if _, ok := m.Library().Entry("theme"); !ok {
		t.Error("library copy removed while client-wide")
	}
	items := m.LibraryItems()
	if len(items) != 1 || items[0].Global == nil || items[0].State != LibActive {
		t.Errorf("items: %+v", items)
	}
}

func TestAutoAddRules(t *testing.T) {
	r := &AutoAddRule{GameTypes: []string{"mush"}, Excluded: []string{"dune"}}
	for _, c := range []struct {
		world, gt string
		want      bool
	}{{"A", "cobramush", true}, {"A", "pennmush", true}, {"A", "mush", true}, {"A", "diku", false}, {"A", "", false},
		{"A", "auto", false}, {"Dune", "cobramush", false}} {
		if got := r.Matches(c.world, c.gt); got != c.want {
			t.Errorf("Matches(%s, %s) = %v", c.world, c.gt, got)
		}
	}
	if !(&AutoAddRule{All: true}).Matches("X", "") || (*AutoAddRule)(nil).Matches("X", "pennmush") {
		t.Error("all / nil")
	}
	if !(&AutoAddRule{GameTypes: []string{"cobramush"}}).Matches("X", "cobramush") || (&AutoAddRule{GameTypes: []string{"cobramush"}}).Matches("X", "pennmush") {
		t.Error("kind")
	}

	gameTypes := map[string]string{"Achaea": "ironrealms", "Cobra": "cobramush"}
	ft := &fakeTarget{loaded: map[string]int{}}
	m := NewManager(Options{DataDir: t.TempDir(), Target: func(string) Target { return ft }, Asker: answer(true),
		GameType: func(w string) string { return gameTypes[w] }})
	install(t, m, "Home", writePack(t, "mapper", "1"))
	install(t, m, "Home", writePack(t, "mushtools", "1"))
	if err := m.Library().SetAutoAdd("mapper", &AutoAddRule{All: true}); err != nil {
		t.Fatal(err)
	}
	if err := m.Library().SetAutoAdd("mushtools", &AutoAddRule{GameTypes: []string{"MUSH"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Library().SetAutoAdd("mapper", &AutoAddRule{GameTypes: []string{"nonsense"}}); err == nil {
		t.Error("unknown game type accepted")
	}
	e, _ := m.Library().Entry("mushtools")
	if e.AutoAdd == nil || e.AutoAdd.GameTypes[0] != "mush" {
		t.Fatalf("stored rule: %+v", e.AutoAdd)
	}
	if got := strings.Join(m.AutoAddFor("Cobra", "cobramush"), ","); got != "mapper,mushtools" {
		t.Errorf("AutoAddFor: %s", got)
	}
	// a new world gets its packages when its runtime attaches
	ft.loaded = map[string]int{}
	m.Attach("Cobra", ft)
	r1, ok1 := m.Get("Cobra", "mapper")
	_, ok2 := m.Get("Cobra", "mushtools")
	if !ok1 || !ok2 || r1.Trust != TrustUser || r1.Origin != "rule" || ft.loaded["mapper"] != 1 || ft.loaded["mushtools"] != 1 {
		t.Fatalf("auto-added: %v %v %+v %v", ok1, ok2, r1, ft.loaded)
	}
	// a world whose type is not known yet gets only the all-worlds rule, the rest on detection
	m.Attach("New", ft)
	if _, ok := m.Get("New", "mushtools"); ok {
		t.Error("type rule applied before the type was known")
	}
	if got := m.GameTypeSettled("New", "pennmush"); len(got) != 1 || got[0] != "mushtools" {
		t.Errorf("settled: %v", got)
	}
	if !m.isLoaded("New", "mushtools") {
		t.Error("not loaded after detection settled")
	}
	// a type change away keeps it
	if got := m.GameTypeSettled("New", "diku"); len(got) != 0 {
		t.Errorf("type change: %v", got)
	}
	if _, ok := m.Get("New", "mushtools"); !ok {
		t.Error("removed on a type change")
	}
	// removing an auto-added package excludes the world from the rule
	done, _, _ := finish(t)
	m.Uninstall("Cobra", "mapper", done)
	e, _ = m.Library().Entry("mapper")
	if !hasKey(e.AutoAdd.Excluded, "cobra") {
		t.Fatalf("exclusion: %+v", e.AutoAdd)
	}
	m.Attach("Cobra", ft)
	if _, ok := m.Get("Cobra", "mapper"); ok {
		t.Error("re-added to an excluded world")
	}
	if err := m.Library().SetAutoAddExcluded("mapper", "Cobra", false); err != nil {
		t.Fatal(err)
	}
	if got := m.AutoAddFor("Cobra", "cobramush"); len(got) != 1 {
		t.Errorf("include again: %v", got)
	}
	// turning a rule off keeps the exclusions
	_ = m.Library().SetAutoAddExcluded("mapper", "Dune", true)
	_ = m.Library().SetAutoAdd("mapper", nil)
	e, _ = m.Library().Entry("mapper")
	if e.AutoAdd.On() || !hasKey(e.AutoAdd.Excluded, "dune") {
		t.Errorf("rule off: %+v", e.AutoAdd)
	}
}

// buildWPK packs a world package.
func buildWPK(t *testing.T, id, version string) []byte {
	t.Helper()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "init.lua"), []byte("x = 1"), 0o644)
	data, _, err := pkg.Pack(src, pkg.WPKManifest{ID: id, Version: version, Kind: "world-package", Lang: "lua", Entry: "init.lua"})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWPKGoesToTheLibrary(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	data := buildWPK(t, "generic-map", "1.2.0")
	wr := &wpkRelease{signer: "k1", rel: pkg.Release{Version: "1.2.0", URL: "https://x/generic-map-1.2.0.wpk", SHA256: sumOf(data)}}
	wr.entry.ID, wr.entry.Title = "generic-map", "Generic map"
	done, msg, gotErr := finish(t)
	m.commitWPK(Request{World: "W"}, wr, data, done)
	if *gotErr != nil {
		t.Fatalf("%q %v", *msg, *gotErr)
	}
	m.commitWPK(Request{World: "V"}, wr, data, done)
	r, _ := m.Get("W", "generic-map")
	r2, _ := m.Get("V", "generic-map")
	want := filepath.Join(m.o.DataDir, "packages", "library", "generic-map", "1.2.0")
	if r.Path != want || r2.Path != want || r.Entry != "init.lua" || r.Lang != "lua" || r.Signer != "k1" || ft.loaded["generic-map"] == 0 {
		t.Fatalf("records: %+v %+v", r, r2)
	}
	if _, err := os.Stat(m.wpkDir("W", "generic-map")); !os.IsNotExist(err) {
		t.Error("per-world .wpk folder written")
	}
	// a release that is not a world package never reaches the library
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "a.lua"), []byte("x"), 0o644)
	lib, _, _ := pkg.Pack(src, pkg.WPKManifest{ID: "notes", Version: "1", Kind: "extension", Entry: "a.lua"})
	wr2 := &wpkRelease{rel: pkg.Release{Version: "1", SHA256: sumOf(lib)}}
	wr2.entry.ID = "notes"
	m.commitWPK(Request{World: "W"}, wr2, lib, done)
	if *gotErr == nil {
		t.Error("an extension installed as a world package")
	}
	if _, ok := m.Library().Entry("notes"); ok {
		t.Error("refused release left in the library")
	}
	// tampering with the shared copy breaks it for both worlds
	f := filepath.Join(want, "init.lua")
	_ = os.Chmod(f, 0o644)
	_ = os.WriteFile(f, []byte("evil()"), 0o644)
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	ft2 := &fakeTarget{loaded: map[string]int{}}
	m2.Attach("V", ft2)
	if ft2.loaded["generic-map"] != 0 {
		t.Error("tampered .wpk loaded")
	}
}

func TestLibrarySurvivesConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	a, b := OpenLibrary(dir), OpenLibrary(dir)
	fill := func(d string) error { return os.WriteFile(filepath.Join(d, "f"), []byte(d), 0o644) }
	if _, err := a.Add(NewCopy{ID: "one", Kind: KindWPK, Version: LibVersion{Version: "1", SHA256: "aa"}, Fill: func(d string) error {
		_ = os.MkdirAll(d, 0o755)
		return fill(d)
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Add(NewCopy{ID: "two", Kind: KindWPK, Version: LibVersion{Version: "1", SHA256: "bb"}, Fill: func(d string) error {
		_ = os.MkdirAll(d, 0o755)
		return fill(d)
	}}); err != nil {
		t.Fatal(err)
	}
	if len(a.Entries()) != 2 || len(b.Entries()) != 2 {
		t.Errorf("one writer lost the other's entry: %d %d", len(a.Entries()), len(b.Entries()))
	}
	if _, err := a.Add(NewCopy{ID: "bad", Kind: KindWPK, Version: LibVersion{SHA256: "cc"}, Fill: func(string) error { return errors.New("no") }}); err == nil {
		t.Error("failed fill accepted")
	}
	if _, err := os.Stat(filepath.Join(a.Dir(), "bad")); err == nil {
		if ents, _ := os.ReadDir(filepath.Join(a.Dir(), "bad")); len(ents) > 0 {
			t.Errorf("partial copy left: %v", ents)
		}
	}
}
