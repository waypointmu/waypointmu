// SPDX-License-Identifier: GPL-3.0-or-later

package tfe

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type charsetHost struct{ Host }

func TestDefaultedCharsetIsNotSaved(t *testing.T) {
	in := New(charsetHost{})
	in.Exec("/addworld w h 23")
	check := func(in *Interp, when string, want bool) {
		t.Helper()
		got := strings.Join(in.WorldDefinitions(), "\n")
		if strings.Contains(got, "charset") != want || !strings.Contains(got, "addworld") {
			t.Errorf("%s: %q", when, got)
		}
	}
	check(in, "added", false)

	var state bytes.Buffer
	if err := in.SaveState(&state); err != nil {
		t.Fatal(err)
	}
	restored := New(charsetHost{})
	if err := restored.LoadState(&state); err != nil {
		t.Fatal(err)
	}
	check(restored, "restored", false)

	// the application rebuilds a record from its own fields
	w, _ := restored.World("w")
	w.DefaultedCharset = ""
	if _, err := restored.PutWorld(w); err != nil {
		t.Fatal(err)
	}
	check(restored, "handed back", false)

	w.Charset = "latin1"
	if _, err := restored.PutWorld(w); err != nil {
		t.Fatal(err)
	}
	check(restored, "named", true)
}

// What a world has no argument for is saved with it, and read back.
func TestSavedWorldsKeepExtras(t *testing.T) {
	in := New(charsetHost{})
	if _, err := in.PutWorld(World{Name: "b", Host: "h", Port: "1", Charset: "latin1"}); err != nil {
		t.Fatal(err)
	}
	in.Exec("/addworld a h 2")
	got := in.WorldDefinitions()
	if len(got) != 3 || !strings.HasPrefix(got[0], ";;; -x") || !strings.Contains(got[1], `"b"`) || !strings.Contains(got[2], `"a"`) {
		t.Fatalf("saved: %q", got)
	}
	file := filepath.Join(t.TempDir(), "worlds.tf")
	if err := os.WriteFile(file, []byte(strings.Join(got, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again := New(charsetHost{})
	if err := again.LoadFile(file); err != nil {
		t.Fatal(err)
	}
	if w, _ := again.World("b"); w.Charset != "latin1" {
		t.Errorf("read back: charset %q", w.Charset)
	}
	if strings.Join(again.WorldDefinitions(), "\n") != strings.Join(got, "\n") {
		t.Errorf("saved again: %q", again.WorldDefinitions())
	}
}
