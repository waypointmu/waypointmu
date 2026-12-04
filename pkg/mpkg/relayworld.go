// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strconv"
	"strings"
)

// An attached world (a world a relay holds, shown here over ext.head) runs its packages and
// scripts in the rendering client (docs/design/25-package-scope-activation.md 5.3). Its local
// activation is keyed by its relay identity, "host:port @relay": the game's address as the relay
// connects to it and the relay's name here. The key is distinct from a direct connection to the
// same game (a world named by the user, or "host:port" without a relay) unless the user links
// them, and it stays the same across the relay's reconnects (a new session id) and this
// computer's restarts.

// RelayWorld is the world key of the game at host:port held by relay. The host is lower-cased
// (DNS names are not case-sensitive); the relay's name is kept as given.
func RelayWorld(host string, port int, relay string) string {
	return strings.ToLower(strings.TrimSpace(host)) + ":" + strconv.Itoa(port) + " @" + strings.TrimSpace(relay)
}

// ParseRelayWorld splits a RelayWorld key; ok is false for any other world name.
func ParseRelayWorld(world string) (host string, port int, relay string, ok bool) {
	addr, relay, found := strings.Cut(world, " @")
	if !found || relay == "" || strings.TrimSpace(relay) != relay || strings.Contains(relay, " @") {
		return "", 0, "", false
	}
	i := strings.LastIndexByte(addr, ':')
	if i <= 0 {
		return "", 0, "", false
	}
	p, err := strconv.Atoi(addr[i+1:])
	if err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != addr[i+1:] {
		return "", 0, "", false
	}
	host = addr[:i]
	if strings.TrimSpace(host) != host || strings.ContainsAny(host, " \t") {
		return "", 0, "", false
	}
	return host, p, relay, true
}

// IsRelayWorld reports whether world is a RelayWorld key.
func IsRelayWorld(world string) bool {
	_, _, _, ok := ParseRelayWorld(world)
	return ok
}

// safeRelayWorld is SafeWorld for a RelayWorld key: "@<relay>+<host>+<port>". Plain world names
// never make '@' or '+' (SafeWorld maps both to '_'), so an attached world's folder can never be a
// directly connected world's, and the separators keep relay and host apart.
func safeRelayWorld(host string, port int, relay string) string {
	return "@" + safePart(relay) + "+" + safePart(host) + "+" + strconv.Itoa(port)
}
