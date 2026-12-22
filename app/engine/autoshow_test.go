// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// stdWidgets installs a stand-in package for each built-in widget (the real ones sit in a reserved
// namespace a test cannot sign for) and points the widget at it, keeping its rules.
func stdWidgets(t *testing.T, e *Engine, r *recorder, ids ...string) {
	t.Helper()
	for _, id := range ids {
		installAttached(t, e, r, "elsewhere", "me/"+id)
		l, err := e.UserWidgetList("")
		if err != nil {
			t.Fatal(err)
		}
		d := ownWidget(l, id).Def
		d.Package = "me/" + id
		if err := e.UserWidgetSave(d, id); err != nil {
			t.Fatal(err)
		}
	}
}

func pkgRunning(e *Engine, world, id string) (run bool) {
	_ = e.Do(func() { run = e.pkgManager().PackageRunning(world, id) })
	return
}

// The owner's case: a CobraMUSH game reached through a relay (a tab "@home/s1", key "host:port @home")
// sends Room.Info and a page line. Room & Inventory and Chat appear by themselves, with the Manager
// saying why, in both names of the world, without anyone turning them on; Vitals and Map stay held
// back in a MUSH. An explicit Off wins from then on, also across a reconnect.
func TestAttachedRuleMatchShowsWidgets(t *testing.T) {
	e, r := newEngine(t)
	// the packages are installed (in another world): nothing is on in the relay world
	stdWidgets(t, e, r, "chat", "room", "vitals", "map")
	run := attachWorld(t, e, "cobramush")
	for _, w := range []string{attTab, attKeyT} {
		if st := attWidget(t, e, w, "room"); st.Enabled || st.Missing != "" {
			t.Fatalf("%s before: %+v", w, st.Status)
		}
	}
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Char.Vitals", Data: []byte(`{}`)}, true)
		run.Line(attKeyT, line.Line{Session: "s1", Spans: []line.Span{{Text: "Bob pages: hello"}}}, true)
	})
	for _, w := range []string{attTab, attKeyT} {
		room := attWidget(t, e, w, "room")
		if !room.Enabled || !room.Auto || room.Source != "rule" || !room.Loaded || !strings.HasPrefix(room.Label, "On: matched rule ") {
			t.Fatalf("%s room: %+v", w, room.Status)
		}
		if chat := attWidget(t, e, w, "chat"); !chat.Enabled || chat.Source != "rule" || !chat.Loaded {
			t.Fatalf("%s chat: %+v", w, chat.Status)
		}
		for _, id := range []string{"vitals", "map"} {
			if st := attWidget(t, e, w, id); st.Enabled || pkgRunning(e, attKeyT, st.Package) {
				t.Fatalf("%s %s on a MUSH: %+v", w, id, st.Status)
			}
		}
	}
	if !pkgRunning(e, attKeyT, "me/room") {
		t.Fatal("the room package does not run")
	}
	if len(r.named("widgets-changed")) == 0 {
		t.Fatal("no widgets-changed event reached the open windows")
	}
	// the player turns Chat off here: it stays off, however much the game says
	if _, err := e.UserWidgetSwitch(attTab, "chat", false, false); err != nil {
		t.Fatal(err)
	}
	_ = e.Do(func() { run.Line(attKeyT, line.Line{Session: "s1", Spans: []line.Span{{Text: "Bob pages: again"}}}, true) })
	if st := attWidget(t, e, attTab, "chat"); st.Enabled || st.Source != "off" || st.Label != "Off: you turned it off" || pkgRunning(e, attKeyT, "me/chat") {
		t.Fatalf("chat after off: %+v", st.Status)
	}
	// the relay session ends and a new one (a new tab) opens: Room & Inventory is still on, Chat still off
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateEnded, GameType: "cobramush"})
		run.Session(attKeyT, proto.SessionInfo{ID: "s2", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected, GameType: "cobramush", GameTypeSource: "banner", WorldID: "w-42"})
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":2}`)}, true)
	})
	if st := attWidget(t, e, attKeyT, "room"); !st.Enabled || !st.Loaded {
		t.Fatalf("room after reconnect: %+v", st.Status)
	}
	if st := attWidget(t, e, attKeyT, "chat"); st.Enabled {
		t.Fatalf("chat after reconnect: %+v", st.Status)
	}
}

// A game that is not a MUSH shows the Map and Vitals from the same messages; a MUSH-type game
// sending only Char.Items does show Room & Inventory (replayed messages count too).
func TestAttachedOtherGameShowsMapAndVitals(t *testing.T) {
	e, r := newEngine(t)
	stdWidgets(t, e, r, "vitals", "map")
	run := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, false) // replayed
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Char.Vitals", Data: []byte(`{}`)}, true)
	})
	for _, id := range []string{"map", "vitals"} {
		if st := attWidget(t, e, attTab, id); !st.Enabled || st.Source != "rule" || !st.Loaded {
			t.Fatalf("%s: %+v", id, st.Status)
		}
	}
}
