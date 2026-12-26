// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/devtools"
	"testing"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/widgetset"
)

const (
	attKeyT = "trek.example:4201 @home"
	attTab  = "@home/s1"
)

func attachWorld(t *testing.T, e *Engine, gameType string) *AttachedRunner {
	t.Helper()
	r := e.AttachedRunner("home", func(rid string) string { return "@home/" + rid })
	_ = e.Do(func() {
		r.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201,
			State: proto.StateConnected, GameType: gameType, GameTypeSource: "banner", WorldID: "w-42"})
	})
	return r
}

func attWidget(t *testing.T, e *Engine, world, id string) UserWidget {
	t.Helper()
	l, err := e.UserWidgetList(world)
	if err != nil {
		t.Fatal(err)
	}
	return ownWidget(l, id)
}

// A world the relay says is CobraMUSH holds the Map and Vitals back although it sends Room.Info;
// the Widget Manager asks by tab and by world key and gets the same answer.
func TestAttachedMushHoldsMapBack(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map", "vitals")
	r := attachWorld(t, e, "cobramush")
	_ = e.Do(func() {
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Char.Vitals", Data: []byte(`{}`)}, true)
	})
	for _, w := range []string{attTab, attKeyT} {
		for _, id := range []string{"map", "vitals"} {
			if st := attWidget(t, e, w, id); matched(st) || st.Held == "" {
				t.Errorf("%s %s on a MUSH: %+v", w, id, st.Status)
			}
		}
	}
}

// matched says a rule showed the widget (a package widget comes up by itself) or suggested it.
func matched(st UserWidget) bool { return st.Auto || st.Suggested }

// A game of another family that sends Room.Info is offered the Map; a game whose type is unknown
// is not offered the restricted widgets yet.
func TestAttachedOtherGameSuggestsMap(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map")
	r := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
	})
	if st := attWidget(t, e, attTab, "map"); !matched(st) {
		t.Fatalf("circlemud: %+v", st.Status)
	}
	if st := attWidget(t, e, attKeyT, "map"); !matched(st) {
		t.Fatalf("by key: %+v", st.Status)
	}
	e2, rec2 := newEngine(t)
	stdWidgets(t, e2, rec2, "map")
	r2 := attachWorld(t, e2, "")
	_ = e2.Do(func() {
		r2.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1}`)}, true)
	})
	if st := attWidget(t, e2, attTab, "map"); matched(st) {
		t.Fatalf("unresolved type: %+v", st.Status)
	}
}

// Game rules and exact-world rules match an attached world; so do text rules on its live lines.
func TestAttachedRules(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map", "chat")
	r := attachWorld(t, e, "cobramush")
	// the saved definition carries one expression tree: "suggest when" is the given condition, no "never" list
	save := func(id string, kind, value string) {
		d := attWidget(t, e, attTab, id).Def
		d.When = &widgetset.Node{Kind: kind, Values: []string{value}}
		d.Never = nil
		d.Rules, d.Suggest, d.NotIn, d.Families = nil, nil, nil, nil
		if err := e.UserWidgetSave(d, id); err != nil {
			t.Fatal(err)
		}
	}
	save("map", widgetset.RuleGame, "cobramush")
	if st := attWidget(t, e, attTab, "map"); !matched(st) {
		t.Fatalf("game rule: %+v", st.Status)
	}
	save("map", widgetset.RuleGame, "circlemud")
	if st := attWidget(t, e, attTab, "map"); matched(st) {
		t.Fatalf("wrong game: %+v", st.Status)
	}
	save("map", widgetset.RuleWorld, "w-42")
	if st := attWidget(t, e, attTab, "map"); !matched(st) {
		t.Fatalf("exact world: %+v", st.Status)
	}
	save("chat", widgetset.RuleText, "viewscreen")
	if st := attWidget(t, e, attTab, "chat"); matched(st) {
		t.Fatalf("before the text: %+v", st.Status)
	}
	_ = e.Do(func() {
		r.Line(attKeyT, line.Line{Session: "s1", Spans: []line.Span{{Text: "You see a viewscreen."}}}, true)
	})
	if st := attWidget(t, e, attTab, "chat"); !matched(st) {
		t.Fatalf("text rule: %+v", st.Status)
	}
}

// The saved world of the relay world's address gives the TinyFugue type.
func TestAttachedSavedWorldTFType(t *testing.T) {
	e, _ := newEngine(t)
	e.o.Worlds = func() []gtfparser.WorldInfo {
		return []gtfparser.WorldInfo{{Name: "trek", Type: "tiny.muck", Host: "trek.example", Port: "4201", ID: "saved1"}}
	}
	attachWorld(t, e, "cobramush")
	var g widgetset.GameInfo
	_ = e.Do(func() { g = widgetHost{e}.Game(attTab) })
	if g.TFType != "tiny.muck" || g.WorldID != "saved1" || g.Type != "cobramush" || g.Family != "mush" || !g.Known {
		t.Fatalf("%+v", g)
	}
}

// What this client sees of a relay world reaches the Network panel under the tab, labelled with the
// relay: the session state, lines, GMCP (a password is hidden) and MSDP.
func TestAttachedDevToolsNetwork(t *testing.T) {
	e, _ := newEngine(t)
	var got []devtools.Frame
	var mu sync.Mutex
	detach := e.DevTools().Attach(func(m devtools.Msg) {
		if m.Net != nil {
			mu.Lock()
			got = append(got, *m.Net)
			mu.Unlock()
		}
	})
	defer detach()
	r := attachWorld(t, e, "circlemud")
	_ = e.Do(func() {
		r.Line(attKeyT, line.Line{Session: "s1", Spans: []line.Span{{Text: "You see a viewscreen."}}}, true)
		r.Line(attKeyT, line.Line{Session: "s1", Spans: []line.Span{{Text: "old"}}}, false) // a replay is not traffic
		r.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1,"password":"x"}`)}, true)
		r.Data(attKeyT, proto.MsdpMsg{T: "msdp", Vars: map[string]any{"HEALTH": "10"}}, true)
	})
	mu.Lock()
	defer mu.Unlock()
	var kinds []string
	for _, f := range got {
		if f.Session != attTab || f.Via != "home" || f.Dir != "in" {
			t.Errorf("frame %+v", f)
		}
		kinds = append(kinds, f.Kind+"/"+f.Proto+"/"+f.Name)
		if f.Proto == "gmcp" && (!f.Redacted || strings.Contains(string(f.Raw), `"x"`)) {
			t.Errorf("password shown: %+v %s", f, f.Raw)
		}
	}
	want := []string{"note//", "text//", "sb/gmcp/Room.Info", "sb/msdp/"}
	if strings.Join(kinds, " ") != strings.Join(want, " ") {
		t.Fatalf("frames %v want %v", kinds, want)
	}
}

