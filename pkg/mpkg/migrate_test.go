// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// legacy is a data folder as builds before the library left it: per-world schema 1 indexes,
// Mudlet packages unpacked in the world's Mudlet area, .wpk packages in packages/<world>/wpk/,
// and extensions.json.
type legacy struct {
	data, src, linked, devDir string
	packArchive               []byte
	index                     map[string][]byte // world -> the schema 1 index.json bytes
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeLegacy(t *testing.T) *legacy {
	t.Helper()
	l := &legacy{data: t.TempDir(), index: map[string][]byte{}}
	tmp := t.TempDir()
	l.packArchive = makeZip(t, map[string]string{"config.lua": "mpackage='pack'\nversion='1.0'", "pack.xml": sampleXML})
	l.src = filepath.Join(tmp, "pack.mpackage")
	_ = os.WriteFile(l.src, l.packArchive, 0o644)
	mud := func(world, name string) string { return filepath.Join(l.data, "mudlet", world, "packages", name) }
	// pack: unpacked from a file still on disk, plus a file the package wrote into its folder
	a, err := ReadArchive("pack.mpackage", l.packArchive)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"achaea", "dune"} {
		if err := a.Unpack(mud(w, "pack")); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(mud("achaea", "pack"), "settings.txt"), "written by the package")
	// gone: installed from a URL, its archive not at hand
	writeFile(t, filepath.Join(mud("achaea", "gone"), "gone.xml"), sampleXML)
	// nexus-ui: a game's offer
	writeFile(t, filepath.Join(mud("achaea", "nexus-ui"), "ui.xml"), sampleXML)
	// generic-map: a .wpk
	wpk := filepath.Join(l.data, "packages", "achaea", "wpk", "generic-map")
	writeFile(t, filepath.Join(wpk, "init.lua"), "x = 1")
	// mine: linked
	l.linked = filepath.Join(tmp, "mine")
	writeFile(t, filepath.Join(l.linked, "mine.xml"), sampleXML)
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	recs := []*Record{
		{Name: "pack", Kind: KindMudlet, Path: mud("achaea", "pack"), Source: l.src, Origin: OriginFile, SHA256: sumOf(l.packArchive), Version: "1.0",
			Enabled: true, Info: map[string]string{"mpackage": "pack", "version": "1.0"}, Installed: t0, Grants: []string{"fs:read:/profile/shared"}, Priority: 3},
		{Name: "gone", Kind: KindMudlet, Path: mud("achaea", "gone"), Source: "https://example.invalid/gone.mpackage", Origin: OriginURL, SHA256: "11", Installed: t0.Add(time.Hour)},
		{Name: "generic-map", Kind: KindWPK, Path: wpk, Source: "https://x/generic-map.wpk", Origin: OriginRegistry, SHA256: "22", Version: "1.2.0",
			Signer: "k1", Lang: "lua", Entry: "init.lua", Enabled: true, Installed: t0.Add(2 * time.Hour)},
		{Name: "mine", Kind: KindMudlet, Linked: true, Path: l.linked, Source: l.linked, Origin: OriginLink, Enabled: true, Installed: t0.Add(3 * time.Hour)},
		{Name: "nexus-ui", Kind: KindMudlet, Path: mud("achaea", "nexus-ui"), Source: "https://game/ui.mpackage", Origin: OriginGame, SHA256: "33", Version: "2",
			Enabled: true, Installed: t0.Add(4 * time.Hour)},
		{Name: "lost", Kind: KindWPK, Path: filepath.Join(l.data, "packages", "achaea", "wpk", "lost"), Origin: OriginRegistry, SHA256: "44", Entry: "init.lua",
			Enabled: true, Installed: t0.Add(5 * time.Hour)},
	}
	l.writeIndex(t, "achaea", recs, []string{"https://game/old\x001"}, true)
	l.writeIndex(t, "dune", []*Record{{Name: "pack", Kind: KindMudlet, Path: mud("dune", "pack"), Source: l.src, Origin: OriginFile,
		SHA256: sumOf(l.packArchive), Version: "1.0", Enabled: true, Installed: t0}}, nil, false)
	// extensions.json
	l.devDir = filepath.Join(tmp, "wpmu-ui-dev")
	_ = os.MkdirAll(l.devDir, 0o755)
	ext, _ := json.Marshal(map[string]any{
		"global": map[string]bool{"notes-ext": false, "cmcp-0.2": true},
		"worlds": map[string]map[string]bool{"dune": {"cmcp-0.2": false}, "achaea": {"notes-ext": true, "wpmu-ui": false}},
		"dev":    map[string]string{"wpmu-ui": l.devDir},
	})
	writeFile(t, filepath.Join(l.data, "extensions.json"), string(ext))
	return l
}

