// SPDX-License-Identifier: GPL-3.0-or-later

package line

// OpenSequence is where an escape sequence that s leaves unfinished starts (len(s) when none is
// open): a client that shows a partial line early (the game paused part way through it, Mudlet's
// posting timeout) keeps s[OpenSequence(s):] back for the rest of the line, so a sequence the
// pause split is still read whole when the rest arrives, as TBuffer keeps its escape latches.
func OpenSequence(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] != 0x1b {
			continue
		}
		end, open := sequenceEnd(s, i)
		if open {
			return i
		}
		i = end - 1
	}
	return len(s)
}

// sequenceEnd is where the escape sequence at s[i] ends, and whether s ends before it does. It
// follows Decoder.escape's reading.
func sequenceEnd(s string, i int) (int, bool) {
	if i+1 >= len(s) {
		return len(s), true
	}
	switch ch := s[i+1]; ch {
	case '[':
		j := i + 2
		for j < len(s) && (s[j]&0xf0 == 0x20 || s[j]&0xf0 == 0x30) {
			j++
		}
		if j >= len(s) {
			return len(s), j-(i+2) < maxCSI
		}
		if s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1, false
		}
		return j, false
	case ']', 'P', 'X', '^', '_':
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1, false
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return len(s), true
	case '(', ')', '*', '+':
		if i+2 >= len(s) {
			return len(s), true
		}
		if s[i+2] >= 0x30 && s[i+2] <= 0x7e {
			return i + 3, false
		}
		return i + 2, false
	case '7', '8', 'c', '\\':
		return i + 2, false
	}
	return i + 1, false // a stray ESC: the byte after it is text
}
