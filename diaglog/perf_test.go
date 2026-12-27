// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

func TestTimingsPackagesAndViews(t *testing.T) {
	l := Open(Config{Dir: t.TempDir(), Front: "gui", Level: Normal})
	defer l.Close()
	loop := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	defer loop.Close()
	w := loop.Watchdog()
	l.Watch(w)
	call := func(step string, lim core.CallLimits, d time.Duration) {
		c := w.BeginIn("world:alpha", "lua:pkg:mu/x/core", lim, func() {}, nil)
		c.SetStep(step)
		time.Sleep(d)
		c.End()
	}
	call("main.lua:3", core.CallLimits{}, 0)
	call("main.lua:3", core.CallLimits{}, 0)
	for range 12 {
		call("main.lua:9", core.CallLimits{Soft: time.Millisecond}, 2*time.Millisecond)
	}
	call("main.lua:20", core.CallLimits{Hard: time.Millisecond}, 20*time.Millisecond)
	got := w.Timing()
	if len(got) != 3 || got[0].Step != "main.lua:20" || got[0].Hard != 1 {
		t.Fatalf("timing %+v", got)
	}
	l.Package("alpha", true, "download: GET https://h.example/p.mudcpk?sig=abc123&exp=9: status 403")
	l.View("alpha", "widgets")
	l.View("alpha", "widgets")
	l.View("alpha", "immersive mu/x/core room")
	l.Summary()
	l.Summary() // nothing ran since: nothing more
	b, err := os.ReadFile(l.Path())
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"WARN  timing  alpha: lua:pkg:mu/x/core main.lua:20 stopped at its hard limit (timeout) after",
		"over its soft limit",
		"INFO  timing  lua:pkg:mu/x/core main.lua:3: 2 calls, average",
		"https://h.example/p.mudcpk?" + Hidden,
		"view    alpha: immersive mu/x/core room",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	// the first three overruns and the tenth
	if n := strings.Count(s, "over its soft limit after"); n != 4 {
		t.Errorf("%d soft warnings", n)
	}
	if strings.Contains(s, "abc123") || strings.Count(s, "view    alpha: widgets") != 1 || strings.Count(s, "main.lua:3: 2 calls") != 1 {
		t.Errorf("log:\n%s", s)
	}
}
