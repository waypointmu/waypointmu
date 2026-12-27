// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"unicode/utf8"
)

// column is one column of a /package table.
type column struct {
	drop int // when the rows do not fit, columns with a higher number go first; 0 is never dropped
	min  int // a column may be shortened to this many characters before one is dropped (0: never)
}

// fitTable lays rows out under indent in at most width characters each: columns are as wide as
// their content, the ones that may be are shortened, then the least important are left out. No row
// is longer than width, so none wraps. Lengths are in characters.
func fitTable(width int, indent string, cols []column, rows [][]string) []string {
	if width <= 0 {
		width = 80
	}
	wide := make([]int, len(cols))
	for _, r := range rows {
		for i, cell := range r {
			wide[i] = max(wide[i], utf8.RuneCountInString(cell))
		}
	}
	shown := make([]bool, len(cols))
	for i := range cols {
		shown[i] = wide[i] > 0
	}
	natural := append([]int(nil), wide...)
	total := func() int {
		n := utf8.RuneCountInString(indent) - 1
		for i := range cols {
			if shown[i] {
				n += wide[i] + 1
			}
		}
		return n
	}
	for {
		copy(wide, natural)
		// shorten the widest of the columns that may be, a character at a time
		for total() > width {
			at := -1
			for i, c := range cols {
				if shown[i] && c.min > 0 && wide[i] > c.min && (at < 0 || wide[i] > wide[at]) {
					at = i
				}
			}
			if at < 0 {
				break
			}
			wide[at]--
		}
		if total() <= width {
			break
		}
		drop := -1
		for i, c := range cols {
			if shown[i] && c.drop > 0 && (drop < 0 || c.drop >= cols[drop].drop) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		shown[drop] = false
	}
	out := make([]string, len(rows))
	for n, r := range rows {
		var b strings.Builder
		b.WriteString(indent)
		first := true
		for i := range cols {
			if !shown[i] {
				continue
			}
			if !first {
				b.WriteByte(' ')
			}
			first = false
			cell := ""
			if i < len(r) {
				cell = clip(r[i], wide[i])
			}
			b.WriteString(cell)
			b.WriteString(strings.Repeat(" ", wide[i]-utf8.RuneCountInString(cell)))
		}
		out[n] = clip(strings.TrimRight(b.String(), " "), width)
	}
	return out
}

// clip shortens s to n characters, ending in "…" when something was cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return string([]rune(s)[:n-1]) + "…"
}

// table says rows in world's window, laid out to the width of the output there.
func (c *Commands) table(world string, cols []column, rows [][]string) {
	width := 0
	if c.m.o.Width != nil {
		width = c.m.o.Width()
	}
	for _, line := range fitTable(width, "%   ", cols, rows) {
		c.say(world, line)
	}
}
