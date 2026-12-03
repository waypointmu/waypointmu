// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"
	"testing"
)

// %wpmu_front names the front end before any startup file runs, a guarded block sees it, and a
// /set or /unset is undone at the next variable check.
func TestFrontVarIsSetAndReadOnly(t *testing.T) {
	in := newInterp(t)
	var warned []string
	in.Warn = func(s string) { warned = append(warned, s) }
	SetFront(in, FrontGUI)
	in.Exec(`/if (wpmu_front =~ "gui") /set seen_gui=1%; /endif`)
	if in.Var("seen_gui") != "1" {
		t.Fatalf("guarded block skipped (wpmu_front=%q)", in.Var(FrontVar))
	}
	in.Exec("/set wpmu_front=tui")
	in.PollVars()
	if in.Var(FrontVar) != FrontGUI {
		t.Fatalf("wpmu_front=%q after /set", in.Var(FrontVar))
	}
	in.Exec("/unset wpmu_front")
	in.PollVars()
	if in.Var(FrontVar) != FrontGUI || len(warned) == 0 || !strings.Contains(warned[0], "read-only") {
		t.Fatalf("wpmu_front=%q warned=%v", in.Var(FrontVar), warned)
	}
}

// Stock TinyFugue (no SetFront) skips the guarded block.
func TestFrontVarUnsetSkipsBlock(t *testing.T) {
	in := newInterp(t)
	in.Exec(`/if (wpmu_front =~ "gui") /set seen_gui=1%; /endif`)
	if in.Var("seen_gui") != "" {
		t.Fatal("block ran without wpmu_front")
	}
}
