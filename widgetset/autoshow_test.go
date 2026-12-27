// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"strings"
	"testing"
)

// A matching rule turns the package widget on in a world that made no choice, with nothing saved:
// the world's own switches stay as they were, the label says why, and it is running.
func TestRuleMatchShowsTheWidgetByItself(t *testing.T) {
	s, m := stdWidgets(t) // chat is installed, chosen on in A only
	const pk = "c/waypointmu/waypoint-chat"
	if st := stOf(t, s, "B", "chat"); st.Enabled || st.Source != "" {
		t.Fatalf("before the game sends anything: %+v", st)
	}
	if got := s.Saw("B", "Comm.Channel.Text"); len(got) == 0 {
		t.Fatal("Saw reported nothing started")
	}
	st := stOf(t, s, "B", "chat")
	if !st.Enabled || !st.Auto || st.Source != "rule" || !st.Loaded || st.Suggested ||
		!strings.HasPrefix(st.Label, "On: matched rule ") || !strings.Contains(st.Label, "Comm.Channel") {
		t.Fatalf("after Comm.Channel: %+v", st)
	}
	if !m.PackageRunning("B", pk) {
		t.Fatal("the package does not run in B")
	}
	// nothing was chosen on its behalf
	if a := m.PackageActivation("B", pk); a.Choice != "" || a.ByDefault {
		t.Fatalf("a rule match must not write a switch: %+v", a)
	}
	if m.PackageRunning("C", pk) {
		t.Fatal("another world was not matched")
	}
	// the world's own explicit "on" reads as the player's
	if st := stOf(t, s, "A", "chat"); st.Source != "you" || st.Label != "On: you turned it on" {
		t.Fatalf("A: %+v", st)
	}
}

// An explicit per-world off wins over a rule, before and after the widget came up by itself; so does
// a removal.
func TestExplicitOffBeatsTheRule(t *testing.T) {
	s, m := stdWidgets(t)
	const pk = "c/waypointmu/waypoint-chat"
	if _, err := s.Off("C", "chat", false); err != nil {
		t.Fatal(err)
	}
	s.Saw("C", "Comm.Channel")
	if st := stOf(t, s, "C", "chat"); st.Enabled || st.Auto || st.Source != "off" || st.Label != "Off: you turned it off" || m.PackageRunning("C", pk) {
		t.Fatalf("off before: %+v", st)
	}
	// on by the rule, then the player turns it off
	s.Saw("B", "Comm.Channel")
	if !m.PackageRunning("B", pk) {
		t.Fatal("not up in B")
	}
	if _, err := s.Off("B", "chat", false); err != nil {
		t.Fatal(err)
	}
	s.Reconcile("B")
	if st := stOf(t, s, "B", "chat"); st.Enabled || st.Source != "off" || m.PackageRunning("B", pk) {
		t.Fatalf("off after: %+v", st)
	}
	// turning it on again is the player's own choice
	if _, err := s.On("B", "chat", false); err != nil {
		t.Fatal(err)
	}
	if st := stOf(t, s, "B", "chat"); !st.Enabled || st.Source != "you" {
		t.Fatalf("on again: %+v", st)
	}
}

// The default chat rule also catches a page or a tell in the game's text, in any kind of game, and
// a plain line does not.
func TestChatShowsOnPageLines(t *testing.T) {
	s, m := stdWidgets(t)
	const pk = "c/waypointmu/waypoint-chat"
	if got := s.Text("B", "You see a viewscreen."); len(got) != 0 || m.PackageRunning("B", pk) {
		t.Fatalf("a plain line: %v", got)
	}
	for _, line := range []string{"Bob pages: hello", "Long distance to Bob: hello", "Bob tells you, \"hi\"", "<Public> Bob: hi"} {
		s2, m2 := stdWidgets(t)
		if got := s2.Text("B", line); len(got) == 0 || !m2.PackageRunning("B", pk) {
			t.Errorf("%q did not show chat (%v)", line, got)
		}
	}
}

// The first-party descriptors: Room & Inventory wants Room.Info, Room.Players or Char.Items; the Map
// also Room.Map; Vitals also the MSDP HEALTH variable; Chat Comm.Channel.
func TestFirstPartyRulesNameTheirMessages(t *testing.T) {
	want := map[string][]string{
		"room":   {"Room.Info", "Room.Players", "Char.Items"},
		"map":    {"Room.Info", "Room.Map"},
		"vitals": {"Char.Vitals", "HEALTH"},
		"chat":   {"Comm.Channel"},
	}
	for _, p := range firstParty {
		desc, ok := ParseDescriptor(p.pkg, []byte(p.desc))
		if !ok {
			t.Fatalf("%s: not a descriptor", p.id)
		}
		d := normalized(Def{When: desc.Author.When})
		var names []string
		oobNames(d.When, false, &names)
		for _, w := range want[p.id] {
			found := false
			for _, n := range names {
				found = found || strings.EqualFold(n, w)
			}
			if !found {
				t.Errorf("%s: no rule for %s (%v)", p.id, w, names)
			}
		}
	}
}
