// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import (
	"slices"
	"strings"
)

// Login and password commands, by their first word. Those that need a name and a password count with two words or
// more after them; those that carry a password alone, with one.
var (
	loginWords    = []string{"connect", "con", "conn", "co", "cd", "cv", "ch", "create", "cre", "cr", "charcreate", "register", "login"}
	passwordWords = []string{"password", "@password", "@newpassword", "@newpass", "@pcreate"}
)

// SecretLine reports whether a line the player typed is a login or password command, which no script's input
// stage may see (the standard's host requirement, document II section 3). extra are first words a game declared:
// a line that starts with one and says more is secret too. A line is also looked at in its parts (new lines and
// Mudlet's ";;" separator).
func SecretLine(text string, extra []string) bool {
	for _, part := range strings.Split(strings.ReplaceAll(text, ";;", "\n"), "\n") {
		f := strings.Fields(part)
		if len(f) < 2 {
			continue
		}
		word := strings.ToLower(f[0])
		if slices.Contains(passwordWords, word) || len(f) > 2 && slices.Contains(loginWords, word) ||
			slices.ContainsFunc(extra, func(x string) bool { return strings.EqualFold(x, word) }) {
			return true
		}
	}
	return false
}