func (l *legacy) writeIndex(t *testing.T, world string, recs []*Record, declined []string, noticed bool) {
	t.Helper()
	b, err := json.MarshalIndent(map[string]any{"schema": 1, "packages": recs, "declined": declined, "push_noticed": noticed}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	l.index[world] = b
	writeFile(t, filepath.Join(l.data, "packages", world, "index.json"), string(b))
}

func TestMigrateWorlds(t *testing.T) {
	l := makeLegacy(t)
	var logs []string
	ft := &fakeTarget{loaded: map[string]int{}}
	m := NewManager(Options{DataDir: l.data, Target: func(string) Target { return ft }, Output: func(_, s string) { logs = append(logs, s) }})
	recs := m.List("Achaea")
	var names []string
	for _, r := range recs {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "pack,gone,generic-map,mine,nexus-ui,lost" {
		t.Fatalf("order: %v", names)
	}
	by := map[string]Record{}
	for _, r := range recs {
		by[r.Name] = r
	}
	pack := by["pack"]
	if pack.LibKey != "1.0" || pack.Path != filepath.Join(l.data, "packages", "library", "pack", "1.0") || pack.Data != m.DataDir("Achaea", "pack") ||
		!pack.Enabled || pack.Priority != 3 ||
		len(pack.Grants) != 1 || pack.Source != l.src || pack.Origin != OriginFile || pack.Trust != TrustUser || pack.World != "Achaea" {
		t.Fatalf("pack: %+v", pack)
	}
	// what the package wrote in its old folder is the writes of its view; the files that equal
	// the library copy are not copied; the old folder is kept as .pre-library
	if b, _ := os.ReadFile(filepath.Join(pack.Data, "settings.txt")); string(b) != "written by the package" {
		t.Error("the world's data was lost")
	}
	if _, err := os.Stat(filepath.Join(pack.Data, "pack.xml")); !os.IsNotExist(err) {
		t.Errorf("an unchanged file was copied into the world's data: %v", err)
	}
	oldPack := filepath.Join(l.data, "mudlet", "achaea", "packages", "pack")
	if _, err := os.Stat(oldPack); !os.IsNotExist(err) {
		t.Error("the old Mudlet folder is still in place")
	}
	if b, _ := os.ReadFile(filepath.Join(oldPack+PreLibrary, "settings.txt")); string(b) != "written by the package" {
		t.Error("the old Mudlet folder was not kept as .pre-library")
	}
	v, err := OpenView(pack)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := v.ReadFile("settings.txt"); string(b) != "written by the package" {
		t.Error("the view does not show the package's own write")
	}
	if _, err := v.Stat("pack.xml"); err != nil {
		t.Errorf("the view does not show the library copy: %v", err)
	}
	v.(interface{ Close() error }).Close()
	e, _ := m.Library().Entry("pack")
	if len(e.Versions) != 1 || e.Versions[0].Snapshot {
		t.Fatalf("pack in the library: %+v", e.Versions)
	}
	if _, err := os.Stat(filepath.Join(e.Versions[0].Path, "settings.txt")); !os.IsNotExist(err) {
		t.Error("the library copy should be the original archive, not the world's folder")
	}
	if g := by["gone"]; g.Enabled || g.LibKey == "" {
		t.Errorf("gone: %+v", g)
	}
	if e, _ := m.Library().Entry("gone"); !e.Versions[0].Snapshot {
		t.Error("gone should be a snapshot of its folder")
	}
	wpk := by["generic-map"]
	wantWPK := filepath.Join(l.data, "packages", "library", "generic-map", "1.2.0")
	if wpk.Path != wantWPK || wpk.Entry != "init.lua" || wpk.Signer != "k1" || wpk.Lang != "lua" {
		t.Fatalf("generic-map: %+v", wpk)
	}
	oldWPK := filepath.Join(l.data, "packages", "achaea", "wpk", "generic-map")
	if _, err := os.Stat(oldWPK); !os.IsNotExist(err) {
		t.Error("old .wpk folder still in place")
	}
	if _, err := os.Stat(filepath.Join(oldWPK+PreLibrary, "init.lua")); err != nil {
		t.Errorf("old .wpk folder not kept as .pre-library: %v", err)
	}
	if mine := by["mine"]; !mine.Linked || mine.Path != l.linked || mine.LibKey != "linked" {
		t.Errorf("mine: %+v", mine)
	}
	nx := by["nexus-ui"]
	ne, _ := m.Library().Entry("nexus-ui")
	if nx.Trust != TrustGame || ne.Trust != TrustGame || !hasKey(ne.Versions[0].OriginWorlds, "achaea") {
		t.Errorf("nexus-ui: %+v %+v", nx, ne)
	}
	if lost := by["lost"]; lost.LibKey != "" {
		t.Errorf("lost: %+v", lost)
	}
	if _, err := m.Enable("Achaea", "lost"); err == nil || !strings.Contains(err.Error(), "retired .wpk format") {
		t.Errorf("lost enable: %v", err)
	}
	// the files: schema 2 index, the old one kept
	var d diskIndex
	readJSON(t, m.indexPath("Achaea"), &d)
	if d.Schema != 2 || len(d.Activations) != 6 || len(d.Declined) != 1 || !d.PushNoticed {
		t.Fatalf("index: %+v", d)
	}
	if b, _ := os.ReadFile(m.indexPath("Achaea") + PreLibrary); !bytes.Equal(b, l.index["achaea"]) {
		t.Error("index.json.pre-library differs from the old index")
	}
	if !strings.Contains(strings.Join(logs, "\n"), "moved to the library") {
		t.Errorf("not logged: %v", logs)
	}
	// dune's pack is the same file: one library version
	if r, _ := m.Get("Dune", "pack"); r.LibKey != "1.0" {
		t.Errorf("dune: %+v", r)
	}
	if e, _ := m.Library().Entry("pack"); len(e.Versions) != 1 {
		t.Errorf("dedupe: %d versions", len(e.Versions))
	}
	// the migrated world runs
	m.Attach("Achaea", ft)
	// (a package from a .wpk is kept and listed, and no longer runs)
	if ft.loaded["pack"] != 1 || ft.loaded["generic-map"] != 0 || ft.loaded["mine"] != 1 || ft.loaded["gone"] != 0 {
		t.Errorf("attach: %v", ft.loaded)
	}

	// idempotent: another start changes nothing
	lib1, _ := os.ReadFile(m.Library().Path())
	idx1, _ := os.ReadFile(m.indexPath("Achaea"))
	m2 := NewManager(Options{DataDir: l.data})
	if len(m2.List("Achaea")) != 6 || len(m2.List("Dune")) != 1 {
		t.Fatal("second start")
	}
	lib2, _ := os.ReadFile(m.Library().Path())
	idx2, _ := os.ReadFile(m.indexPath("Achaea"))
	if !bytes.Equal(lib1, lib2) || !bytes.Equal(idx1, idx2) {
		t.Error("a second start changed the migrated files")
	}
	// a migration that stopped half way (the old index back, the .wpk folder already renamed)
	// finishes from what the library holds
	_ = os.WriteFile(m.indexPath("Achaea"), l.index["achaea"], 0o644)
	m3 := NewManager(Options{DataDir: l.data})
	r3, ok := m3.Get("Achaea", "generic-map")
	if !ok || r3.Path != wantWPK || r3.LibKey != "1.2.0" {
		t.Fatalf("rerun: %+v", r3)
	}
	if e, _ := m3.Library().Entry("pack"); len(e.Versions) != 1 {
		t.Errorf("rerun duplicated: %+v", e.Versions)
	}
}

func TestMigrationFailureIsReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the test cannot write")
	}
	l := makeLegacy(t)
	dir := filepath.Join(l.data, "packages", "dune")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	var logs []string
	m := NewManager(Options{DataDir: l.data, Output: func(_, s string) { logs = append(logs, s) }})
	recs := m.List("Dune")
	if len(recs) != 1 || recs[0].Name != "pack" || recs[0].Path != filepath.Join(l.data, "mudlet", "dune", "packages", "pack") {
		t.Fatalf("old list: %+v", recs)
	}
	if _, err := m.Disable("Dune", "pack"); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("change to a world that failed to migrate: %v", err)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "could not be moved to the library") {
		t.Errorf("not logged: %v", logs)
	}
	// the old index is untouched
	if b, _ := os.ReadFile(filepath.Join(dir, "index.json")); !bytes.Equal(b, l.index["dune"]) {
		t.Error("old index changed")
	}
	// fixed: the next start migrates it
	_ = os.Chmod(dir, 0o755)
	m2 := NewManager(Options{DataDir: l.data})
	if r, _ := m2.Get("Dune", "pack"); r.LibKey == "" {
		t.Errorf("after the fix: %+v", r)
	}
}

