// SPDX-License-Identifier: GPL-3.0-or-later

package ledger

import (
	"os"
	"path/filepath"
)

// lastRunField is the program version a front end last ran, in its own section (tui.lastRun,
// gui.lastRun), so that each of them sees its own change. Older clients keep it when they write.
const lastRunField = "lastRun"

// LastRun is the version of the front end (TUI or GUI) that ran last: "" when none is recorded,
// which with UsedBefore means 0.4.x or earlier. Read it before SetLastRun.
func (l *Ledger) LastRun(front string) string { return l.String(front, lastRunField) }

// SetLastRun records that version of front runs; nothing is written when it is recorded already.
func (l *Ledger) SetLastRun(front, version string) error {
	if l.LastRun(front) == version {
		return nil
	}
	return l.Set(front, []string{lastRunField}, version)
}

// UsedBefore reports whether a client has run with this data folder. Ask at start, before
// anything writes there. What an installer leaves (packages) does not count.
func UsedBefore(dir string) bool {
	for _, name := range []string{FileName, "client.json", "worlds.tf", ".default-worlds", "diagnostics", "logs", "buffer", "history"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}
