// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

func TestShippedCoveredByBareLibraryName(t *testing.T) {
	have := []LibItem{{ID: "layout-core", Kind: mpkg.KindLib}, {ID: "c/waypointmu/waypoint-chat", Kind: mpkg.KindStd}, {ID: "waypoint-art-kit", Kind: mpkg.KindStd}}
	for id, want := range map[string]bool{
		"c/waypointmu/layout-core":       true,  // an earlier-format library of that name is the same thing
		"c/waypointmu/waypoint-chat":     true,  // its own id
		"C/WaypointMU/Waypoint-Chat":     true,  // case does not matter
		"c/waypointmu/waypoint-art-kit":  false, // a bare name only covers a library, not a package
		"c/waypointmu/waypoint-quickbar": false,
	} {
		if got := shippedCovered(have, id); got != want {
			t.Errorf("%s: covered %v, want %v", id, got, want)
		}
	}
}
