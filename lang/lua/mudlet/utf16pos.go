// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

// Mudlet's buffers hold QStrings, so every column a script sees or gives (selectString's answer,
// selectSection, getSelection, moveCursor, getColumnNumber) counts UTF-16 code units: a character
// beyond the Basic Multilingual Plane (an emoji) is two. The console model counts characters, so
// these convert at the Lua boundary, on the line the column belongs to. Past the end of a line
// one column is one unit either way.

func wide16(r rune) bool { return r > 0xFFFF }

// u16Of is the UTF-16 column of character column x on line y.
func (c *console) u16Of(y, x int) int {
	l := c.line(y)
	if l == nil || x <= 0 {
		return x
	}
	u := 0
	for i := 0; i < x; i++ {
		if i < len(l.cells) && wide16(l.cells[i].r) {
			u += 2
		} else {
			u++
		}
	}
	return u
}

// runeOf is the character column of UTF-16 column u on line y (a column inside a character's
// pair counts as that character's).
func (c *console) runeOf(y, u int) int {
	l := c.line(y)
	if l == nil || u <= 0 {
		return u
	}
	acc := 0
	for i, ch := range l.cells {
		if acc >= u {
			return i
		}
		acc++
		if wide16(ch.r) {
			acc++
		}
		if acc > u {
			return i
		}
	}
	return len(l.cells) + (u - acc)
}
