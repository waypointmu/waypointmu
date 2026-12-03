// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var seeds = []string{
	"plain text",
	"\x1b[1;31mred\x1b[0m",
	sec + `<send href="a|b" hint="x|y|z">t</send>`,
	sec + `<!ELEMENT ex "<send href='go &dir;'>" ATT='dir' FLAG='set e'><ex n>N</ex>`,
	sec + `<!ENTITY hp 40 PUBLISH>&hp; &lt;&#65;`,
	"\x1b[4z<send>a</send>\x1b[2z<b>x\x1b[6z<color #fff>y",
	"<b><i><u>nest</i></b>",
	"This world is Pueblo 1.10 Enhanced.",
	`</xch_mudtext><a xch_cmd="look">x</a><ul><li>a</ul>`,
	"<<<>>>&&&;;;\x1b[\x1b]8;;http://x\x07",
	"\xff\xfe<b>\xc3</b>",
}

// FuzzMXP: no panic, bounded output, and the text of an MXP line never grows beyond what entity
// limits allow.
func FuzzMXP(f *testing.F) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		d := NewDecoder(Options{})
		d.EnableMXP(true)
		for _, part := range strings.Split(in, "\n") {
			r := d.Decode(part)
			checkBounded(t, part, r, d)
		}
	})
}

// FuzzPueblo drives the Pueblo path (handshake, then HTML).
func FuzzPueblo(f *testing.F) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		d := NewDecoder(Options{})
		d.Decode("This world is Pueblo 1.10 Enhanced.")
		d.Decode("</xch_mudtext>")
		for _, part := range strings.Split(in, "\n") {
			checkBounded(t, part, d.Decode(part), d)
		}
	})
}

func checkBounded(t *testing.T, in string, r Result, d *Decoder) {
	t.Helper()
	total := 0
	for _, l := range r.Lines {
		total += len(l.Text())
	}
	// Output can grow only by entity substitution and element expansion, both capped.
	maxGrowth := len(in)*(d.limits().EntityBytes+8) + 64
	if total > maxGrowth {
		t.Fatalf("output %d bytes from %d input bytes", total, len(in))
	}
	if len(d.stack) > d.limits().Stack {
		t.Fatalf("stack %d over cap", len(d.stack))
	}
	if len(d.ents) > d.limits().Entities || len(d.elems) > d.limits().Elements {
		t.Fatal("tables over cap")
	}
	_ = utf8.ValidString // invalid UTF-8 is passed through as given; renderers sanitise
}
