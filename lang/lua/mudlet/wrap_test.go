// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
)

// The console wraps for the Lua API; front ends get the logical line back exactly.
func TestWrapRejoinsLogicalLines(t *testing.T) {
	for _, tc := range []struct {
		text           string
		width, ind, hg int
		want           []string
	}{
		{"the quick brown fox jumps over the lazy dog", 20, 0, 0, []string{"the quick brown fox ", "jumps over the lazy ", "dog"}},
		{"the quick brown fox jumps over the lazy dog", 20, 2, 4, []string{"  the quick brown ", "    fox jumps over ", "    the lazy dog"}},
		{"aaaa      bbbb", 8, 0, 0, []string{"aaaa    ", "bbbb"}},
		{"日本語のテキストです", 10, 0, 0, []string{"日本語のテ", "キストです"}},
	} {
		c := newConsole("t", 0)
		c.now = func() int64 { return 1_700_000_000_000 } // a clock, as a layer gives its consoles
		c.wrap, c.indent = tc.width, [2]int{tc.ind, tc.hg}
		c.appendText(tc.text + "\n")
		got := c.getLines(0, c.last())
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%q at %d: lines %q, want %q", tc.text, tc.width, got, tc.want)
		}
		cells, end := c.logicalLine(0)
		var b strings.Builder
		for _, ch := range cells {
			b.WriteRune(ch.r)
		}
		if b.String() != tc.text || end != len(tc.want)-1 {
			t.Errorf("%q: logical line %q (to line %d), want the text back", tc.text, b.String(), end)
		}
		lines, times := consoleLines(c)
		if len(lines) != 1 || len(times) != 1 || times[0].(float64) <= 0 {
			t.Errorf("%q: console node shows %d lines, times %v; want one logical line with its time", tc.text, len(lines), times)
		}
	}
}

// A trim takes a batch of lines from the top and moves the cursor with the lines left.
func TestConsoleBufferTrim(t *testing.T) {
	c := newConsole("t", 0)
	c.setBufferSize(100, 10)
	shrunk := 0
	c.onShrink = func(n int) { shrunk += n }
	for range 99 {
		c.appendText("x\n") // 99 lines and the empty one after them: at the limit
	}
	c.moveCursor(0, 50)
	c.appendText("y\n")
	if shrunk != 10 || c.cursor.y != 40 || len(c.lines) != 91 {
		t.Fatalf("shrunk %d, cursor line %d, %d lines; want 10, 40, 91", shrunk, c.cursor.y, len(c.lines))
	}
}
