// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import "github.com/waypointmu/gtfparser"

// FrontVar is the TinyFugue variable naming the front end: "tui" in wpmu, "gui" in the WaypointMU
// Client. Stock TinyFugue leaves it unset, so a startup file shared by both clients (~/.wpmurc)
// can guard a block with
//
//	/if (wpmu_front =~ "gui") ... /endif
//
// and stock TinyFugue skips it.
const FrontVar = "wpmu_front"

// Front end names.
const (
	FrontTUI = "tui"
	FrontGUI = "gui"
	// FrontMobile is the phone and tablet apps.
	FrontMobile = "mobile"
)

// SetFront sets %wpmu_front before any startup file loads and keeps it read-only: a /set or
// /unset is undone with a warning the next time the interpreter reports variable changes (TF's
// variable hooks, PollVars). Call it once, right after the interpreter is made. Lua and JS see
// the same value as wpmu.front (lang/lua Options.Front, lang/js Options.Front).
func SetFront(in *gtfparser.Interp, front string) {
	in.SetVar(FrontVar, front)
	in.WatchVar(FrontVar)
	in.PollVars() // the baseline: later polls report a change
	in.OnVarChange(func(name, _, now string) {
		if name != FrontVar || now == front {
			return
		}
		in.SetVar(FrontVar, front)
		if in.Warn != nil {
			in.Warn(FrontVar + " is read-only (" + front + ")")
		}
	})
}
