// SPDX-License-Identifier: GPL-3.0-or-later

package ttype

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// The squatter_caps settings: what a host tells the game in TTYPE and MTTS
// (docs/design/05-forwarding.md, "Telnet: a ceiling at connect").
const (
	CapsCeiling = "ceiling" // the most any display may need (the default for a host)
	CapsHost    = "host"    // the host's own terminal, as a plain client
	CapsGUI     = "gui"     // what the GUI needs: as ceiling
	CapsTUI     = "tui"     // a conservative terminal: 256 colours, UTF-8, no truecolor
)

// ParseCaps reads a squatter_caps value ("" and unknown values are the ceiling).
func ParseCaps(s string) string {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case CapsHost, CapsGUI, CapsTUI:
		return v
	}
	return CapsCeiling
}

// Ceiling is the terminal a host advertises for its displays: TTYPE and MTTS are answered once,
// when the game asks, so a host announces the most any display may need and each display
// down-converts the same line for itself. host is what the host's own terminal would say;
// headless means it has none (CapsHost then falls back to CapsTUI). Mouse reporting is never
// claimed: a game's mouse sequences cannot be down-converted for a display without one. The
// client name, version, size, charset and TLS are kept.
func Ceiling(setting string, host telnet.EnvInfo, headless bool) telnet.EnvInfo {
	e := host
	switch ParseCaps(setting) {
	case CapsHost:
		if !headless {
			return e
		}
		fallthrough
	case CapsTUI:
		e.TermName, e.Color256, e.TrueColor = "xterm-256color", true, false
	default: // ceiling, gui
		e.TermName, e.Color256, e.TrueColor = "xterm-256color", true, true
	}
	e.UTF8 = e.UTF8 || e.Charset == "" || strings.EqualFold(e.Charset, "UTF-8")
	return e
}
