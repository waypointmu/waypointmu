// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import "testing"

// TestMapEmpty: a profile with no map answers the map getters as Mudlet does, and the map colours
// round-trip.
func TestMapEmpty(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		r, g, b, a = getMapBackgroundColor()
		ok = setMapBackgroundColor(1, 2, 3)
		r2, g2, b2, a2 = getMapBackgroundColor()
		bad, badmsg = setMapRoomExitsColor(1, 300, 3)
		er = getMapRoomExitsColor()
		room, roommsg = getPlayerRoom()
		n = 0
		for _ in pairs(getRooms()) do n = n + 1 end
		short = getMapInfo().Short
		prio, priomsg = getModulePriority("nope")`)
	for expr, want := range map[string]string{"r": "0", "a": "255", "ok": "true", "r2": "1", "b2": "3", "a2": "255",
		"bad": "nil", "badmsg": "green value 300 needs to be between 0-255", "er": "192", "room": "nil",
		"roommsg": "you haven't opened a map yet", "n": "0", "short": "true", "prio": "nil",
		"priomsg": "module doesn't exist"} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
}
