// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A Lua script hears a TinyFugue variable change with wpmu.on("var", pattern, fn), typed and with the old
// value, and a pattern narrows it. The engine's interpreter does not import the process environment as
// variables (WithoutEnvironment), so nothing from it can reach a script.
func TestLuaHearsVariableChanges(t *testing.T) {
	t.Setenv("WPMU_VARTEST_SECRET", "hunter2")
	g := newFakeGame(t)
	s := newScreenEngine(t, false)
	if v, _ := s.e.VarGet("WPMU_VARTEST_SECRET"); v != "" {
		t.Fatal("the engine's interpreter imported the process environment")
	}
	if _, err := s.e.Connect(WorldSpec{Name: "vt", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	s.e.PlayerSend("vt", `/lua wpmu.on("var", "wrapspace", function(ev) wpmu.echo("only " .. ev.name .. "=" .. tostring(ev.value) .. " was " .. tostring(ev.old)) end) `+
		`wpmu.on("var", function(ev) wpmu.echo("any " .. ev.name .. "=" .. tostring(ev.value) .. " " .. type(ev.value)) end) wpmu.echo("var listeners ready")`)
	eventually(t, s.r, "the listeners", func() bool { return strings.Contains(s.r.dump(), "var listeners ready") })

	_ = s.e.Do(func() {
		s.e.in.Exec("/set wrapspace=3")   // a special integer: typed, and the pattern matches
		s.e.in.Exec("/set plainthing=on") // a user variable: only the catch-all hears it
	})
	eventually(t, s.r, "the events", func() bool {
		d := s.r.dump()
		return strings.Contains(d, "only wrapspace=3 was 4") && strings.Contains(d, "any wrapspace=3 number") &&
			strings.Contains(d, "any plainthing=on string")
	})
	d := s.r.dump()
	if strings.Contains(d, "hunter2") {
		t.Fatal("a value from the process environment reached a Lua script")
	}
	if strings.Contains(d, "only plainthing") {
		t.Fatal("a pattern for wrapspace heard plainthing")
	}
}
