// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// pkgcmd.go: /package and /mudletrepo typed in an attached world. They act on this computer's
// packages for that world (waypointmu 25 5.3; internal/engine PackageCommand), not on the relay,
// and answer in the world's window (note).

import (
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
)

// IsPackageCommand reports whether a typed line is /package or /mudletrepo.
func IsPackageCommand(text string) bool {
	switch remote.CommandName(text) {
	case "package", "mudletrepo", "pkg":
		return true
	}
	return false
}

// note shows one line in a session's window (never kept, never sent).
func (c *conn) note(rid, text string) {
	_ = c.Deliver([]head.Message{{Class: head.Ephemeral, Session: rid,
		Payload: line.Line{Session: rid, Origin: line.Script, Time: time.Now(), Spans: []line.Span{{Text: text}}}}})
}
