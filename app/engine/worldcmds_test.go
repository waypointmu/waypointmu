// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cairnEngine starts the engine as the app starts: cairn-tf's entry point (the pinned copy in
// testdata/libs) loads tf-lib (a stand-in stdlib.tf whose /addworld is a macro, as tf-lib's is)
// with /load, then cairn-worlds.tf, whose /addworld and /listworlds open the World manager.
func cairnEngine(t *testing.T) (*Engine, *recorder) {
	t.Helper()
	libs, err := filepath.Abs("testdata/libs")
	if err != nil {
		t.Fatal(err)
	}
	tflib := t.TempDir()
	if err := os.WriteFile(filepath.Join(tflib, "stdlib.tf"), []byte("/def -i addworld = /echo stdlib addworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WPMU_SCRIPTLIBS", libs)
	t.Setenv("TFLIBDIR", tflib)
	home := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
	if !e.boot.Cairn() {
		t.Fatal("cairn-tf did not run the start-up")
	}
	if r.has("Redefined macro addworld") || r.has("conflicts with the builtin") {
		t.Fatalf("cairn-worlds.tf was not quiet:\n%s", r.dump())
	}
	return e, r
}

// dialogNamesSeen are the names of the "dialog" events so far.
func dialogNamesSeen(r *recorder) []string {
	var out []string
	for _, d := range r.named("dialog") {
		out = append(out, d.(map[string]any)["name"].(string))
	}
	return out
}

// typeLine runs line as the player typing it in the console's input.
func typeLine(e *Engine, line string) {
	_ = e.Do(func() { e.typed("", line, true) })
}

// Typed with no arguments, /addworld opens the World manager on a new world and /listworlds on the
// list, as /listworlds -g does; with TF's arguments both are TinyFugue's: /addworld defines the
// world and /listworlds lists.
func TestTypedWorldCommandsOpenTheWorldManager(t *testing.T) {
	e, r := cairnEngine(t)
	typeLine(e, "/addworld")
	eventually(t, r, "the add-world dialog", func() bool { return len(dialogNamesSeen(r)) == 1 })
	typeLine(e, "/listworlds")
	eventually(t, r, "the world manager", func() bool { return len(dialogNamesSeen(r)) == 2 })
	typeLine(e, "/listworlds -g")
	eventually(t, r, "the world manager (-g)", func() bool { return len(dialogNamesSeen(r)) == 3 })
	if n := dialogNamesSeen(r); n[0] != DialogWorldsAdd || n[1] != DialogWorlds || n[2] != DialogWorlds {
		t.Fatalf("dialogs %q", n)
	}
	if r.has("stdlib addworld") {
		t.Fatal("tf-lib's /addworld ran: cairn-tf's should have replaced it")
	}
	typeLine(e, "/addworld -Ttiny mygame bob sekrit mud.example 4201")
	var ok bool
	_ = e.Do(func() {
		w, found := e.in.World("mygame")
		ok = found && w.Type == "tiny" && w.Character == "bob" && w.Password == "sekrit" && w.Host == "mud.example" && w.Port == "4201"
	})
	if !ok {
		t.Fatal("/addworld with arguments did not define the world as TF does")
	}
	typeLine(e, "/listworlds -s")
	typeLine(e, "/listworlds mygame")
	eventually(t, r, "TF's /listworlds", func() bool { return r.has("mud.example") })
	if n := dialogNamesSeen(r); len(n) != 3 {
		t.Fatalf("TF's forms opened a dialog: %q", n)
	}
}

// From a script (a macro, Exec, $(...)), /addworld and /listworlds are always TinyFugue's: scripts
// that read /listworlds keep their text. -g is not TF's and opens the manager from a script too.
func TestScriptWorldCommandsAreTF(t *testing.T) {
	e, r := cairnEngine(t)
	e.Exec("", "/addworld")
	e.Exec("", "/addworld Cave cave.example 23")
	e.Exec("", "/listworlds")
	e.Exec("", "/def mine = /listworlds%; /addworld")
	typeLine(e, "/mine")
	typeLine(e, "/set sub=full")
	typeLine(e, "/echo got $(/listworlds -s)")
	eventually(t, r, "the captured list", func() bool { return r.has("got Cave") })
	eventually(t, r, "addworld()'s refusal of no name", func() bool { return r.has("illegal world name") })
	if n := dialogNamesSeen(r); len(n) != 0 {
		t.Fatalf("a script opened a dialog: %q", n)
	}
	e.Exec("", "/listworlds -g")
	eventually(t, r, "the world manager", func() bool { return len(dialogNamesSeen(r)) == 1 })
}

// A /def addworld or /def listworlds of the player's own (a startup file runs after cairn-tf)
// replaces cairn-tf's, typed or not.
func TestOwnWorldMacrosWin(t *testing.T) {
	e, r := cairnEngine(t)
	e.Exec("", "/def addworld = /echo mine")
	e.Exec("", "/def listworlds = /echo my list")
	typeLine(e, "/addworld")
	typeLine(e, "/listworlds")
	eventually(t, r, "the player's macros", func() bool { return r.has("mine") && r.has("my list") })
	if n := dialogNamesSeen(r); len(n) != 0 {
		t.Fatalf("dialogs over the player's macros: %q", n)
	}
}

// A client-level command typed in a tab attached from a relay runs here as a typed line
// (App.Input): /addworld alone opens this window's World manager.
func TestExecTypedOpensTheWorldManager(t *testing.T) {
	e, r := cairnEngine(t)
	e.ExecTyped("", "/addworld")
	eventually(t, r, "the add-world dialog", func() bool { return len(dialogNamesSeen(r)) == 1 })
}

// /wpmu_dialog and wpmu_dialog() open a dialog by name (args go with it); an unknown name says so
// and returns 0; %wpmu_dialogs lists the names.
func TestWpmuDialog(t *testing.T) {
	e, r := newEngine(t)
	names := dialogNames()
	if v := e.Var("wpmu_dialogs"); v != names || !strings.Contains(" "+v+" ", " worlds ") || !strings.Contains(" "+v+" ", " worlds-add ") ||
		!strings.Contains(" "+v+" ", " packages ") || !strings.Contains(" "+v+" ", " package-settings ") {
		t.Fatalf("wpmu_dialogs %q", v)
	}
	e.Exec("", "/wpmu_dialog klingon")
	eventually(t, r, "the unknown name", func() bool { return r.has("no window named klingon (names: " + names + ")") })
	// package-settings needs a package id, and a package that is in the library
	e.Exec("", "/set v=$[wpmu_dialog(\"package-settings\")]")
	if e.Var("v") != "0" || !r.has("a package id expected") {
		t.Fatalf("package-settings without a package: %q", e.Var("v"))
	}
	e.Exec("", "/set v=$[wpmu_dialog(\"package-settings\", \"nope/nope\")]")
	if e.Var("v") != "0" || !r.has("not in the package library") {
		t.Fatalf("package-settings of an unknown package: %q", e.Var("v"))
	}
	e.Exec("", "/set v=$[wpmu_dialog(\"worlds\", \"x y\")]")
	eventually(t, r, "the dialog", func() bool { return len(r.named("dialog")) == 1 })
	d := r.named("dialog")[0].(map[string]any)
	if d["name"] != DialogWorlds || d["args"] != "x y" || e.Var("v") != "1" {
		t.Fatalf("dialog %v, result %q", d, e.Var("v"))
	}
	e.Exec("", "/set v=$[wpmu_dialog(\"nope\")]")
	if e.Var("v") != "0" {
		t.Fatalf("unknown name returned %q", e.Var("v"))
	}
	eventually(t, r, "the message for the unknown name", func() bool { return r.has("no window named nope") })
}

// With the TinyFugue library loaded (its WORLDFILE macro exists), pointing WORLDFILE at the shared
// worlds.tf prints nothing: it used to say "% Redefined macro WORLDFILE" at every start.
func TestSetWorldFileIsQuiet(t *testing.T) {
	e, r := newEngine(t)
	var path string
	_ = e.Do(func() {
		e.in.Exec("/undef WORLDFILE") // the engine defined its own at boot (no library): start from the library's
		e.in.Exec("/def -i WORLDFILE = ~/tiny.world")
		e.setWorldFile()
		path, _ = e.WorldFile()
	})
	if r.has("Redefined macro") {
		t.Fatal("setWorldFile said it redefined a macro")
	}
	if !strings.HasSuffix(filepath.ToSlash(path), "/worlds.tf") {
		t.Fatalf("WORLDFILE is %q, want the shared worlds.tf", path)
	}
}
