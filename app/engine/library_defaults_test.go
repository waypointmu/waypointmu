// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// A widget that is on only because a game-type rule matched is recorded as on, with the reason, and
// its Package Manager row no longer says "not active"; a widget nothing switched on stays as it was.
func TestLibraryRecordsWhyAWidgetIsOn(t *testing.T) {
	e, r := newEngine(t)
	stdWidgets(t, e, r, "room", "vitals")
	run := attachWorld(t, e, "cobramush")
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
	})
	var room, vitals *LibItem
	items := e.Library([]string{attTab})
	for i := range items {
		switch items[i].ID {
		case "dev/me/room":
			room = &items[i]
		case "dev/me/vitals":
			vitals = &items[i]
		}
	}
	if room == nil || vitals == nil {
		t.Fatalf("rows missing: %v", len(items))
	}
	if room.Default == nil || !room.Default.On || room.Default.Text != "On by a game type rule" || len(room.Default.Worlds) == 0 {
		t.Fatalf("room default: %+v", room.Default)
	}
	if w := room.Default.Worlds[0]; !w.On || w.Source != "gametype" || !strings.HasPrefix(w.Text, "on (game type rule: ") {
		t.Fatalf("room world: %+v", w)
	}
	if room.Where == "not active" || strings.Contains(room.StateText, "not active") || len(room.WidgetOn) == 0 {
		t.Fatalf("room row: where %q state %q on %v", room.Where, room.StateText, room.WidgetOn)
	}
	if vitals.Default != nil && vitals.Default.On {
		t.Fatalf("a held-back widget is not on: %+v", vitals.Default)
	}
}
