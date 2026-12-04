// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import (
	"reflect"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/line"
)

func TestColorCondParseAndString(t *testing.T) {
	for _, s := range []string{"fg:2,bg:ignore", "fg:ignore,bg:default", "fg:#ff0000,bg:0", "fg:default,bg:default"} {
		c, err := ParseColorCond(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if c.String() != s {
			t.Errorf("%s round-trips as %s", s, c.String())
		}
	}
	if _, err := ParseColorCond("fg:ignore"); err != ErrColorIgnored {
		t.Errorf("ignoring both sides: %v", err)
	}
	for _, bad := range []string{"fg:300", "fg:red", "colour:1", "fg"} {
		if _, err := ParseColorCond(bad); err == nil {
			t.Errorf("%q should not parse", bad)
		}
	}
	if s, _ := ColorSelANSI(-2); s.Mode != ColorDefault {
		t.Error("-2 is the default colour")
	}
	if _, err := ColorSelANSI(-3); err == nil {
		t.Error("-3 is not a colour")
	}
	if n, ok := (ColorSel{Mode: ColorExact, Color: line.IndexColor(9)}).ANSI(); !ok || n != 9 {
		t.Error("ANSI of index 9")
	}
}

func cells(spec ...any) []CellColor {
	// pairs of (fg, bg) repeated count times: count, fg, bg
	var out []CellColor
	for i := 0; i+2 < len(spec); i += 3 {
		for range spec[i].(int) {
			out = append(out, CellColor{Fg: spec[i+1].(line.Color), Bg: spec[i+2].(line.Color)})
		}
	}
	return out
}

func TestColorRuns(t *testing.T) {
	def := line.Color{}
	green, red := line.IndexColor(2), line.IndexColor(1)
	cs := cells(6, def, def, 5, green, def, 6, def, def, 3, green, red)
	g, _ := ParseColorCond("fg:2")
	if got := g.Runs(cs, nil); !reflect.DeepEqual(got, [][2]int{{6, 11}, {17, 20}}) {
		t.Errorf("green runs %v", got)
	}
	gr, _ := ParseColorCond("fg:2,bg:1")
	if got := gr.Runs(cs, nil); !reflect.DeepEqual(got, [][2]int{{17, 20}}) {
		t.Errorf("green on red %v", got)
	}
	d, _ := ParseColorCond("fg:default,bg:default")
	if got := d.Runs(cs, nil); !reflect.DeepEqual(got, [][2]int{{0, 6}, {11, 17}}) {
		t.Errorf("default runs %v", got)
	}
	// with a palette, colours compare by appearance: #008000 is palette 2
	pal := func(c line.Color, bg bool) uint32 {
		switch c.Kind {
		case line.RGB:
			return c.RGB
		case line.Indexed:
			return [...]uint32{0x000000, 0x800000, 0x008000}[c.Index%3]
		}
		if bg {
			return 0x000000
		}
		return 0xc0c0c0
	}
	cs2 := cells(2, line.RGBColor(0x008000), def, 2, green, def)
	if got := g.Runs(cs2, pal); !reflect.DeepEqual(got, [][2]int{{0, 4}}) {
		t.Errorf("palette runs %v", got)
	}
	if got := g.Runs(cs2, nil); !reflect.DeepEqual(got, [][2]int{{2, 4}}) {
		t.Errorf("identity runs %v", got)
	}
	// the default background is black in this palette, so an explicit black background matches it
	db, _ := ParseColorCond("bg:default")
	if got := db.Runs(cells(1, def, line.IndexColor(0), 1, def, red), pal); !reflect.DeepEqual(got, [][2]int{{0, 1}}) {
		t.Errorf("default background by appearance %v", got)
	}
}

// andRun feeds lines to an And whose conditions are substrings.
func andRun(a *And, conds []string, lines ...string) [][]string {
	var fired [][]string
	for _, l := range lines {
		done := a.Line(func(i int) (Captures, bool) {
			if contains(l, conds[i]) {
				return Captures{Groups: []string{l}}, true
			}
			return Captures{}, false
		})
		for _, d := range done {
			var g []string
			for _, c := range d {
				if len(c.Groups) > 0 {
					g = append(g, c.Groups[0])
				} else {
					g = append(g, "")
				}
			}
			fired = append(fired, g)
		}
	}
	return fired
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestAndSameLineAndDelta(t *testing.T) {
	conds := []string{"alpha", "beta"}
	// delta 0: both on one line
	a := &And{Conditions: 2}
	if got := andRun(a, conds, "alpha beta"); !reflect.DeepEqual(got, [][]string{{"alpha beta", "alpha beta"}}) {
		t.Errorf("same line %v", got)
	}
	if got := andRun(a, conds, "alpha", "beta"); got != nil {
		t.Errorf("delta 0 must not span lines: %v", got)
	}
	// delta 1: the second may come on the next line, not the one after
	a = &And{Conditions: 2, Delta: 1}
	if got := andRun(a, conds, "alpha", "beta"); !reflect.DeepEqual(got, [][]string{{"alpha", "beta"}}) {
		t.Errorf("next line %v", got)
	}
	if got := andRun(a, conds, "alpha", "x", "beta"); got != nil {
		t.Errorf("past the delta %v", got)
	}
	if a.Pending() != 0 {
		t.Errorf("pending %d", a.Pending())
	}
	// every start is its own partial match
	a = &And{Conditions: 2, Delta: 2}
	if got := andRun(a, conds, "alpha 1", "alpha 2", "beta"); len(got) != 2 {
		t.Errorf("two partials should both complete: %v", got)
	}
}

func TestAndSpacer(t *testing.T) {
	// alpha, then skip one line, then beta
	a := &And{Conditions: 3, Delta: 5, Spacer: func(i int) (int, bool) { return 1, i == 1 }}
	conds := []string{"alpha", "", "beta"}
	got := andRun(a, conds, "alpha", "skipped", "beta")
	if !reflect.DeepEqual(got, [][]string{{"alpha", "", "beta"}}) {
		t.Errorf("spacer %v", got)
	}
}

func TestAndBounded(t *testing.T) {
	a := &And{Conditions: 2, Delta: 1 << 20}
	for range MaxAndPartials + 10 {
		andRun(a, []string{"a", "zzz"}, "a")
	}
	if a.Pending() != MaxAndPartials {
		t.Errorf("pending %d", a.Pending())
	}
}

func TestFireLength(t *testing.T) {
	f := FireLength{Lines: 2}
	if f.Next() {
		t.Error("closed before a match")
	}
	f.Matched()
	if !f.Next() || !f.Next() || f.Next() {
		t.Error("open for exactly two lines")
	}
}

func TestRegistryStats(t *testing.T) {
	r := New(Options{})
	if err := r.RegisterMatcher(mudletFake{lang: LangLua}); err != nil {
		t.Fatal(err)
	}
	h := func(*Context) {}
	_, _ = r.Add(Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "a"}, Enabled: true, Handler: h,
		Multi: &Multi{Patterns: []Pattern{{Lang: LangLua, Source: "b"}}}})
	_, _ = r.Add(Def{Kind: Line, Pattern: Pattern{Lang: LangLua, Source: "c"}, World: "other", Enabled: true, Handler: h})
	_, _ = r.Add(Def{Kind: Alias, Pattern: Pattern{Lang: LangLua, Source: "d"}, Handler: h})
	s := r.Stats("w", "")
	want := ProfileStats{Triggers: Stats{Total: 1, Temp: 1, Active: 1, Patterns: 2, ActivePatterns: 2},
		Aliases: Stats{Total: 1, Temp: 1}}
	if s != want {
		t.Errorf("stats %+v", s)
	}
	if all := r.Stats("", LangLua); all.Triggers.Total != 2 {
		t.Errorf("every world %+v", all)
	}
}
