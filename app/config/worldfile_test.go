// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/gtfparser"
)

func TestLineWorld(t *testing.T) {
	for line, want := range map[string]string{
		`/test addworld("mygame", "tiny", "h", "1")`:   "mygame",
		`  /test addworld("a\"b", "", "h", "1")`:       `a"b`,
		`/addworld mygame mud.example 4201`:            "mygame",
		`/addworld -Ttiny -x mygame mud.example 4201`:  "mygame",
		`/addworld -T tiny -s src.example mygame h 23`: "mygame",
		`/ADDWORLD Big h 1`:                            "Big",
		`;;; /addworld commented h 1`:                  "",
		`/set x=1`:                                     "",
		`/test addworld(name, "", "h", "1")`:           "",
	} {
		if got := LineWorld(line); got != want {
			t.Errorf("LineWorld(%q) = %q, want %q", line, got, want)
		}
	}
}

// SaveWorldLine appends to a missing or foreign file, replaces the world's own line (also one
// typed as /addworld, and the old name's after a rename) and keeps every other line.
func TestSaveWorldLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "tiny.world")
	w := gtfparser.WorldInfo{Name: "game", Host: "mud.example", Port: "4201"}
	if err := SaveWorldLine(path, w); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "/test addworld(\"game\", \"\", \"mud.example\", \"4201\")\n" {
		t.Fatalf("new file %q", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}

	os.WriteFile(path, []byte("; mine\r\n/addworld -x game old.example 23\r\n/addworld other o.example 1\r\n/def x = y\r\n"), 0o600)
	w.SSL = true
	if err := SaveWorldLine(path, w); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	want := "; mine\n/test addworld(\"game\", \"\", \"mud.example\", \"4201\", \"\", \"\", \"\", \"x\")\n/addworld other o.example 1\n/def x = y\n"
	if string(b) != want {
		t.Fatalf("replaced:\n%s\nwant:\n%s", b, want)
	}

	// renamed from "other": its line goes, the new name's line takes the first one's place
	w2 := gtfparser.WorldInfo{Name: "renamed", Host: "o.example", Port: "1"}
	if err := SaveWorldLine(path, w2, "other"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	want = "; mine\n/test addworld(\"game\", \"\", \"mud.example\", \"4201\", \"\", \"\", \"\", \"x\")\n/test addworld(\"renamed\", \"\", \"o.example\", \"1\")\n/def x = y\n"
	if string(b) != want {
		t.Fatalf("renamed:\n%s\nwant:\n%s", b, want)
	}

	// a linked world file stays a link
	link := filepath.Join(dir, "link.world")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if err := SaveWorldLine(link, gtfparser.WorldInfo{Name: "third", Host: "t.example", Port: "2"}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced: %v", err)
	}
	if b, _ = os.ReadFile(path); string(b) != want+"/test addworld(\"third\", \"\", \"t.example\", \"2\")\n" {
		t.Fatalf("through the link:\n%s", b)
	}

	if err := SaveWorldLine(path, gtfparser.WorldInfo{Name: "bad", Host: "h"}); err == nil {
		t.Fatal("saved a world with a host and no port")
	}
}
