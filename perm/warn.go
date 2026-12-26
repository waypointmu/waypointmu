// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "strings"

// Screen permissions and who may hold them (docs/design 38, ui surfaces): what a package puts on
// the player's screen is the player's to allow. A package that only changes its OWN windows (and
// those of packages in its namespace) needs ui:overlay and gets no warning; reaching the shell,
// the text area or another namespace's window is named in the permission, asked, and, for a
// package that is not the client's own, carries a warning.

// WarnLevel is how strongly a prompt and the Package Manager warn about a screen permission.
type WarnLevel int

// Warning levels.
const (
	WarnNone   WarnLevel = iota // official packages, own windows, anything off the screen
	WarnNormal                  // a named target: this package is not from WaypointMU
	WarnHard                    // the blank form: ANY target of its kind
)

// IsScreenCap reports whether c is one of the permissions that reach outside a package's own
// windows: a shell slot, the row above the input line, the text area, another namespace's window.
func IsScreenCap(c Capability) bool {
	s := string(c)
	return s == string(UISlot) || s == string(UIBar) || s == string(UIOverlayCover) || s == string(UIOverlayOther) ||
		strings.HasPrefix(s, "ui:slot:") || strings.HasPrefix(s, "ui:bar:") || strings.HasPrefix(s, "ui:overlay.other:")
}

// neverPushed lists what a package a game delivered never holds: covering the text, and windows
// of other namespaces.
func neverPushed(c Capability) bool {
	s := string(c)
	return s == string(UIOverlayCover) || s == string(UIOverlayOther) || strings.HasPrefix(s, "ui:overlay.other:")
}

// officialScreenExempt reports the one thing the client's own packages skip the prompt for: the
// plain shell slots (ui:slot, ui:bar, blank or named). Never ui:overlay.cover or ui:overlay.other.
func officialScreenExempt(p Principal, c Capability) bool {
	if !p.Official || (p.Kind != WorldPkg && p.Kind != Extension) {
		return false
	}
	s := string(c)
	return s == string(UISlot) || s == string(UIBar) || strings.HasPrefix(s, "ui:slot:") || strings.HasPrefix(s, "ui:bar:")
}

// Namespace is the publisher of a package id <kind>/<owner>/<package>: its first two parts ("mu/typhon" for
// "mu/typhon/nexus-ui"). Anything else is returned whole, so it is nobody's publisher but its own.
func Namespace(id string) string {
	if p := strings.Split(id, "/"); len(p) >= 3 {
		return p[0] + "/" + p[1]
	}
	return id
}

// Warning is the warning a prompt shows for p asking for c, and how strong it is. The client's own
// packages are never warned; nor is anything that is not a screen permission.
func Warning(p Principal, c Capability) (WarnLevel, string) {
	if p.Official || !IsScreenCap(c) {
		return WarnNone, ""
	}
	const pre = "This package is not from WaypointMU. "
	const post = " Only allow it if you trust it."
	s := string(c)
	switch {
	case s == string(UISlot) || s == string(UIBar):
		return WarnHard, pre + "It asks to put things on ANY part of your screen: the input area, the status bar, the top bar and the corners of the game, now and later, without asking again. Only allow it if you completely trust it. Safer: ask its author to name the exact places it needs."
	case s == string(UIOverlayOther):
		return WarnHard, pre + "It asks to draw over ANY window of ANY other package, now and later, without asking again. Only allow it if you completely trust it. Safer: ask its author to name the exact windows it needs."
	case s == string(UIOverlayCover):
		return WarnNormal, pre + "It will be able to draw over your game text." + post
	case strings.HasPrefix(s, "ui:slot:"), strings.HasPrefix(s, "ui:bar:"):
		return WarnNormal, pre + "It will be able to put things on your screen (" + s[strings.LastIndex(s, ":")+1:] + ")." + post
	case strings.HasPrefix(s, "ui:overlay.other:"):
		return WarnNormal, pre + "It will be able to draw over another package's window (" + strings.TrimPrefix(s, "ui:overlay.other:") + ")." + post
	}
	return WarnNone, ""
}
