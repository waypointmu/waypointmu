// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// wpmu.fs.watch in Lua: the same as JavaScript. A change in the package's own file reaches fn
// once a second; unwatch stops it; a name outside the folder is refused.
func TestLuaFSWatch(t *testing.T) {
	g := newStdRig(t)
	file := filepath.Join(g.dir, "w.txt")
	if err := os.WriteFile(file, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.load("demo/watch", nil, `local h
function start(api)
  assert(wpmu.fs.watch("../x", function() end) == nil)
  h = assert(wpmu.fs.watch("w.txt", function(p)
    wpmu.log("changed " .. p)
    wpmu.fs.unwatch(h)
  end))
end`); err != nil {
		t.Fatal(err)
	}
	g.h.advance(2 * time.Second)
	if strings.Contains(g.logs(), "changed") {
		t.Fatal("a change before any write")
	}
	if err := os.WriteFile(file, []byte("three"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.h.advance(time.Second)
	if n := strings.Count(g.logs(), "changed w.txt"); n != 1 {
		t.Fatalf("the change reached fn %d times: %s", n, g.logs())
	}
	if err := os.WriteFile(file, []byte("five!"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.h.advance(3 * time.Second)
	if n := strings.Count(g.logs(), "changed w.txt"); n != 1 {
		t.Fatalf("a change after unwatch called fn: %d", n)
	}
}
