// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
)

// A phone's safe start runs no world's scripts or packages; a desktop's --safe is as it was.
func TestSafePhoneRunsNoScripts(t *testing.T) {
	for variant, want := range map[string]bool{"mobile": true, "": false} {
		e, err := New(Options{DataDir: t.TempDir(), Home: t.TempDir(), Variant: variant, Mode: boot.Mode{Safe: true},
			Emit: gui.EmitFunc(func(string, any) {})})
		if err != nil {
			t.Fatal(err)
		}
		if got := e.scriptsDisabled("a game"); got != want {
			t.Errorf("variant %q: scripts disabled %v", variant, got)
		}
		e.Close()
	}
}
