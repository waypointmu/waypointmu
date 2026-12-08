// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"os"
	"testing"
	"time"
)

const game = "mud.example.org:4000"

func chosen(w *World) string { return w.choices.view([]string{anyPlace}) }

func choose(t *testing.T, w *World, view string) {
	t.Helper()
	w.choices.setView(anyPlace, view)
	if err := w.choices.Save(); err != nil {
		t.Fatal(err)
	}
}

// A quick connection's name is a throwaway, so its choices are kept under the game's address:
// the next quick connection to the same game finds them.
func TestTemporaryWorldsShareTheGamesChoices(t *testing.T) {
	data := t.TempDir()
	choose(t, New(Options{DataDir: data}).Open("(unnamed1)", "(unnamed1)", game), Widgets)
	if _, err := os.Stat(ChoicesPath(data, game)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ChoicesPath(data, "(unnamed1)")); err == nil {
		t.Fatal("a file under the throwaway name")
	}
	e := New(Options{DataDir: data}) // the client restarted
	for _, name := range []string{"(unnamed2)", "MUD.example.org:4000"} {
		if got := chosen(e.Open(name, name, game)); got != Widgets {
			t.Fatalf("%s: %q", name, got)
		}
	}
	if got := chosen(e.Open("(unnamed3)", "(unnamed3)", "other.example.org:4000")); got != "" {
		t.Fatal("another game's choices:", got)
	}
}

// A world with no file yet starts from the newest one of the same game, and writes its own.
func TestNewWorldStartsFromTheNewestOfTheGame(t *testing.T) {
	data := t.TempDir()
	old := time.Now().Add(-time.Hour)
	for name, f := range map[string]struct {
		body string
		at   time.Time
	}{
		"(unnamed1)": {`{"format":1,"game":"` + game + `","view":"text"}`, old},
		"(unnamed2)": {`{"format":1,"game":"` + game + `","view":"widgets"}`, old.Add(time.Minute)},
		"elsewhere":  {`{"format":1,"game":"other:1","view":"immersive"}`, old.Add(time.Hour)},
		"broken":     {`{"format":`, old.Add(time.Hour)},
	} {
		p := ChoicesPath(data, name)
		if err := os.WriteFile(p, []byte(f.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, f.at, f.at); err != nil {
			t.Fatal(err)
		}
	}
	e := New(Options{DataDir: data})
	w := e.Open("ship", "ship", game)
	if got := chosen(w); got != Widgets {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(ChoicesPath(data, "ship")); err == nil {
		t.Fatal("written before the player chose anything")
	}
	if _, err := os.Stat(ChoicesPath(data, "broken")); err != nil {
		t.Fatal("another world's file was touched:", err)
	}
	// a world with a file of its own keeps it
	if err := os.WriteFile(ChoicesPath(data, "boat"), []byte(`{"format":1,"view":"text"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := chosen(e.Open("boat", "boat", game)); got != TextOnly {
		t.Fatalf("%q", got)
	}
}

// Saving a quick connection as a world, by renaming it or not, takes its choices along; the
// game's own file stays for the next quick connection.
func TestSavingAQuickConnectionKeepsItsChoices(t *testing.T) {
	for _, how := range []string{"rename", "keep"} {
		data := t.TempDir()
		e := New(Options{DataDir: data})
		w := e.Open("(unnamed1)", "(unnamed1)", game)
		choose(t, w, Widgets)
		var err error
		if how == "rename" {
			err = e.Rename("(unnamed1)", "Home")
		} else {
			err = e.KeepAs("(unnamed1)", "Home")
		}
		if err != nil {
			t.Fatal(how, err)
		}
		choose(t, w, TextOnly) // what is chosen from now on is the saved world's
		for key, want := range map[string]string{"Home": TextOnly, game: Widgets} {
			c, err := OpenChoices(ChoicesPath(data, key), game)
			if err != nil || c.view([]string{anyPlace}) != want {
				t.Fatalf("%s: %s: %q %v", how, key, c.view([]string{anyPlace}), err)
			}
		}
	}
}
