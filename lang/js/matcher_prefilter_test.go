// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/trigger"
)

func TestLiteralPrefix(t *testing.T) {
	for _, c := range []struct {
		src      string
		lit      string
		anchored bool
	}{
		{`^You hit (?<who>\w+) for (\d+)`, "You hit ", true},
		{`(\d+) gold coins`, " gold coins", false},
		{`^(?<who>\w+) tells you: x`, " tells you: x", false},
		{`^(a)?bc`, "bc", false},
		{`^[ab]+cd(e)*`, "cd", false},
		{`gold coins (\d+)`, "gold coins ", false},
		{`^ab*c`, "a", true},
		{`^abc?`, "ab", true},
		{`^abc{2}`, "ab", true},
		{`^ab|cd`, "", false},
		{`(?i)^ab`, "", false},
		{`^\d+`, "", false},
		{`^`, "", false},
		{`^a.b`, "a", true},
		{`caf\x{e9}`, "", false},  // multi-character escape: no prefilter
		{`\\x41b`, "x41b", false}, // an escaped backslash then plain text
		{`^naïve`, "na", true},
		{`^(?<x>a)b`, "b", false},
		{`[[:alpha:]0]`, "", false}, // the "]" of [:alpha:] does not end the class
		{`x[[:alpha:]]y[[.a.]]z`, "x", false},
	} {
		lit, anchored := literalPrefix(c.src)
		if lit != c.lit || anchored != c.anchored {
			t.Errorf("literalPrefix(%q) = %q, %v; want %q, %v", c.src, lit, anchored, c.lit, c.anchored)
		}
	}
}

// The prefilter is only a shortcut: with and without it every pattern gives the same answer.
func TestPrefilterSameAnswer(t *testing.T) {
	pats := []string{`^You hit (\w+)`, `gold coins (\d+)`, `^ab*c`, `^abc?`, `x{2}y`, `^a.b`, `^naïve (\w+)`, `^ab|cd`, `(?m)^b`, `^[ab]c`}
	lines := []string{"You hit orc", "x You hit orc", "5 gold coins 7", "gold coins 12", "ac", "abbbc", "ab", "abc", "xxy", "xy", "axb", "naïve one", "na", "cd", "ab\nb", "bc", ""}
	for _, p := range pats {
		cm, err := Matcher{}.Compile(trigger.Pattern{Lang: trigger.LangJS, Style: "regex", Source: p})
		if err != nil {
			t.Fatal(err)
		}
		c := cm.(*compiled)
		plain := *c
		plain.need = ""
		for _, l := range lines {
			a, aok := c.match(l, nil)
			b, bok := plain.match(l, nil)
			if aok != bok || len(a.Groups) != len(b.Groups) {
				t.Errorf("pattern %q line %q: filtered %v %v, unfiltered %v %v", p, l, aok, a.Groups, bok, b.Groups)
			}
		}
	}
}

// Regression: escapes with an operand (\x41, \101, \012, \cA, \g1, \g-1, \k<n>, (?#...)) used to
// leave their operand behind as "required literal" text, so the line "A" never reached PCRE for \x41.
func TestPrefilterMultiCharEscapes(t *testing.T) {
	for _, c := range []struct{ pat, line string }{
		{`\x41b`, "Ab"}, {`\101`, "A"}, {`\012`, "\n"}, {`a\cA`, "a\x01"}, {`(a)\g1`, "aa"}, {`(a)\g-1`, "aa"},
		{`(?<n>a)\k<n>`, "aa"}, {`(?<n>a)\k'n'`, "aa"}, {`(a)\11`, "a\t"}, {`\p{Lu}x`, "Ax"}, {`x(?#c)y`, "xy"},
	} {
		d, ok := prefilterDiff(t, c.pat, 0, c.line)
		if !ok {
			t.Errorf("%q does not compile", c.pat)
			continue
		}
		if d != "" {
			t.Errorf("%q on %q: %s", c.pat, c.line, d)
		}
	}
}
