// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/world"
)

type fakeWorldSettings map[string]string

func (f fakeWorldSettings) Setting(_, name string) (string, bool) {
	v, ok := f[name]
	return v, ok
}
func (f fakeWorldSettings) SetSetting(_, _, _ string) error { return nil }
func (f fakeWorldSettings) UnsetSetting(_, _ string) error  { return nil }
func (f fakeWorldSettings) SettingNames(string) []string    { return nil }

// L5: reducedMotion is false by default and true for the player's on-like values.
func TestReducedMotionSetting(t *testing.T) {
	var none world.ScriptSettings
	if reducedMotionSetting(none, "w") {
		t.Fatal("no settings store: reduced motion on")
	}
	if reducedMotionSetting(fakeWorldSettings{}, "w") {
		t.Fatal("unset: reduced motion on (default is false)")
	}
	for v, want := range map[string]bool{"on": true, " Yes ": true, "1": true, "TRUE": true, "off": false, "0": false, "maybe": false} {
		if got := reducedMotionSetting(fakeWorldSettings{"reducedMotion": v}, "w"); got != want {
			t.Fatalf("%q: got %v want %v", v, got, want)
		}
	}
}
