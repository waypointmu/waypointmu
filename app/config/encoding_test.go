// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// "utf-8" was written for every world before "auto": it becomes auto once, "latin1" stays, and a
// "utf-8" saved afterwards is a deliberate override that is left alone.
func TestEncodingMigration(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []World{
		{Name: "Old", Host: "a", Port: 1, Encoding: "utf-8"},
		{Name: "Legacy", Host: "b", Port: 1, Encoding: "latin1"},
		{Name: "Cp", Host: "c", Port: 1, Encoding: "iso 8859-7"},
	} {
		if _, err := s.SaveWorld(w); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveSettings(func() Settings { st := s.Settings(); st.DefaultEncoding = "utf-8"; return st }()); err != nil {
		t.Fatal(err)
	}
	// make the file look as it did before the migration existed
	p := filepath.Join(dir, ClientFileName)
	b, _ := os.ReadFile(p)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "encodingAuto")
	b, _ = json.Marshal(m)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	enc := map[string]string{}
	for _, w := range s.Worlds() {
		enc[w.Name] = w.Encoding
	}
	if enc["Old"] != "auto" || enc["Legacy"] != "latin1" || enc["Cp"] != "ISO-8859-7" {
		t.Fatalf("after migration: %v", enc)
	}
	if got := s.Settings().DefaultEncoding; got != "auto" {
		t.Fatalf("default encoding %q", got)
	}

	// a deliberate utf-8 now survives a restart
	w := s.Worlds()[0]
	w.Encoding = "utf-8"
	if _, err := s.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Worlds()[0].Encoding; got != "utf-8" {
		t.Fatalf("explicit utf-8 became %q", got)
	}
	if _, err := s.SaveWorld(World{Name: "Bad", Host: "d", Port: 1, Encoding: "ebcdic"}); err == nil {
		t.Fatal("an unknown encoding was accepted")
	}
	if nw, err := s.SaveWorld(World{Name: "Fresh", Host: "e", Port: 1}); err != nil || nw.Encoding != "auto" {
		t.Fatalf("new world: %+v %v", nw, err)
	}
}
