// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import "testing"

func TestTypingKeys(t *testing.T) {
	for _, c := range [][2]int{{'A', 0}, {'A', ModShift}, {' ', 0}, {'7', 0}} {
		if !typingKey(c[0], c[1]) {
			t.Error("not a typing key", c)
		}
	}
	for _, c := range [][2]int{{'K', ModControl}, {'7', ModKeypad}, {0x01000030, 0}, {'x', ModAlt}} {
		if typingKey(c[0], c[1]) {
			t.Error("a typing key", c)
		}
	}
}
