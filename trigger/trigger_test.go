// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// cursor is a minimal line.Cursor stand-in.
type cursor struct {
	text   string
	gagged bool
}

func (c *cursor) Text() string        { return c.text }
func (c *cursor) Gag()                { c.gagged = true }
func (c *cursor) Gagged() bool        { return c.gagged }
func (c *cursor) Replace(text string) { c.text = text }

// tfFake stands in for lang/tf: it registers no defs; its stage "calls gtfparser".
type tfFake struct {
	log  *[]string
	gag  string // gag lines containing this
	stop bool
}

func (m *tfFake) Lang() string                      { return LangTF }
func (m *tfFake) Compile(Pattern) (Compiled, error) { return nil, nil }
func (m *tfFake) Dispatch(kind Kind, defs []*Def, c *Context) bool {
	if len(defs) != 0 {
		panic("TF must never be handed registry defs")
	}
	*m.log = append(*m.log, "tf:"+kind.String())
	if c.Cursor != nil && m.gag != "" && strings.Contains(c.Cursor.Text(), m.gag) {
		c.Cursor.Gag()
	}
	return m.stop
}

// substrMatcher matches Pattern.Source as a substring of the line, input or key.
func subject(c *Context) string {
	switch {
	case c.Input != nil:
		return *c.Input
	case c.Key != "":
		return c.Key
	case c.Cursor != nil:
		return c.Cursor.Text()
	}
	return ""
}

// mudletFake is Lua-style: every matching trigger fires, in definition order; nothing stops.
type mudletFake struct{ lang string }

func (m mudletFake) Lang() string                        { return m.lang }
func (m mudletFake) Compile(p Pattern) (Compiled, error) { return p.Source, nil }
func (m mudletFake) Dispatch(_ Kind, defs []*Def, c *Context) bool {
	for _, d := range defs {
		if strings.Contains(subject(c), d.Compiled().(string)) {
			c.Match = Match{Groups: []string{d.Pattern.Source}}
			c.Fire(d)
		}
	}
	return false
}

// tfStyle has TF's rules: highest priority first, ties by definition order; a match that is not
// fall-through stops lower ones.
type tfStyle struct{ lang string }

func (m tfStyle) Lang() string { return m.lang }
func (m tfStyle) Compile(p Pattern) (Compiled, error) {
	if p.Source == "" {
		return nil, errors.New("empty pattern")
	}
	return p.Source, nil
}
func (m tfStyle) Dispatch(_ Kind, defs []*Def, c *Context) bool {
	sort.SliceStable(defs, func(i, j int) bool { return defs[i].Priority > defs[j].Priority })
	for _, d := range defs {
		if strings.Contains(subject(c), d.Compiled().(string)) {
			c.Fire(d)
			if !d.Fall {
				return true
			}
		}
	}
	return false
}

func newReg(t *testing.T, log *[]string, opts Options) *Registry {
	t.Helper()
	r := New(opts)
	for _, m := range []Matcher{&tfFake{log: log, gag: "secret"}, mudletFake{LangLua}, mudletFake{LangJS}} {
		if err := r.RegisterMatcher(m); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func add(t *testing.T, r *Registry, d Def) ID {
	t.Helper()
	d.Enabled = true
	id, err := r.Add(d)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func rec(log *[]string, s string) Handler { return func(*Context) { *log = append(*log, s) } }

func TestLineOrderAcrossLanguagesAndGags(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	var sawGag []bool
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangJS, Source: "secret"}, Handler: func(c *Context) {
		log = append(log, "js")
		sawGag = append(sawGag, c.Gagged())
	}})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "secret"}, Handler: func(c *Context) {
		log = append(log, "lua")
		sawGag = append(sawGag, c.Gagged())
	}})
	cur := &cursor{text: "the secret word"}
	r.DispatchLine(&Context{Cursor: cur})
	if want := []string{"tf:line", "lua", "js"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("order %v, want %v", log, want)
	}
	if !reflect.DeepEqual(sawGag, []bool{true, true}) || !cur.Gagged() {
		t.Fatalf("a gag from TF must reach Lua and JS as a flag, got %v", sawGag)
	}
}

