// SPDX-License-Identifier: GPL-3.0-or-later

package tf

var keycodes = map[string]string{
	"Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D",
	"Insert": "\x1b[2~", "Delete": "\x1b[3~", "Home": "\x1b[H", "End": "\x1b[F",
	"PgUp": "\x1b[5~", "PgDn": "\x1b[6~",
	"F1": "\x1bOP", "F2": "\x1bOQ", "F3": "\x1bOR", "F4": "\x1bOS", "F5": "\x1b[15~",
	"F6": "\x1b[17~", "F7": "\x1b[18~", "F8": "\x1b[19~", "F9": "\x1b[20~", "F10": "\x1b[21~",
	"F11": "\x1b[23~", "F12": "\x1b[24~",
}

// KeyCode is the sequence an xterm-compatible terminal sends for a named key ("" when unknown).
func KeyCode(name string) string { return keycodes[name] }
