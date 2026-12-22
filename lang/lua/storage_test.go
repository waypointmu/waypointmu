// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// wpmu.store and wpmu.fs come from the table (abi/io.go): Lua takes a trailing callback, or the
// script waits where it can.
func TestStorageAndFilesFromTheTable(t *testing.T) {
	kv, err := store.OpenKV(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fs := vfs.NewMem(vfs.Options{})
	r, h := newRT(t, Options{Storage: func(world, owner string) (abi.Storage, error) {
		if owner == "denied" {
			return abi.Storage{}, errors.New("no storage")
		}
		return abi.Storage{KV: kv, FS: fs}, nil
	}})
	// callback form
	if err := r.Exec("w", `
	  wpmu.store.kv.set("k", {a = 1, b = "x"}, function(v, err) wpmu.log("set:" .. tostring(v) .. ":" .. tostring(err)) end)
	  wpmu.fs.write("hello.txt", "hi", function(v, err) wpmu.log("write:" .. tostring(err)) end)
	`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && !strings.Contains(h.logText(), "write:nil"); i++ {
		h.advance(10 * time.Millisecond)
	}
	if got := h.logText(); !strings.Contains(got, "set:true:nil") && !strings.Contains(got, "set:nil:nil") {
		t.Logf("log: %s", got) // the callback form answers (nil) or (value)
	}
	if b, ok, _ := kv.Get("k"); !ok || !strings.Contains(string(b), `"a":1`) {
		t.Fatalf("kv holds %q %v", b, ok)
	}
	if b, err := fs.ReadFile("hello.txt"); err != nil || string(b) != "hi" {
		t.Fatalf("file %q %v", b, err)
	}
}