func TestStopEndsOnlyItsOwnLanguage(t *testing.T) {
	var log []string
	r := New(Options{})
	r.RegisterMatcher(&tfFake{log: &log, stop: true})
	r.RegisterMatcher(tfStyle{LangLua})
	r.RegisterMatcher(mudletFake{LangJS})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: rec(&log, "lua1")})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: rec(&log, "lua2")})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangJS, Source: "x"}, Handler: rec(&log, "js")})
	r.DispatchLine(&Context{Cursor: &cursor{text: "x"}})
	// TF stopped (its own stage), lua1 stopped lua2, JS still sees the line.
	if want := []string{"tf:line", "lua1", "js"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
}

func TestEachMatcherKeepsItsOwnSemantics(t *testing.T) {
	var log []string
	r := New(Options{Order: []string{"tfstyle", "mudlet"}})
	r.RegisterMatcher(tfStyle{"tfstyle"})
	r.RegisterMatcher(mudletFake{"mudlet"})
	for _, lang := range []string{"tfstyle", "mudlet"} {
		add(t, r, Def{Kind: Line, Priority: 1, Pattern: Pattern{Lang: lang, Source: "hit"}, Handler: rec(&log, lang+":low")})
		add(t, r, Def{Kind: Line, Priority: 9, Pattern: Pattern{Lang: lang, Source: "hit"}, Handler: rec(&log, lang+":high")})
		add(t, r, Def{Kind: Line, Priority: 5, Fall: true, Pattern: Pattern{Lang: lang, Source: "hit"}, Handler: rec(&log, lang+":fall")})
	}
	r.DispatchLine(&Context{Cursor: &cursor{text: "hit"}})
	// TF-style: priority 9 fires and, not being fall-through, stops 5 and 1.
	// Mudlet-style: every match fires, in definition order; priorities mean nothing to it.
	want := []string{"tfstyle:high", "mudlet:low", "mudlet:high", "mudlet:fall"}
	if !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
}

func TestReplaceIsSeenByLaterStages(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "orc"}, Handler: func(c *Context) { c.Cursor.Replace("an ORC attacks") }})
	var jsSaw string
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangJS, Source: "ORC"}, Handler: func(c *Context) { jsSaw = c.Cursor.Text() }})
	r.DispatchLine(&Context{Cursor: &cursor{text: "an orc attacks"}})
	if jsSaw != "an ORC attacks" {
		t.Fatalf("JS saw %q", jsSaw)
	}
}

// C14: TF's path runs before the send boundary; at the boundary Lua aliases then JS aliases see
// the line, a consuming alias ends it, and TF is not consulted again.
func TestTypedLineOrderAtSendBoundary(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	add(t, r, Def{Kind: Alias, Pattern: Pattern{Lang: LangLua, Source: "n"}, Handler: func(c *Context) {
		log = append(log, "lua:"+*c.Input)
		*c.Input = "north"
	}})
	add(t, r, Def{Kind: Alias, Pattern: Pattern{Lang: LangJS, Source: "north"}, Handler: func(c *Context) {
		log = append(log, "js:"+*c.Input)
	}})
	out, ok := r.AtSend("s", "w", "n")
	if !ok || out != "north" {
		t.Fatalf("AtSend = %q, %v", out, ok)
	}
	if want := []string{"lua:n", "js:north"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("order %v, want %v (TF must not run at the boundary)", log, want)
	}

	log = nil
	add(t, r, Def{Kind: Alias, Pattern: Pattern{Lang: LangLua, Source: "eat"}, Handler: func(c *Context) { *c.Input = "" }})
	add(t, r, Def{Kind: Alias, Pattern: Pattern{Lang: LangJS, Source: "eat"}, Handler: rec(&log, "js-must-not-run")})
	if out, ok := r.AtSend("s", "w", "eat this"); ok || out != "" {
		t.Fatalf("a consuming Lua alias must end the line, got %q %v", out, ok)
	}
	if len(log) != 0 {
		t.Fatalf("JS ran after Lua consumed the line: %v", log)
	}

	if out, ok := r.AtSend("s", "w", "say hi"); !ok || out != "say hi" {
		t.Fatalf("an unmatched line must pass unchanged, got %q %v", out, ok)
	}
}

