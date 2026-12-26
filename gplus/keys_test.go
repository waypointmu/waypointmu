// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"maps"
	"os"
	"strings"
	"testing"
)

func keysOf(t *testing.T, w *World) map[string]string {
	t.Helper()
	k, err := w.Keys()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestWidgetKeysAreStable(t *testing.T) {
	data := t.TempDir()
	_, w, _ := newWorld(t, guiCaps, data, fixture())
	first := keysOf(t, w)
	want := map[string]string{"health": "a1", "contacts": "a2", "hail": "a3", "elsewhere": "a4"}
	if !maps.Equal(first, want) {
		t.Fatal(first)
	}
	if w.choices.chose() {
		t.Fatal("keys count as the player's choices")
	}
	// a restart with a widget added first and one gone: the others keep theirs, none is reused
	files := fixture()
	c := files["widgets/catalogue.xml"]
	c = strings.Replace(c, `<widgets>`, `<widgets><widget id="new" name="New"><label text="n"/></widget>`, 1)
	c = strings.Replace(c, `id="hail"`, `id="hail2"`, 1)
	files["widgets/catalogue.xml"] = c
	_, w, _ = newWorld(t, guiCaps, data, files)
	got := keysOf(t, w)
	want = map[string]string{"new": "a5", "health": "a1", "contacts": "a2", "hail2": "a6", "elsewhere": "a4"}
	if !maps.Equal(got, want) {
		t.Fatal(got)
	}
	// a second package with the same widget ids gets keys of its own
	if err := w.AddPackage(PackageSpec{ID: "dev/example/two", Dir: write(t, fixture())}); err != nil {
		t.Fatal(err)
	}
	got = keysOf(t, w)
	if got["dev/example/ship#health"] != "a1" || got["dev/example/two#health"] == "a1" || got["dev/example/two#health"] == "" {
		t.Fatal(got)
	}
	// another package in the first one's place takes over its keys
	_, w, _ = newWorld(t, guiCaps, t.TempDir(), fixture())
	keysOf(t, w)
	w.RemovePackage("dev/example/ship")
	if err := w.AddPackage(PackageSpec{ID: "dev/example/other", Dir: write(t, fixture())}); err != nil {
		t.Fatal(err)
	}
	if got = keysOf(t, w); got["health"] != "a1" || got["elsewhere"] != "a4" {
		t.Fatal(got)
	}
	if _, err := os.Stat(ChoicesPath(data, "ship")); err != nil {
		t.Fatal(err)
	}
}

func TestKeyNames(t *testing.T) {
	for i := range maxKeys {
		if keyNumber(keyName(i)) != i {
			t.Fatal(i, keyName(i))
		}
	}
	for _, s := range []string{"", "a", "a0", "a01", "a100", "1a", "aa1", "A1", "a+1"} {
		if keyNumber(s) >= 0 {
			t.Fatal(s)
		}
	}
}
