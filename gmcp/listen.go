// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"slices"
	"strings"
)

// Listening for messages by name (GMCP+ 2.3.3 and 3.3.3). A listened name is a message name, or a
// prefix ending in ".*" for the names under it. Names match without regard to case.

// anyName is the pattern of every message a package could listen for; no <listen> declares it.
const anyName = "*"

// notListened are the namespaces no package may listen under.
var notListened = []string{"Core", "Char.Login", "GNext"}

// foldCovers is Covers without regard to case.
func foldCovers(prefix, pkg string) bool {
	return Covers(strings.ToLower(prefix), strings.ToLower(pkg))
}

// NeverListened reports whether a message is one no package hears.
func NeverListened(name string) bool {
	return slices.ContainsFunc(notListened, func(r string) bool { return foldCovers(r, name) })
}

// ValidListen reports whether name may be listened for.
func ValidListen(name string) bool {
	base := strings.TrimSuffix(name, ".*")
	if !validName(base) || NeverListened(base) {
		return false
	}
	return !strings.ContainsFunc(base, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}

// Matches reports whether a message is one the listened name pattern asks for. The pattern "*"
// is every message a package could listen for.
func Matches(pattern, name string) bool {
	if NeverListened(name) {
		return false
	}
	if pattern == anyName {
		return true
	}
	base, wild := strings.CutSuffix(pattern, ".*")
	if wild {
		return foldCovers(base, name) && !strings.EqualFold(base, name)
	}
	return strings.EqualFold(pattern, name)
}

// Listened reports whether what name asks for is wholly within what a <listen> list declares.
func Listened(declared []string, name string) bool {
	if !ValidListen(name) {
		return false
	}
	base, wild := strings.CutSuffix(name, ".*")
	return slices.ContainsFunc(declared, func(d string) bool {
		if !ValidListen(d) {
			return false
		}
		if db, prefix := strings.CutSuffix(d, ".*"); prefix && wild {
			return foldCovers(db, base)
		}
		return !wild && Matches(d, name)
	})
}

// ListenEntry is the Core.Supports entry that asks a game for a listened name: the name, or the
// prefix without its ".*".
func ListenEntry(name string) string { return strings.TrimSuffix(name, ".*") + " 1" }

// EventName reports whether a message is named as an event: <Namespace>.Event.<Name> (GMCP+ 2.3.3).
func EventName(name string) bool {
	p := strings.Split(name, ".")
	return len(p) >= 3 && slices.ContainsFunc(p[1:len(p)-1], func(s string) bool { return strings.EqualFold(s, "Event") })
}
