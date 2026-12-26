// SPDX-License-Identifier: GPL-3.0-or-later

package keys

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// FromTerminal names the chord of one key as a terminal sends it, when the sequence says which
// key it was. ok is false for anything else (a paste, an unknown sequence). A terminal cannot
// report every chord: Ctrl+i is Tab, Ctrl+m is Enter, Shift is lost on characters, and the number
// pad is told apart only by a terminal in application keypad mode.
func FromTerminal(seq string) (string, bool) {
	switch seq {
	case "":
		return "", false
	case "\t":
		return "Tab", true
	case "\x1b[Z":
		return "Shift+Tab", true
	case "\r", "\n":
		return "Enter", true
	case "\x1b":
		return "Esc", true
	case "\x7f", "\b":
		return "Backspace", true
	case " ":
		return "Space", true
	case "\x00":
		return "Ctrl+Space", true
	}
	if len(seq) == 1 && seq[0] >= 1 && seq[0] <= 26 {
		return "Ctrl+" + string(rune('a'+seq[0]-1)), true
	}
	if r, n := utf8.DecodeRuneInString(seq); n == len(seq) && r > ' ' && r != utf8.RuneError {
		c, err := Canonical(seq)
		if r == '+' || err != nil {
			return "", false
		}
		return c, true
	}
	if seq[0] != 0x1b || len(seq) < 2 {
		return "", false
	}
	if rest := seq[1:]; rest != "[" && rest != "O" && utf8.RuneCountInString(rest) == 1 { // Alt+key
		c, ok := FromTerminal(rest)
		if !ok || strings.HasPrefix(c, "Ctrl+") || c == "Esc" {
			return "", false
		}
		return "Alt+" + c, true
	}
	if len(seq) == 3 && seq[1] == 'O' {
		if k, ok := keypadSS3[seq[2]]; ok {
			return k, true
		}
	}
	if seq[1] != '[' && seq[1] != 'O' {
		return "", false
	}
	body, final := seq[2:len(seq)-1], seq[len(seq)-1]
	num, mod := body, ""
	if i := strings.IndexByte(body, ';'); i >= 0 {
		num, mod = body[:i], body[i+1:]
	}
	var key string
	if final == '~' {
		key = tildeKeys[num]
	} else if num == "" || num == "1" {
		key = finalKeys[final]
	}
	if key == "" {
		return "", false
	}
	if mod != "" {
		m, err := strconv.Atoi(mod)
		if err != nil || m < 2 || m > 16 {
			return "", false
		}
		m-- // bits: Shift 1, Alt 2, Ctrl 4, Meta 8
		for _, b := range []struct {
			bit  int
			name string
		}{{1, "Shift"}, {2, "Alt"}, {4, "Ctrl"}, {8, "Meta"}} {
			if m&b.bit != 0 {
				key = b.name + "+" + key
			}
		}
	}
	c, err := Canonical(key)
	return c, err == nil
}

var finalKeys = map[byte]string{'A': "Up", 'B': "Down", 'C': "Right", 'D': "Left", 'H': "Home", 'F': "End",
	'P': "F1", 'Q': "F2", 'R': "F3", 'S': "F4"}

var tildeKeys = map[string]string{"1": "Home", "2": "Insert", "3": "Delete", "4": "End", "5": "PageUp", "6": "PageDown",
	"7": "Home", "8": "End", "11": "F1", "12": "F2", "13": "F3", "14": "F4", "15": "F5", "17": "F6", "18": "F7",
	"19": "F8", "20": "F9", "21": "F10", "23": "F11", "24": "F12"}

// keypadSS3 is what the number pad sends in application keypad mode.
var keypadSS3 = map[byte]string{'p': "Num0", 'q': "Num1", 'r': "Num2", 's': "Num3", 't': "Num4", 'u': "Num5",
	'v': "Num6", 'w': "Num7", 'x': "Num8", 'y': "Num9", 'j': "NumMultiply", 'k': "NumAdd", 'm': "NumSubtract",
	'n': "NumDecimal", 'o': "NumDivide", 'M': "NumEnter", 'X': "NumEqual"}

// TFTakes reports whether a TinyFugue binding does something with its key, so that the key stays
// TinyFugue's. It does not for a stock binding that only calls a /key_<name> nobody has defined
// (TinyFugue then just says the key is undefined): body and invisible are the bound macro's, and
// defined says whether a macro of a name exists.
func TFTakes(body string, invisible bool, defined func(name string) bool) bool {
	name, ok := strings.CutPrefix(strings.TrimSpace(body), "/")
	return !ok || !invisible || !strings.HasPrefix(name, "key_") || defined(name)
}
