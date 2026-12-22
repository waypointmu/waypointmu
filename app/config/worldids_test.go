// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func idsDir(t *testing.T, tf string, client string) string {
	t.Helper()
	dir := t.TempDir()
	if tf != "" {
		if err := os.WriteFile(filepath.Join(dir, WorldFileName), []byte(tf), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if client != "" {
		if err := os.WriteFile(filepath.Join(dir, ClientFileName), []byte(client), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func rewrite(t *testing.T, dir, content string) {
	t.Helper()
	p := filepath.Join(dir, WorldFileName)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	f := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(p, f, f)
}

func byName(ws []World, n string) (World, bool) {
	for _, w := range ws {
		if w.Name == n {
			return w, true
		}
	}
	return World{}, false
}

func TestWorldIDWrittenAndKept(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	w, err := s.SaveWorld(World{Name: "alpha", Host: "a.example", Port: 4000, Notes: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if !strings.Contains(string(b), ";;; -i"+w.ID+"\n/test addworld(\"alpha\"") {
		t.Fatalf("id not written before its line:\n%s", b)
	}
	// wpmu renames the world in the file (the line, and the id marker, as written)
	rewrite(t, dir, strings.Replace(string(b), `"alpha"`, `"beta"`, 1))
	got, ok := byName(s.Worlds(), "beta")
	if !ok || got.ID != w.ID || got.Notes != "mine" || len(s.Worlds()) != 1 {
		t.Fatalf("rename lost the world: %+v", s.Worlds())
	}
	// a restart sees the same id
	s2, _ := Open(dir)
	if g, ok := byName(s2.Worlds(), "beta"); !ok || g.ID != w.ID || g.Notes != "mine" {
		t.Fatalf("after restart: %+v", s2.Worlds())
	}
}

func TestWorldIDFollowsRenameWithoutClientEntry(t *testing.T) {
	// a world file moved to another machine: the id comes from the file, the name is new
	dir := idsDir(t, ";;; -iabc123\n/test addworld(\"gamma\", \"\", \"g.example\", \"1\")\n", "")
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 1 || ws[0].ID != "abc123" {
		t.Fatalf("%+v", ws)
	}
}

func TestWorldIDHandEditedName(t *testing.T) {
	// an id-less line whose name was edited by hand: the same host, port and character
	client := `{"version":1,"worlds":{"old":{"id":"keepme","name":"old","host":"h.example","port":23,"notes":"n"}}}`
	dir := idsDir(t, "/test addworld(\"new\", \"\", \"h.example\", \"23\")\n", client)
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 1 || ws[0].ID != "keepme" || ws[0].Name != "new" || ws[0].Notes != "n" {
		t.Fatalf("%+v", ws)
	}
	// ambiguous (two lines for the host): no guess, a new world
	client = `{"version":1,"worlds":{"old":{"id":"keepme","name":"old","host":"h.example","port":23}}}`
	dir = idsDir(t, "/test addworld(\"n1\", \"\", \"h.example\", \"23\")\n/test addworld(\"n2\", \"\", \"h.example\", \"23\")\n", client)
	s, _ = Open(dir)
	for _, w := range s.Worlds() {
		if w.ID == "keepme" {
			t.Fatalf("guessed among two: %+v", s.Worlds())
		}
	}
}

func TestWorldIDDuplicate(t *testing.T) {
	dir := idsDir(t, ";;; -idup1\n/test addworld(\"one\", \"\", \"a\", \"1\")\n;;; -idup1\n/test addworld(\"two\", \"\", \"b\", \"2\")\n", "")
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 2 || ws[0].ID != "dup1" || ws[1].ID == "dup1" || ws[1].ID == "" {
		t.Fatalf("%+v", ws)
	}
	if w := s.Warnings(); len(w) != 1 || !strings.Contains(w[0], "two") {
		t.Fatalf("warnings %v", w)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if strings.Count(string(b), ";;; -idup1") != 1 || !strings.Contains(string(b), ";;; -i"+ws[1].ID+"\n/test addworld(\"two\"") {
		t.Fatalf("file not repaired:\n%s", b)
	}
	s2, _ := Open(dir)
	if g := s2.Worlds(); g[0].ID != "dup1" || g[1].ID != ws[1].ID {
		t.Fatalf("not stable: %+v", g)
	}
}

func TestWorldIDMigratesFromClientJSON(t *testing.T) {
	client := `{"version":1,"worlds":{"alpha":{"id":"id-a","name":"alpha","notes":"A"},"beta":{"id":"id-b","name":"beta","notes":"B"}}}`
	dir := idsDir(t, ";;; mine\n/test addworld(\"alpha\", \"\", \"a\", \"1\")\n/def x = y\n/test addworld(\"beta\", \"\", \"b\", \"2\")\n", client)
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 2 || ws[0].ID != "id-a" || ws[0].Notes != "A" || ws[1].ID != "id-b" || ws[1].Notes != "B" {
		t.Fatalf("%+v", ws)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	want := ";;; mine\n;;; -iid-a\n/test addworld(\"alpha\", \"\", \"a\", \"1\")\n/def x = y\n;;; -iid-b\n/test addworld(\"beta\", \"\", \"b\", \"2\")\n"
	if string(b) != want {
		t.Fatalf("migrated file:\n%s", b)
	}
	// now a rename keeps the id even though client.json is keyed by the old name
	rewrite(t, dir, strings.Replace(string(b), `"alpha"`, `"alpha2"`, 1))
	if g, ok := byName(s.Worlds(), "alpha2"); !ok || g.ID != "id-a" || g.Notes != "A" {
		t.Fatalf("%+v", s.Worlds())
	}
}

func TestWorldIDStockLinesOnly(t *testing.T) {
	text := "; stock TinyFugue\r\n/test addworld(\"s1\", \"tiny\", \"h\", \"1\")\r\n/test addworld(\"s2\", \"\", \"h2\", \"2\")\r\n"
	dir := idsDir(t, text, "")
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 2 || ws[0].ID == "" || ws[0].ID == ws[1].ID || ws[0].Type != "tiny" {
		t.Fatalf("%+v", ws)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if !strings.HasPrefix(string(b), "; stock TinyFugue\n;;; -i"+ws[0].ID+"\n/test addworld(\"s1\"") {
		t.Fatalf("%q", b)
	}
	// the marker is a comment: the lines read the same without the ids
	tfs, _ := readWorldFile(filepath.Join(dir, WorldFileName))
	if len(tfs) != 2 || tfs[1].Name != "s2" {
		t.Fatalf("%+v", tfs)
	}
}

func TestWorldIDWebAddworldLine(t *testing.T) {
	dir := idsDir(t, "/addworld -Ttiny -x -iweb-1 my_game h.example 4201\n/addworld -iweb-2 -- w2 bob pw h2 7 mac.tf\n", "")
	s, _ := Open(dir)
	ws := s.Worlds()
	if len(ws) != 2 || ws[0].ID != "web-1" || !ws[0].TLS || ws[0].Type != "tiny" || ws[0].Port != 4201 || ws[1].ID != "web-2" || ws[1].Login.CharName != "bob" {
		t.Fatalf("%+v", ws)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if strings.Contains(string(b), ";;; -i") {
		t.Fatalf("the web lines carry their ids already, nothing to stamp:\n%s", b)
	}
}
