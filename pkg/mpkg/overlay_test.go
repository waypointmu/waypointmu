// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/vfs"
)

func viewOf(t *testing.T, r Record) vfs.FS {
	t.Helper()
	v, err := OpenView(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.(interface{ Close() error }).Close() })
	return v
}

// Two worlds run one library copy; each writes through its own view and never sees the other's
// writes; the library copy does not change; "reset this world's data" gives the package's own
// files back in that world only.
func TestViewPerWorldAndReset(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := writePack(t, "pack", "1.0")
	install(t, m, "Achaea", src)
	install(t, m, "Dune", src)
	ra, _ := m.Get("Achaea", "pack")
	rd, _ := m.Get("Dune", "pack")
	if ra.Path != rd.Path || ra.Data == rd.Data || ra.Data != m.DataDir("Achaea", "pack") {
		t.Fatalf("records: %+v %+v", ra, rd)
	}
	for _, r := range []Record{ra, rd} {
		if st, err := os.Stat(r.Data); err != nil || !st.IsDir() {
			t.Fatalf("data folder of %s: %v", r.World, err)
		}
	}
	va, vd := viewOf(t, ra), viewOf(t, rd)
	if err := va.WriteFile("settings.lua", []byte("achaea")); err != nil {
		t.Fatal(err)
	}
	if err := va.Remove("pack.xml"); err != nil {
		t.Fatal(err)
	}
	if err := vd.Mkdir("plugins"); err != nil {
		t.Fatal(err)
	}
	if err := vd.WriteFile("plugins/p.lua", []byte("dune")); err != nil {
		t.Fatal(err)
	}
	if _, err := vd.Stat("settings.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Dune sees Achaea's file: %v", err)
	}
	if _, err := vd.Stat("pack.xml"); err != nil {
		t.Errorf("Dune lost the file Achaea removed: %v", err)
	}
	if _, err := va.Stat("plugins"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Achaea sees Dune's folder: %v", err)
	}
	if err := m.Library().Verify("pack", ra.LibKey); err != nil {
		t.Fatalf("the library copy changed: %v", err)
	}
	// the package is loaded again from a clean view after a reset
	before := ft.loaded["pack"]
	msg, err := m.ResetData("Achaea", "pack")
	if err != nil || !strings.Contains(msg, "reset") {
		t.Fatalf("reset: %q %v", msg, err)
	}
	if ft.loaded["pack"] == 0 || before == 0 {
		t.Errorf("not running after the reset: %v", ft.loaded)
	}
	ra2, _ := m.Get("Achaea", "pack")
	va2 := viewOf(t, ra2)
	if _, err := va2.Stat("settings.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Achaea's write survived the reset: %v", err)
	}
	if _, err := va2.Stat("pack.xml"); err != nil {
		t.Errorf("the removed file is not back after the reset: %v", err)
	}
	if b, _ := vd.ReadFile("plugins/p.lua"); string(b) != "dune" {
		t.Error("resetting Achaea touched Dune's data")
	}
	// removing the package from one world removes its data there only
	done, _, gotErr := finish(t)
	m.Uninstall("Dune", "pack", done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	if _, err := os.Stat(rd.Data); !os.IsNotExist(err) {
		t.Errorf("Dune's data left: %v", err)
	}
	if _, err := os.Stat(ra.Data); err != nil {
		t.Errorf("Achaea's data removed with Dune's: %v", err)
	}
}

// An upgrade starts the world's view clean, as Mudlet's upgrade replaces the package's folder;
// a failed upgrade puts the old data back.
func TestViewUpgrade(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "pack", "1.0"))
	r, _ := m.Get("W", "pack")
	if err := viewOf(t, r).WriteFile("settings.lua", []byte("old")); err != nil {
		t.Fatal(err)
	}
	done, _, gotErr := finish(t)
	src2 := writePack(t, "pack", "2.0")
	m.Install(Request{World: "W", Arg: src2, Origin: "update"}, done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	r2, _ := m.Get("W", "pack")
	if r2.LibKey != "2.0" || r2.Data != r.Data {
		t.Fatalf("upgraded: %+v", r2)
	}
	if _, err := viewOf(t, r2).Stat("settings.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old version's data survived the upgrade: %v", err)
	}
	if _, err := os.Stat(r.Data + ".previous"); !os.IsNotExist(err) {
		t.Errorf("backup left: %v", err)
	}
}

