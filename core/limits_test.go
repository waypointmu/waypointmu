// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseDurationAndSize(t *testing.T) {
	for _, c := range []struct {
		in   string
		want time.Duration
		bad  bool
	}{
		{"1000", time.Second, false}, {"100ms", 100 * time.Millisecond, false}, {"5s", 5 * time.Second, false},
		{" 1m ", time.Minute, false}, {"-5", 0, true}, {"soon", 0, true}, {"", 0, true},
	} {
		got, err := ParseDuration(c.in)
		if (err != nil) != c.bad || (!c.bad && time.Duration(got) != c.want) {
			t.Errorf("ParseDuration(%q) = %v, %v", c.in, time.Duration(got), err)
		}
	}
	for _, c := range []struct {
		in   string
		want Size
		bad  bool
	}{
		{"64M", 64 << 20, false}, {"128m", 128 << 20, false}, {"64MiB", 64 << 20, false}, {"1G", 1 << 30, false},
		{"512K", 512 << 10, false}, {"4096", 4096, false}, {"64MB", 64 << 20, false}, {"lots", 0, true}, {"-1M", 0, true},
	} {
		got, err := ParseSize(c.in)
		if (err != nil) != c.bad || (!c.bad && got != c.want) {
			t.Errorf("ParseSize(%q) = %v, %v", c.in, got, err)
		}
	}
}

func TestDefaultsValidAndMatchDefaultLimits(t *testing.T) {
	d := DefaultScriptLimits()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	c := d.CallLimits()
	if c.Handler != (CallLimits{Soft: 100 * time.Millisecond, Hard: time.Second}) ||
		c.Alias.Hard != 5*time.Second || c.Load.Hard != 5*time.Second || c.TF != (CallLimits{}) {
		t.Fatalf("call limits = %+v", c)
	}
	if DefaultLimits != c {
		t.Fatal("DefaultLimits must derive from DefaultScriptLimits")
	}
	if d.Memory != 64<<20 || d.MemoryExt != 128<<20 || d.LuaMaxInstructions != 50_000_000 ||
		d.SendRate != 50 || d.BreachMax != 3 || time.Duration(d.BreachWindow) != time.Minute {
		t.Fatalf("defaults = %+v", d)
	}
}

func TestMergeZeroInherits(t *testing.T) {
	g := DefaultScriptLimits()
	w := ScriptLimits{Deadline: Duration(3 * time.Second), Memory: 256 << 20}
	m := g.Merge(w)
	if time.Duration(m.Deadline) != 3*time.Second || m.Memory != 256<<20 {
		t.Fatalf("override not applied: %+v", m)
	}
	if m.AliasDeadline != g.AliasDeadline || m.SendRate != g.SendRate {
		t.Fatalf("zero fields must inherit: %+v", m)
	}
	if (ScriptLimits{}).WithDefaults() != g {
		t.Fatal("WithDefaults of zero must be the defaults")
	}
}

func TestValidateRejects(t *testing.T) {
	for _, c := range []struct {
		name  string
		value string
		msg   string
	}{
		{"script_deadline", "1", "script_deadline"},
		{"script_soft_deadline", "2s", "must not exceed"},
		{"script_memory", "512K", "at least 1M"},
		{"lua_max_instructions", "10", "lua_max_instructions"},
		{"script_breach_window", "100ms", "script_breach_window"},
	} {
		l := DefaultScriptLimits()
		if err := l.Set(c.name, c.value); err != nil {
			t.Fatalf("Set(%s,%s): %v", c.name, c.value, err)
		}
		if err := l.Validate(); err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s=%s: Validate() = %v, want %q", c.name, c.value, err, c.msg)
		}
	}
}

func TestSetGetRoundTripAndJSON(t *testing.T) {
	l := DefaultScriptLimits()
	for _, n := range ScriptLimitNames {
		v, ok := l.Get(n)
		if !ok {
			t.Fatalf("Get(%s) unknown", n)
		}
		var m ScriptLimits
		if err := m.Set(n, v); err != nil {
			t.Fatalf("Set(%s, %q): %v", n, v, err)
		}
		if got, _ := m.Get(n); got != v {
			t.Errorf("%s: round trip %q -> %q", n, v, got)
		}
	}
	if err := l.Set("script_bogus", "1"); err == nil {
		t.Fatal("unknown name must be rejected")
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"script_deadline":"1s"`, `"script_memory":"64M"`, `"script_soft_deadline":"100ms"`, `"lua_max_instructions":50000000`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("json %s lacks %s", b, want)
		}
	}
	var back ScriptLimits
	if err := json.Unmarshal(b, &back); err != nil || back != l {
		t.Fatalf("json round trip: %+v, %v", back, err)
	}
	var zero ScriptLimits
	if b, _ := json.Marshal(zero); string(b) != "{}" {
		t.Fatalf("zero override must marshal empty, got %s", b)
	}
}
