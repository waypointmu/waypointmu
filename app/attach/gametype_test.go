// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
)

func TestSavedGameType(t *testing.T) {
	worlds := []config.World{
		{ID: "a", Host: "mud.example", Port: 4201},
		{ID: "b", Host: "Mud.Example", Port: 4201, GameType: "pennmush"},
		{ID: "c", Host: "other.example", Port: 4201, GameType: "cobramush"},
	}
	for _, tc := range []struct {
		id, host string
		port     int
		want     string
	}{
		{"c", "mud.example", 4201, "cobramush"}, // the linked world first
		{"a", "mud.example", 4201, "pennmush"},  // it says nothing: the one at the address
		{"", "mud.example", 4201, "pennmush"},
		{"", "mud.example", 1, ""},
		{"", "", 0, ""},
	} {
		if got := SavedGameType(worlds, tc.id, tc.host, tc.port); got != tc.want {
			t.Errorf("%+v: %q", tc, got)
		}
	}
}
