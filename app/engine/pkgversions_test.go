// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeVersioned writes a Mudlet package file of a version (its config.lua says which).
func writeVersioned(t *testing.T, path, name, version string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for n, body := range map[string]string{
		"config.lua": `mpackage = "` + name + `"` + "\n" + `version = "` + version + `"` + "\n",
		name + ".xml": `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE MudletPackage><MudletPackage version="1.001">` +
			`<ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>ver_` + name + ` = "` + version + `"</script>` +
			`<eventHandlerList/></Script></ScriptPackage></MudletPackage>`,
	} {
		w, err := z.Create(n)
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func versionIn(t *testing.T, e *Engine, id, world string) PkgVersion {
	t.Helper()
	for _, w := range libItem(t, e.Library([]string{world}), id).Worlds {
		if w.World == world && w.Ver != nil {
			return *w.Ver
		}
	}
	t.Fatalf("%s has no version in %s", id, world)
	return PkgVersion{}
}

// The window's Update, Reload, Pin/Unpin, Rollback and Update all, against the engine: what each
// says is off agrees with what the operation then does.
func TestPackageVersionControls(t *testing.T) {
	e, _ := newMudletEngine(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "verpkg.mpackage")
	writeVersioned(t, file, "verpkg", "1.0")
	stop := make(chan struct{})
	defer close(stop)
	seen := make(chan PkgConsent, 32)
	go answerConsents(e, stop, seen)
	asked := func() (n int) {
		for {
			select {
			case <-seen:
				n++
			default:
				return n
			}
		}
	}
	op := func(o LibOp) string {
		t.Helper()
		msg, err := e.LibraryOp(o)
		if err != nil {
			t.Fatalf("%s %s %s: %v", o.Op, o.ID, o.World, err)
		}
		return msg
	}
	if _, err := e.PackageInstall("Achaea", file, ""); err != nil {
		t.Fatal(err)
	}
	op(LibOp{Op: "activate", ID: "verpkg", World: "Nexus"}) // keeps 1.0 in the library later
	asked()
	v := versionIn(t, e, "verpkg", "Achaea")
	if v.Running != "1.0" || v.Pinned != "" || v.UpdateNo != "" || v.ReloadNo != "" || v.PinNo != "" || v.RollbackNo == "" || v.RollbackTo != "" {
		t.Fatalf("fresh %+v", v)
	}
	if _, err := e.LibraryOp(LibOp{Op: "rollback", ID: "verpkg", World: "Achaea"}); err == nil || !strings.Contains(err.Error(), "no earlier version") {
		t.Fatalf("rollback with nothing earlier: %v", err)
	}
	if msg := op(LibOp{Op: "reload", ID: "verpkg", World: "Achaea"}); !strings.Contains(msg, "reloaded") {
		t.Fatalf("reload: %q", msg)
	}

	// pin with no version is the one the world runs, and blocks the update
	writeVersioned(t, file, "verpkg", "2.0")
	if msg := op(LibOp{Op: "pin", ID: "verpkg", World: "Achaea"}); !strings.Contains(msg, "pinned to 1.0") {
		t.Fatalf("pin: %q", msg)
	}
	if v = versionIn(t, e, "verpkg", "Achaea"); v.Pinned != "1.0" || !strings.Contains(v.UpdateNo, "Pinned") {
		t.Fatalf("pinned %+v", v)
	}
	if it := libItem(t, e.Library(nil), "verpkg"); it.Pinned != "1.0" {
		t.Fatalf("library pin %+v", it)
	}
	if msg := op(LibOp{Op: "update", ID: "verpkg", World: "Achaea"}); !strings.Contains(msg, "is pinned to 1.0") || asked() != 0 {
		t.Fatalf("a pinned update: %q", msg)
	}
	op(LibOp{Op: "pin", ID: "verpkg", Arg: "off"})

	// an update asks first, as /package update does
	op(LibOp{Op: "update", ID: "verpkg", World: "Achaea"})
	if n := asked(); n != 1 {
		t.Fatalf("the update asked %d times", n)
	}
	v = versionIn(t, e, "verpkg", "Achaea")
	if v.Running != "2.0" || v.RollbackTo != "1.0" || v.RollbackNo != "" || !v.ResetsData {
		t.Fatalf("updated %+v", v)
	}
	// each world's row shows what it runs, not the library's newest
	if wp := e.WorldPackages("Nexus"); len(wp.Packages) != 1 || wp.Packages[0].Version != "1.0" || wp.Packages[0].Ver == nil {
		t.Fatalf("Nexus %+v", wp.Packages)
	}

	// rollback switches to what it said and pins there
	if msg := op(LibOp{Op: "rollback", ID: "verpkg", World: "Achaea"}); !strings.Contains(msg, "1.0") {
		t.Fatalf("rollback: %q", msg)
	}
	if v = versionIn(t, e, "verpkg", "Achaea"); v.Running != "1.0" || v.Pinned != "1.0" {
		t.Fatalf("rolled back %+v", v)
	}

	// reload is off for a deactivated package, and the engine refuses it too
	op(LibOp{Op: "deactivate", ID: "verpkg", World: "Nexus"})
	if v = versionIn(t, e, "verpkg", "Nexus"); v.ReloadNo == "" {
		t.Fatalf("deactivated %+v", v)
	}
	if _, err := e.LibraryOp(LibOp{Op: "reload", ID: "verpkg", World: "Nexus"}); err == nil {
		t.Fatal("reloaded a disabled package")
	}

	// a linked folder: no update and no pin, reload reads its version again
	folder := filepath.Join(dir, "linked")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, body := range map[string]string{"config.lua": `mpackage = "linked"` + "\n" + `version = "0.1"`, "linked.xml": testPkgXML} {
		if err := os.WriteFile(filepath.Join(folder, n), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.PackageLink("Achaea", folder); err != nil {
		t.Fatal(err)
	}
	if v = versionIn(t, e, "linked", "Achaea"); !v.Linked || v.UpdateNo == "" || v.PinNo == "" || v.ReloadNo != "" {
		t.Fatalf("linked %+v", v)
	}
	if err := os.WriteFile(filepath.Join(folder, "config.lua"), []byte(`mpackage = "linked"`+"\n"+`version = "0.2"`), 0o644); err != nil {
		t.Fatal(err)
	}
	op(LibOp{Op: "reload", ID: "linked", World: "Achaea"})
	if v = versionIn(t, e, "linked", "Achaea"); v.Running != "0.2" {
		t.Fatalf("reloaded link %+v", v)
	}

	// update all: one outcome for each package, pinned and linked included
	asked()
	got, err := e.UpdateWorldPackages("Achaea")
	if err != nil || len(got) != 2 {
		t.Fatalf("update all: %v %+v", err, got)
	}
	byID := map[string]PkgUpdate{}
	for _, u := range got {
		byID[u.ID] = u
	}
	if !strings.Contains(byID["verpkg"].Message, "pinned") || !strings.Contains(byID["linked"].Message, "reloaded") {
		t.Fatalf("outcomes %+v", got)
	}
	op(LibOp{Op: "pin", ID: "verpkg", Arg: "off"})
	if got, err = e.UpdateWorldPackages("Achaea"); err != nil || len(got) != 2 || asked() != 1 {
		t.Fatalf("update all after unpin: %v %+v", err, got)
	}
	if v = versionIn(t, e, "verpkg", "Achaea"); v.Running != "2.0" {
		t.Fatalf("after update all %+v", v)
	}
	if got, err = e.UpdateWorldPackages("Empty"); err != nil || len(got) != 0 {
		t.Fatalf("update all of nothing: %v %+v", err, got)
	}

	// no file any more: nothing to update from
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if v = versionIn(t, e, "verpkg", "Achaea"); !strings.Contains(v.UpdateNo, "Nothing to update from") {
		t.Fatalf("file gone %+v", v)
	}
}
