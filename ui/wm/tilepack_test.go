// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pngHead(w, h int) []byte {
	b := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x00\x00\x00\x00\x00")
	b[18], b[19] = byte(w>>8), byte(w)
	b[22], b[23] = byte(h>>8), byte(h)
	return b
}

func writePack(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTilepackFromThePlayersFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WPMU_HOME", home)
	dir := filepath.Join(home, "tilepacks", "Moss")
	writePack(t, dir, map[string][]byte{
		"tilepack.json": []byte(`{"format":1,"name":"Moss","terrain":{"grass":"terrain/g.png","water":"terrain/none.png"},"atlas":"sheet.png"}`),
		"terrain/g.png": pngHead(64, 64),
		"sheet.png":     pngHead(256, 256),
		"not-named.png": pngHead(8, 8),
	})
	p, err := readTilepack(nil, "user:Moss")
	if err != nil {
		t.Fatal(err)
	}
	files := p["files"].(map[string]any)
	if len(files) != 2 || !strings.HasPrefix(files["terrain/g.png"].(string), "data:image/png;base64,") {
		t.Fatalf("only the named pictures that exist are read: %v", files)
	}
	if got := userTilepacks(); len(got) != 1 || got[0] != "Moss" {
		t.Fatalf("packs: %v", got)
	}
}

func TestTilepackRefusals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WPMU_HOME", home)
	outside := filepath.Join(home, "secret")
	writePack(t, outside, map[string][]byte{"tilepack.json": []byte(`{"format":1}`), "s.png": pngHead(8, 8)})
	pack := func(name, manifest string, files map[string][]byte) {
		if files == nil {
			files = map[string][]byte{}
		}
		files["tilepack.json"] = []byte(manifest)
		writePack(t, filepath.Join(home, "tilepacks", name), files)
	}
	pack("dots", `{"format":1,"terrain":{"grass":"../../secret/s.png"}}`, nil)
	pack("abs", `{"format":1,"terrain":{"grass":"/etc/x.png"}}`, nil)
	pack("script", `{"format":1,"sprites":{"you":"a.svg"}}`, nil)
	pack("fake", `{"format":1,"terrain":{"grass":"g.png"}}`, map[string][]byte{"g.png": []byte("<svg/>")})
	pack("wide", `{"format":1,"terrain":{"grass":"g.png"}}`, map[string][]byte{"g.png": pngHead(9000, 8)})
	pack("heavy", `{"format":1,"terrain":{"grass":"g.png"}}`, map[string][]byte{"g.png": append(pngHead(8, 8), make([]byte, MaxTilepackFile)...)})
	pack("format", `{"format":9}`, nil)
	pack("link", `{"format":1,"terrain":{"grass":"g.png"}}`, nil)
	if err := os.Symlink(filepath.Join(outside, "s.png"), filepath.Join(home, "tilepacks", "link", "g.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "tilepacks", "away")); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{
		"user:dots", "user:abs", "user:script", "user:fake", "user:wide", "user:heavy", "user:format", "user:link", "user:away",
		"user:../secret", "user:", "user:none", "library:../secret", "library:none/x", "package:../x", "package:/x", "file:/etc", "",
	} {
		if p, err := readTilepack(nil, ref); err == nil {
			t.Errorf("%q was read: %v", ref, p)
		} else if strings.Contains(err.Error(), home) {
			t.Errorf("%q: the error names a path of the computer: %v", ref, err)
		}
	}
}

func TestTilepackFromALibrary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("WPMU_HOME", home)
	writePack(t, filepath.Join(home, "pkgs", "art-kit", "1.0.0", "tiles"), map[string][]byte{
		"tilepack.json": []byte(`{"format":1,"terrain":{"sand":"s.png"}}`), "s.png": pngHead(64, 64),
	})
	p, err := readTilepack(nil, "library:art-kit/tiles")
	if err != nil || len(p["files"].(map[string]any)) != 1 {
		t.Fatal(p, err)
	}
}
