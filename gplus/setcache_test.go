// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"os"
	"path/filepath"
	"testing"
)

// A package's files are parsed again as soon as one of them differs, or one that was missing
// appears.
func TestSetCacheSeesChanges(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("gmcp.json", `{"format":1,"kind":"gmcp","subscribe":["A.B"],"widgetDefs":"widgets/defs.json"}`)
	load := func() (*pack, int) {
		p, problems, err := loadPack(PackageSpec{ID: "dev/a/b", Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		return p, len(problems)
	}
	p, n := load()
	if n != 1 || len(p.defs) != 0 {
		t.Fatal(n, p.defs)
	}
	if again, n := load(); n != 1 || again.set.GMCP != p.set.GMCP {
		t.Fatal("parsed again")
	}
	put("widgets/defs.json", `{"format":1,"kind":"widgetdefs","widgets":[]}`)
	if now, _ := load(); now.set.GMCP == p.set.GMCP {
		t.Fatal("a file that appeared was not seen")
	}
	p, _ = load()
	put("gmcp.json", `{"format":1,"kind":"gmcp","subscribe":["A.C"]}`)
	if now, _ := load(); now.set.GMCP.Subscribe[0] != "A.C" {
		t.Fatal("a changed file was not seen")
	}
}