func TestGroupsShotsFindAndOwners(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	a := add(t, r, Def{Owner: "pkgA", Name: "hp", Group: "combat", Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "hp"}, Handler: rec(&log, "hp")})
	add(t, r, Def{Owner: "pkgA", Name: "once", Group: "misc", Shots: 2, Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "hp"}, Handler: rec(&log, "shot")})
	add(t, r, Def{Owner: "pkgB", Name: "hp", Group: "combat", Kind: Line, Pattern: Pattern{Lang: LangJS, Source: "hp"}, Handler: rec(&log, "B")})

	if n := r.EnableGroup("pkgA", "combat", false); n != 1 {
		t.Fatalf("EnableGroup touched %d", n)
	}
	for range 3 {
		r.DispatchLine(&Context{Cursor: &cursor{text: "hp 10"}})
	}
	if want := []string{"tf:line", "shot", "B", "tf:line", "shot", "B", "tf:line", "B"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
	if ids := r.Find("pkgA", "once"); len(ids) != 0 {
		t.Fatalf("an exhausted one-shot def must be removed, found %v", ids)
	}
	if ids := r.Find("pkgA", "hp"); !reflect.DeepEqual(ids, []ID{a}) {
		t.Fatalf("Find = %v", ids)
	}
	if n := r.RemoveOwner("pkgB"); n != 1 {
		t.Fatalf("RemoveOwner removed %d", n)
	}
	log = nil
	r.EnableGroup("pkgA", "combat", true)
	r.DispatchLine(&Context{Cursor: &cursor{text: "hp"}})
	if want := []string{"tf:line", "hp"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
}

func TestWorldFilter(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	add(t, r, Def{World: "nexus", Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: rec(&log, "nexus")})
	add(t, r, Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: rec(&log, "any")})
	r.DispatchLine(&Context{World: "other", Cursor: &cursor{text: "x"}})
	r.DispatchLine(&Context{World: "nexus", Cursor: &cursor{text: "x"}})
	if want := []string{"tf:line", "any", "tf:line", "nexus", "any"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
}

func TestKeysFirstStopConsumes(t *testing.T) {
	var log []string
	r := New(Options{})
	r.RegisterMatcher(&tfFake{log: &log})
	r.RegisterMatcher(tfStyle{LangLua})
	r.RegisterMatcher(tfStyle{LangJS})
	add(t, r, Def{Kind: Key, Pattern: Pattern{Lang: LangLua, Source: "F5"}, Handler: rec(&log, "lua-F5")})
	add(t, r, Def{Kind: Key, Pattern: Pattern{Lang: LangJS, Source: "F5"}, Handler: rec(&log, "js-F5")})
	if !r.DispatchKey("s", "w", "F5") {
		t.Fatal("F5 should be consumed")
	}
	if want := []string{"tf:key", "lua-F5"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
	if r.DispatchKey("s", "w", "F6") {
		t.Fatal("F6 has no binding")
	}
}

func TestAddErrors(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	h := rec(&log, "x")
	cases := []struct {
		d    Def
		want error
	}{
		{Def{Pattern: Pattern{Lang: LangTF, Source: "x"}, Handler: h}, ErrTFDefs},
		{Def{Pattern: Pattern{Lang: "py", Source: "x"}, Handler: h}, ErrNoMatcher},
		{Def{Pattern: Pattern{Lang: LangLua, Source: "x"}}, ErrNoHandler},
		{Def{Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: h, Shots: -1}, ErrBadShots},
	}
	for _, c := range cases {
		if _, err := r.Add(c.d); !errors.Is(err, c.want) {
			t.Errorf("Add(%+v) = %v, want %v", c.d.Pattern, err, c.want)
		}
	}
	if err := r.RegisterMatcher(mudletFake{"py"}); !errors.Is(err, ErrUnknownLang) {
		t.Fatalf("RegisterMatcher outside the order = %v", err)
	}
	if _, err := r.AddTimer(TimerDef{Lang: LangLua, Interval: time.Second, Handler: func() {}}); !errors.Is(err, ErrNoTimers) {
		t.Fatalf("AddTimer without a TimerHost = %v", err)
	}
}

func TestTimersOnTheLoop(t *testing.T) {
	clk := core.NewFakeClock(time.Unix(0, 0))
	l := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	defer l.Close()
	r := New(Options{Timers: l})
	var log []string
	once, _ := r.AddTimer(TimerDef{Owner: "p", Name: "once", Lang: LangLua, Interval: 2 * time.Second, Enabled: true, Handler: func() { log = append(log, "once") }})
	_, _ = r.AddTimer(TimerDef{Owner: "p", Name: "tick", Group: "g", Lang: LangJS, Interval: time.Second, Repeat: true, Shots: 3, Enabled: true, Handler: func() { log = append(log, "tick") }})
	for i := range 5 {
		clk.Advance(time.Second)
		l.RunUntilIdle()
		if i == 0 {
			r.EnableGroup("p", "g", false) // the next tick is skipped, not cancelled
		}
		if i == 1 {
			r.EnableGroup("p", "g", true)
		}
	}
	// t=1 tick, t=2 once (tick skipped), t=3 tick, t=4 tick (3rd shot -> removed), t=5 nothing.
	if want := []string{"tick", "once", "tick", "tick"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
	if r.RemoveTimer(once) {
		t.Fatal("a fired one-shot timer must already be gone")
	}
	if len(r.timers) != 0 {
		t.Fatalf("%d timers left", len(r.timers))
	}
}

func TestWatchdogGuardInterruptsOverrunAndExemptsTF(t *testing.T) {
	clk := core.NewFakeClock(time.Unix(0, 0))
	l := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	defer l.Close()
	var interrupted []string
	g := WatchdogGuard{
		W: l.Watchdog(),
		Interrupt: func(lang, world string) func() {
			return func() { interrupted = append(interrupted, lang+"@"+world) }
		},
	}
	r := New(Options{Guard: g})
	var log []string
	r.RegisterMatcher(&tfFake{log: &log})
	r.RegisterMatcher(mudletFake{LangLua})
	add(t, r, Def{Kind: Line, Name: "slow", Pattern: Pattern{Lang: LangLua, Source: "x"}, Handler: func(*Context) {
		clk.Advance(1500 * time.Millisecond) // the handler "runs" past the 1 s hard limit
	}})
	r.DispatchLine(&Context{World: "nexus", Cursor: &cursor{text: "x"}})
	if want := []string{"lua@nexus"}; !reflect.DeepEqual(interrupted, want) {
		t.Fatalf("interrupts %v, want %v", interrupted, want)
	}

	// TF has no wall clock: even a very long TF call is never interrupted.
	interrupted = nil
	if g.Call(LangTF, Line, "nexus", "macro", func() { clk.Advance(time.Hour) }) || len(interrupted) != 0 {
		t.Fatal("TF calls must be exempt from the watchdog")
	}

	// Aliases get their own 5 s limit: 1.5 s is fine for an alias.
	if g.Call(LangLua, Alias, "nexus", "alias", func() { clk.Advance(1500 * time.Millisecond) }) {
		t.Fatal("an alias under its 5 s limit was interrupted")
	}
	// A per-world override applies.
	g.Limits = func(string) core.ScriptLimits {
		lim := core.DefaultScriptLimits()
		lim.Deadline = core.Duration(5 * time.Second)
		return lim
	}
	if g.Call(LangJS, Line, "nexus", "slowok", func() { clk.Advance(2 * time.Second) }) {
		t.Fatal("a 5 s override must allow a 2 s handler")
	}
}

// A world's triggers keep firing for it after a rename; another world's do not start to.
func TestRenameWorldKeepsTriggers(t *testing.T) {
	var log []string
	r := newReg(t, &log, Options{})
	add(t, r, Def{Kind: Line, World: "old", Pattern: Pattern{Lang: LangLua, Source: "hit"}, Handler: rec(&log, "mine")})
	add(t, r, Def{Kind: Line, World: "other", Pattern: Pattern{Lang: LangLua, Source: "hit"}, Handler: rec(&log, "other")})
	r.RenameWorld("old", "new")
	r.DispatchLine(&Context{World: "new", Cursor: &cursor{text: "hit"}})
	r.DispatchLine(&Context{World: "old", Cursor: &cursor{text: "hit"}})
	if want := []string{"tf:line", "mine", "tf:line"}; !reflect.DeepEqual(log, want) {
		t.Fatalf("got %v, want %v", log, want)
	}
}
