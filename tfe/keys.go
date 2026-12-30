// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Key sequence notation ("^X" and the bytes a terminal sends), carried over from gtfparser v0.2.

package tfe

import (
	"strconv"
	"strings"
)

// PrintToAscii converts a key sequence as written in /bind and /def -b ("^X"
// control notation, "\033", "\0x1b" and "\27" character codes) to the bytes the
// terminal sends. "^@" and "\0" would be NUL; as in tf they map to 0x80.
func PrintToAscii(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '^':
			i++
			if i >= len(s) {
				b.WriteByte('^')
				break
			}
			b.WriteByte(mapKeyChar(ctrlChar(s[i])))
			i++
		case c == '\\':
			i++
			if i >= len(s) {
				break
			}
			if s[i] >= '0' && s[i] <= '9' {
				n, used := strToChr(s[i:])
				i += used
				b.WriteByte(mapKeyChar(n))
			} else { // a backslash only quotes the next character
				b.WriteByte(s[i])
				i++
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// ctrlChar is CTRL(c): '?' is DEL, otherwise the character's low five bits.
func ctrlChar(c byte) byte {
	if c == '?' {
		return 0x7f
	}
	return c & 0x1f
}

func mapKeyChar(c byte) byte {
	if c == 0 {
		return 0x80
	}
	return c
}

// strToChr reads a character code: "0x1b" hex, a leading 0 octal, else decimal.
func strToChr(s string) (byte, int) {
	base, i := 10, 0
	switch {
	case strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X"):
		base, i = 16, 2
	case len(s) > 1 && s[0] == '0':
		base, i = 8, 1
	}
	n := 0
	start := i
	for i < len(s) {
		d := -1
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		}
		if d < 0 || d >= base {
			break
		}
		n = n*base + d
		i++
	}
	if i == start && base != 8 {
		return 0, 0
	}
	if i == start {
		i = 1
	}
	return byte(n), i
}

// AsciiToPrint is the inverse of PrintToAscii: control characters become "^X".
func AsciiToPrint(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '^' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c >= 0x20 && c < 0x7f:
			b.WriteByte(c)
		case c < 0x20:
			b.WriteByte('^')
			b.WriteByte(c + 0x40)
		case c == 0x7f:
			b.WriteString("^?")
		default:
			b.WriteString("\\0x" + strconv.FormatInt(int64(c), 16))
		}
	}
	return b.String()
}