// Phase B's interim per-world folder (MudletHome/packages/<name>, schema 2 "data") becomes the
// view's writes: files that differ from the library copy are kept, files the folder lost are
// whiteouts, and the folder is kept as *.pre-library.
func TestLegacyFolderBecomesView(t *testing.T) {
	m, _, logs := newTestManager(t, answer(true))
	install(t, m, "Achaea", writePack(t, "pack", "1.0"))
	r, _ := m.Get("Achaea", "pack")
	old := m.legacyMudletDir("Achaea", "pack")
	// the folder as phase B left it: a copy of the library copy the package then wrote into
	if err := copyTree(r.Path, old); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(old, "settings.lua"), "mine")
	writeFile(t, filepath.Join(old, "plugins", "dl.lua"), "downloaded")
	if err := os.Remove(filepath.Join(old, "config.lua")); err != nil {
		t.Fatal(err)
	}
	var d diskIndex
	readJSON(t, m.indexPath("Achaea"), &d)
	d.Activations[0].Data = old
	if err := writeJSON(m.indexPath("Achaea"), d); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(r.Data)

	m2 := NewManager(Options{DataDir: m.o.DataDir, Output: func(_, s string) { *logs = append(*logs, s) }})
	r2, _ := m2.Get("Achaea", "pack")
	if r2.Path != r.Path || r2.Data != r.Data || r2.legacy != "" {
		t.Fatalf("record: %+v", r2)
	}
	v := viewOf(t, r2)
	if b, _ := v.ReadFile("settings.lua"); string(b) != "mine" {
		t.Error("the package's own write was lost")
	}
	if b, _ := v.ReadFile("plugins/dl.lua"); string(b) != "downloaded" {
		t.Error("the downloaded plugin was lost")
	}
	if _, err := v.Stat("config.lua"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file the folder no longer had came back: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r2.Data, "pack.xml")); !os.IsNotExist(err) {
		t.Error("an unchanged file was copied into the data")
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old folder is still in place")
	}
	if b, _ := os.ReadFile(filepath.Join(old+PreLibrary, "settings.lua")); string(b) != "mine" {
		t.Error("the old folder was not kept as .pre-library")
	}
	var after diskIndex
	readJSON(t, m.indexPath("Achaea"), &after)
	if after.Activations[0].Data != "" {
		t.Errorf("index still names the old folder: %+v", after.Activations[0])
	}
	if !strings.Contains(strings.Join(*logs, "\n"), "now runs from the library copy") {
		t.Errorf("not logged: %v", *logs)
	}
	// a later start changes nothing
	idx1, _ := os.ReadFile(m.indexPath("Achaea"))
	m3 := NewManager(Options{DataDir: m.o.DataDir})
	m3.List("Achaea")
	if idx2, _ := os.ReadFile(m.indexPath("Achaea")); !bytes.Equal(idx1, idx2) {
		t.Error("second start rewrote the index")
	}
}

// A folder that cannot be moved keeps the package running from it; it is tried again later.
func TestLegacyFolderFailureKeepsRunning(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "Achaea", writePack(t, "pack", "1.0"))
	r, _ := m.Get("Achaea", "pack")
	old := m.legacyMudletDir("Achaea", "pack")
	writeFile(t, filepath.Join(old, "settings.lua"), "mine")
	var d diskIndex
	readJSON(t, m.indexPath("Achaea"), &d)
	d.Activations[0].Data = old
	_ = writeJSON(m.indexPath("Achaea"), d)
	// the data folder's place is taken by a file: the view cannot be made
	_ = os.RemoveAll(r.Data)
	writeFile(t, r.Data, "in the way")
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	r2, _ := m2.Get("Achaea", "pack")
	if r2.Path != old || r2.legacy != old {
		t.Fatalf("record: %+v", r2)
	}
	v := viewOf(t, r2)
	if b, _ := v.ReadFile("settings.lua"); string(b) != "mine" {
		t.Error("not running from its old folder")
	}
	_ = os.Remove(r.Data)
	m3 := NewManager(Options{DataDir: m.o.DataDir})
	if r3, _ := m3.Get("Achaea", "pack"); r3.legacy != "" || r3.Path != r.Path {
		t.Errorf("not moved on the next start: %+v", r3)
	}
}

// countTarget counts every load.
type countTarget struct {
	fakeTarget
	loads int
}

func (c *countTarget) LoadMudlet(r Record, a *Archive, install bool) error {
	c.loads++
	return c.fakeTarget.LoadMudlet(r, a, install)
}

type worldTargets map[string]*countTarget

func (w worldTargets) get(world string) Target {
	if w[world] == nil {
		w[world] = &countTarget{fakeTarget: fakeTarget{loaded: map[string]int{}}}
	}
	return w[world]
}

// Module sync (25 1.4): one linked file active in two worlds; edits are saved back only with sync
// on, and the other worlds running it with sync on load it again.
func TestModuleSync(t *testing.T) {
	tg := worldTargets{}
	m := NewManager(Options{DataDir: t.TempDir(), Target: tg.get, Asker: answer(true), Now: func() time.Time { return time.Unix(0, 0) }})
	file := filepath.Join(t.TempDir(), "mod.xml")
	writeFile(t, file, sampleXML)
	for _, w := range []string{"A", "B", "C"} {
		done, _, gotErr := finish(t)
		m.Link(w, file, done)
		if *gotErr != nil {
			t.Fatalf("link in %s: %v", w, *gotErr)
		}
	}
	if on, err := m.ModuleSync("A", "mod"); err != nil || on {
		t.Fatalf("default sync: %v %v", on, err)
	}
	if _, err := m.ModuleSync("A", "nope"); err == nil {
		t.Error("sync of a module that does not exist")
	}
	edited := []byte(strings.Replace(sampleXML, "</MudletPackage>", "<!-- edited --></MudletPackage>", 1))
	// sync off: not written
	if err := m.SaveModule("A", "mod", edited); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != sampleXML {
		t.Fatal("a module with sync off was written")
	}
	for _, w := range []string{"A", "B"} {
		if err := m.SetModuleSync(w, "mod", true); err != nil {
			t.Fatal(err)
		}
	}
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	if on, _ := m2.ModuleSync("B", "mod"); !on {
		t.Error("sync not kept in the world's index")
	}
	loadsB, loadsC := tg["B"].loads, tg["C"].loads
	if err := m.SaveModule("A", "mod", edited); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); !bytes.Equal(b, edited) {
		t.Fatal("the synced module was not written back")
	}
	if tg["B"].loaded["mod"] != 1 || tg["C"].loaded["mod"] != 1 {
		t.Errorf("loaded: B %v C %v", tg["B"].loaded, tg["C"].loaded)
	}
	// B loads it again (sync on), C does not (sync off), A made the edit
	if tg["B"].loads != loadsB+1 || tg["C"].loads != loadsC {
		t.Errorf("loads: B %d->%d C %d->%d", loadsB, tg["B"].loads, loadsC, tg["C"].loads)
	}
}
