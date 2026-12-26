// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// A game's package offers are recognised in a world that does not run Mudlet mode.
func TestGameOfferWithoutMudletMode(t *testing.T) {
	s := newScreenEngine(t, false)
	g := newFakeGame(t)
	info, err := s.e.Connect(WorldSpec{ID: "off", Name: "offers", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("game|Welcome") })
	_ = s.e.Do(func() {
		_, err = s.e.gm.Feed(info.ID, []byte(`Client.Package [{"client":"WaypointMU","version":"1","url":"https://mud.example/ui.mudcpk"}]`))
		if err == nil {
			_, err = s.e.gm.Feed(info.ID, []byte(`Client.GUI {"version":"2","url":"https://mud.example/ui.mpackage"}`))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "both offers", func() bool {
		return strings.Contains(s.r.dump(), "offers a WaypointMU package") && strings.Contains(s.r.dump(), "https://mud.example/ui.mpackage")
	})
}
