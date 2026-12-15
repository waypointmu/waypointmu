// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
)

func TestStdScriptMemory(t *testing.T) {
	for _, c := range []struct {
		ask  any
		want int64
	}{{nil, 0}, {"256", 0}, {float64(-1), 0}, {float64(128), 128 << 20}, {float64(256), 256 << 20}, {float64(1e12), 256 << 20}} {
		if got := requestedMemory(map[string]any{"script_memory_mb": c.ask}); got != c.want {
			t.Errorf("%v: %d, want %d", c.ask, got, c.want)
		}
	}
	ask := map[string]any{"script_memory_mb": float64(256)}
	m := &Manager{}
	l := gmcpkg.Loaded{RunsCode: true}
	l.Manifest.Attributes = ask
	if m.stdMemory(l) != 0 {
		t.Error("a package that is not official got more memory")
	}
	l.Record.Linked, l.Record.Path = "dir", gmcpkg.Developer
	if m.stdMemory(l) != 256<<20 {
		t.Error("an official package did not get what it asked for")
	}
}