// A flood is capped, and the gap is said.
func TestRelayTapCapsVolume(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	h.SetRecording(true)
	tap := h.Relay("@home/s1", "home")
	for i := 0; i < 1000; i++ {
		tap.Line("x", false)
	}
	if n := len(h.Frames("@home/s1")); n != 300 {
		t.Fatalf("%d frames kept", n)
	}
}

func defaultOn(t *testing.T, e *Engine, id string) {
	t.Helper()
	_ = e.Do(func() {
		if err := e.pkgManager().SetPackageDefault(id, true); err != nil {
			t.Fatal(err)
		}
	})
}

// A widget that is on only by default is held back in a game its "never" rule excludes (shown, not
// started); the player's own on or off wins; an unknown game type changes nothing. Relay-attached and
// direct worlds alike.
func TestDefaultOnMapHeldInMush(t *testing.T) {
	e, rec := newEngine(t)
	stdWidgets(t, e, rec, "map", "room")
	defaultOn(t, e, "dev/me/map")
	defaultOn(t, e, "dev/me/room")
	r := attachWorld(t, e, "cobramush")
	e.userWidgetsReconcile(attKeyT)
	for _, w := range []string{attTab, attKeyT} {
		m := attWidget(t, e, w, "map")
		if m.Enabled || m.Source != "held" || m.Held == "" || !strings.HasPrefix(m.Label, "Off: held back, it suits other kinds of game (") ||
			!strings.Contains(m.Label, "turn it on here") {
			t.Fatalf("%s map: %+v", w, m.Status)
		}
		// a package with no "never" rule is untouched
		if room := attWidget(t, e, w, "room"); !room.Enabled || room.Source != "default" {
			t.Fatalf("%s room: %+v", w, room.Status)
		}
	}
	if pkgRunning(e, attKeyT, "dev/me/map") {
		t.Fatal("held map is running")
	}
	// the Package Manager row and the remote report say so too
	rep, err := e.RemotePackageReport(attTab)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rep.Packages {
		if p.ID == "dev/me/map" && (p.Enabled || !strings.HasPrefix(p.Disabled, "Off: held back")) {
			t.Fatalf("package row: %+v", p)
		}
	}
	// explicit on stays on; explicit off stays off; both are the player's
	if _, err := e.UserWidgetSwitch(attTab, "map", true, false); err != nil {
		t.Fatal(err)
	}
	if m := attWidget(t, e, attTab, "map"); !m.Enabled || m.Source != "you" {
		t.Fatalf("explicit on: %+v", m.Status)
	}
	if _, err := e.UserWidgetSwitch(attTab, "map", false, false); err != nil {
		t.Fatal(err)
	}
	if m := attWidget(t, e, attTab, "map"); m.Enabled || m.Source != "off" {
		t.Fatalf("explicit off: %+v", m.Status)
	}
	_ = r

	// the game type is unknown: nothing held, the default stays on
	e2, rec2 := newEngine(t)
	stdWidgets(t, e2, rec2, "map")
	defaultOn(t, e2, "dev/me/map")
	attachWorld(t, e2, "")
	if m := attWidget(t, e2, attTab, "map"); !m.Enabled || m.Source != "default" || m.Held != "" {
		t.Fatalf("unknown type: %+v", m.Status)
	}
	// another family: on by default
	e3, rec3 := newEngine(t)
	stdWidgets(t, e3, rec3, "map")
	defaultOn(t, e3, "dev/me/map")
	attachWorld(t, e3, "circlemud")
	if m := attWidget(t, e3, attTab, "map"); !m.Enabled || m.Source != "default" {
		t.Fatalf("circlemud: %+v", m.Status)
	}
}
