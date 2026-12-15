// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/trigger"
)

// prefilterDiff compiles pat through the matcher (with the prefilter) and with the prefilter
// switched off, and reports a difference on the line. ok is false when the pattern does not compile.
func prefilterDiff(t testing.TB, pat string, flags trigger.Flags, line string) (diff string, ok bool) {
	cm, err := Matcher{}.Compile(trigger.Pattern{Lang: trigger.LangJS, Style: "regex", Source: pat, Flags: flags})
	if err != nil {
		return "", false
	}
	c := cm.(*compiled)
	plain := *c
	plain.need, plain.anchored = "", false
	a, aok := c.match(line, nil)
	b, bok := plain.match(line, nil)
	if aok != bok {
		return "filtered " + boolStr(aok) + " unfiltered " + boolStr(bok) + " need=" + c.need, true
	}
	if aok {
		if strings.Join(a.Groups, "\x00") != strings.Join(b.Groups, "\x00") || len(a.Spans) != len(b.Spans) {
			return "captures differ", true
		}
	}
	return "", true
}

func boolStr(b bool) string {
	if b {
		return "match"
	}
	return "nomatch"
}

var fuzzAtoms = []string{
	"a", "b", "c", "ab", "abc", "foo", "bar", "You hit ", " gold", "x", "1", "41", "é", "日本", "<name>", ".", `\.`, `\d`, `\s`, `\w`, `\b`, `\B`,
	`\x41`, `\x{e9}`, `\101`, `\012`, `\cA`, `\1`, `\11`, `\g1`, `\g{1}`, `\g-1`, `\k<n>`, `\k{n}`, `\k'n'`, `\g{n}`, `\p{L}`, `\o{101}`, `\N`, `\R`, `\h`, `\K`, `\Qab\E`, `\E`,
	"[ab]", "[^ab]", "[a-c]", `[\]x]`, "[]a]", "[[:alpha:]]", "(a)", "(?:ab)", "(?<n>a)", "(?P<m>b)", "(?=a)", "(?!b)", "(?<=a)", "(?<!b)", "(?>ab)",
	"(ab)?", "(a|b)", "(?i)", "(?i:ab)", "(?-i)", "(?x)", "(?s)", "(?m)", "(?#cm)", "(*UTF)", "(?(1)a|b)", "(?1)", "(?R)", "(?&n)", "(?P>n)", "(?P=n)",
	"a?", "a*", "a+", "a{0,3}", "a{2}", "a{,3}", "a{", "a}", "a+?", "a*?", "a++", "a*+", "ab?", "ab*", "{", "}", "{1}", "^", "$", "|",
}

func genPattern(r *rand.Rand) string {
	var sb strings.Builder
	if r.Intn(4) == 0 {
		sb.WriteString("^")
	}
	n := 1 + r.Intn(6)
	for i := 0; i < n; i++ {
		sb.WriteString(fuzzAtoms[r.Intn(len(fuzzAtoms))])
	}
	if r.Intn(8) == 0 {
		sb.WriteString("$")
	}
	return sb.String()
}

var fuzzLines = []string{
	"", "a", "b", "ab", "abc", "abcabc", "A", "AB", "41", "aa", "aaa", "foo bar", "You hit orc", "x You hit orc", "5 gold coins", " gold", "é", "日本語", "café",
	"<name>", "a.b", "a\nb", "ab\nabc", "\n", "a\x00b", "\xff\xfe", "aA", "Aa", "ab1", "11", "a{", "a}", "{", "a{,3}", "<n>", "aab", "bab", "foo\nbar", "1a1",
	strings.Repeat("a", 5000), strings.Repeat("ab", 3000) + "foo", "éé", "x" + strings.Repeat(" gold", 100), "\x01", "\x0a", "\x41",
}

func randLine(r *rand.Rand) string {
	if r.Intn(3) == 0 {
		return fuzzLines[r.Intn(len(fuzzLines))]
	}
	var sb strings.Builder
	n := r.Intn(6)
	for i := 0; i < n; i++ {
		sb.WriteString(fuzzAtomsLine[r.Intn(len(fuzzAtomsLine))])
	}
	return sb.String()
}

var fuzzAtomsLine = []string{"a", "b", "c", "ab", "foo", "bar", " ", "\n", "A", "1", "41", "é", "日", "<name>", "{", "}", "\x01", "\x0b", "é", "You hit ", " gold", "n", "<n>", "aa"}

func TestPrefilterRandomDifferential(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	pairs, compiled := 0, 0
	seen := map[string]bool{}
	for p := 0; p < 6000; p++ {
		pat := genPattern(r)
		for _, fl := range []trigger.Flags{0, trigger.CaseInsensitive} {
			lines := append([]string(nil), fuzzLines...)
			for i := 0; i < 20; i++ {
				lines = append(lines, randLine(r))
			}
			for _, ln := range lines {
				d, ok := prefilterDiff(t, pat, fl, ln)
				if !ok {
					break
				}
				pairs++
				if d != "" && !seen[pat] {
					seen[pat] = true
					t.Errorf("pattern %q flags %v line %q: %s", pat, fl, ln, d)
				}
			}
			if fl == 0 {
				compiled++
			}
		}
	}
	t.Logf("%d patterns, %d (pattern,line) pairs", compiled, pairs)
}

func FuzzPrefilter(f *testing.F) {
	for _, a := range fuzzAtoms {
		f.Add("^"+a+"b", "ab")
		f.Add(a+"c", "xc"+a)
	}
	f.Add(`(?<n>a)\k<n>`, "aa")
	f.Add(`\x41b`, "Ab")
	f.Fuzz(func(t *testing.T, pat, line string) {
		for _, fl := range []trigger.Flags{0, trigger.CaseInsensitive} {
			if d, ok := prefilterDiff(t, pat, fl, line); ok && d != "" {
				t.Fatalf("pattern %q flags %v line %q: %s", pat, fl, line, d)
			}
		}
	})
}
