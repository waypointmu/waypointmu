// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/keys"
)

func TestKeysBindFiresOnceEnableUnbindAndClose(t *testing.T) {
	r, h := newRT(t, Options{})
	h.keyreg = keys.NewRegistry(func(f func()) { f() })
	if err := r.Exec("w", `
	  hits = 0
	  id = wpmu.keys.bind("Ctrl+Shift+F5", function() hits = hits + 1 end)
	  assert(id == 1)
	`); err != nil {
		t.Fatal(err)
	}
	hits := func(want int) {
		t.Helper()
		if err := r.Exec("w", "assert(hits == "+strconv.Itoa(want)+")"); err != nil {
			t.Fatalf("hits is not %d: %v", want, err)
		}
	}
	if !h.keyreg.Dispatch("control+shift+f5") {
		t.Fatal("a bound chord was not taken")
	}
	hits(1)
	if err := r.Exec("w", `wpmu.keys.enable(1, false)`); err != nil {
		t.Fatal(err)
	}
	if h.keyreg.Dispatch("Ctrl+Shift+F5") {
		t.Fatal("a disabled binding took the key")
	}
	hits(1)
	if err := r.Exec("w", `wpmu.keys.enable(1, true)`); err != nil {
		t.Fatal(err)
	}
	h.keyreg.Dispatch("Ctrl+Shift+F5")
	hits(2)
	if err := r.Exec("w", `wpmu.keys.unbind(1)`); err != nil {
		t.Fatal(err)
	}
	if h.keyreg.Dispatch("Ctrl+Shift+F5") {
		t.Fatal("an unbound chord still fired")
	}
	if err := r.Exec("w", `id2 = wpmu.keys.bind("F7", function() end)`); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if h.keyreg.Dispatch("F7") {
		t.Fatal("a binding outlived the runtime")
	}
}

func TestKeysCommandAndErrors(t *testing.T) {
	r, h := newRT(t, Options{})
	h.keyreg = keys.NewRegistry(func(f func()) { f() })
	if err := r.Exec("w", `
	  assert(wpmu.keys.bind("F6", "look") == 1)
	  local ok, err = pcall(function() wpmu.keys.bind("Hyper+a", function() end) end)
	  assert(not ok and string.find(err, "not a modifier"))
	  ok, err = pcall(function() wpmu.keys.bind("F8", "") end)
	  assert(not ok)
	`); err != nil {
		t.Fatal(err)
	}
	if !h.keyreg.Dispatch("F6") || len(h.keyCmds) != 1 || !strings.HasPrefix(h.keyCmds[0], "w|") || !strings.HasSuffix(h.keyCmds[0], "|look") {
		t.Fatalf("command binding sent %v", h.keyCmds)
	}
}

func TestKeysWithoutAHostRegistry(t *testing.T) {
	r, _ := newRT(t, Options{})
	err := r.Exec("w", `wpmu.keys.bind("F9", function() end)`)
	if err == nil {
		t.Fatal("a host without key bindings bound a key")
	}
}