func TestMigrateExtensions(t *testing.T) {
	l := makeLegacy(t)
	s := LoadExtSwitches(l.data)
	if _, err := os.Stat(filepath.Join(l.data, "extensions.json"+PreLibrary)); err != nil {
		t.Fatalf("extensions.json not kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(l.data, "extensions.json")); !os.IsNotExist(err) {
		t.Error("extensions.json still in place")
	}
	checks := []struct {
		world, id string
		want      bool
	}{{"Dune", "cmcp-0.2", false}, {"Achaea", "cmcp-0.2", true}, {"", "cmcp-0.2", true}, {"Achaea", "notes-ext", true},
		{"Other", "notes-ext", false}, {"", "notes-ext", false}, {"Achaea", "wpmu-ui", false}, {"Dune", "wpmu-ui", true}, {"Dune", "never-seen", true}}
	for _, c := range checks {
		if got := s.Enabled(c.world, c.id); got != c.want {
			t.Errorf("Enabled(%q, %q) = %v", c.world, c.id, got)
		}
	}
	if o := s.Override("Achaea", "notes-ext"); o == nil || !*o {
		t.Errorf("override: %v", o)
	}
	if s.GlobalOn("notes-ext") || !s.GlobalOn("cmcp-0.2") || s.Dev("wpmu-ui") != l.devDir {
		t.Errorf("global/dev: %v %v %q", s.GlobalOn("notes-ext"), s.GlobalOn("cmcp-0.2"), s.Dev("wpmu-ui"))
	}
	acts := OpenActivations(l.data)
	if a, ok := acts.Get(EveryWorld, "cmcp-0.2"); !ok || a.State != StateActive || !hasKey(a.Excluded, "dune") {
		t.Errorf("cmcp-0.2: %+v", a)
	}
	if a, ok := acts.Get("", "notes-ext"); !ok || a.State != StateInactive || !hasKey(a.Included, "achaea") {
		t.Errorf("notes-ext: %+v", a)
	}
	if e, ok := OpenLibrary(l.data).Entry("wpmu-ui"); !ok || e.Kind != KindExtension || !e.Versions[0].Linked {
		t.Errorf("dev folder: %+v", e)
	}
	// changes round-trip through activations.json
	if err := s.Set("Achaea", "cmcp-0.2", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("", "notes-ext", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear("Achaea", "notes-ext"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDev("wpmu-ui", ""); err != nil {
		t.Fatal(err)
	}
	s2 := LoadExtSwitches(l.data)
	if s2.Enabled("Achaea", "cmcp-0.2") || !s2.Enabled("Other", "notes-ext") || s2.Override("Achaea", "notes-ext") != nil || s2.Dev("wpmu-ui") != "" {
		t.Errorf("round trip: %v %v %v %q", s2.Enabled("Achaea", "cmcp-0.2"), s2.Enabled("Other", "notes-ext"), s2.Override("Achaea", "notes-ext"), s2.Dev("wpmu-ui"))
	}
	if _, ok := OpenLibrary(l.data).Entry("wpmu-ui"); ok {
		t.Error("dev entry left in the library")
	}
	// a library package activated client-wide is left alone by the switches
	if err := OpenActivations(l.data).Mutate(func(f *activationsFile) error { f.put("", "theme").State = StateActive; return nil }); err != nil {
		t.Fatal(err)
	}
	_ = s2.Set("Dune", "notes-ext", false)
	if a, ok := OpenActivations(l.data).Get("", "theme"); !ok || a.State != StateActive {
		t.Errorf("theme: %+v", a)
	}
	// a fresh data folder: no file, nothing migrated; extensions on, except cmcp-0.2, a package
	// the user activates (25 4.5)
	fresh := t.TempDir()
	if s := LoadExtSwitches(fresh); !s.Enabled("W", "wpmu-ui") || s.Enabled("W", "cmcp-0.2") {
		t.Errorf("fresh: wpmu-ui %v, cmcp-0.2 %v", s.Enabled("W", "wpmu-ui"), s.Enabled("W", "cmcp-0.2"))
	}
	if _, err := os.Stat(filepath.Join(fresh, "packages", "activations.json")); !os.IsNotExist(err) {
		t.Error("fresh: activations.json written without a change")
	}
}
