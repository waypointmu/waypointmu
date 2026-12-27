// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

const providesJSON = `[
 {"role":"chat","window":"mf-comms","title":"Comms","handles":["comm.channel"]},
 {"role":"other","window":"mf-loot","name":"Loot","icon":"$","description":"Drops.","region":"left"},{"role":"other","window":"bad","region":"middle"},{"role":"","window":"x"}]`

func TestRoleOwners(t *testing.T) {
	core := roleDecl{ID: "c/waypointmu/waypoint-chat", Kind: "world"} // the shipped ones say so
	world := roleDecl{ID: "game", Kind: "world", Provides: []byte(providesJSON)}
	app := roleDecl{ID: "a/talk", Kind: "app", Provides: []byte(`[{"role":"chat","window":"talk"}]`)}
	instead := roleDecl{ID: "a/better", Kind: "app", Provides: []byte(`[{"role":"chat","window":"b","insteadOf":["c/waypointmu/waypoint-chat"]}]`)}
	other := roleDecl{ID: "game2", Kind: "world", Provides: []byte(providesJSON)}
	for _, c := range []struct {
		decls  []roleDecl
		chosen string
		want   string
	}{
		{[]roleDecl{core, app}, "", "c/waypointmu/waypoint-chat"},
		{[]roleDecl{core, world, app}, "", "game"},
		{[]roleDecl{core, world}, "c/waypointmu/waypoint-chat", "c/waypointmu/waypoint-chat"},
		{[]roleDecl{core, instead}, "", "a/better"},
		{[]roleDecl{app}, "", "a/talk"},
		{[]roleDecl{world, other}, "", ""},
		{[]roleDecl{world, other}, "game2", "game2"},
	} {
		if got := resolveRoles(c.decls, map[string]string{"chat": c.chosen}).winner["chat"]; got != c.want {
			t.Error(c.decls[len(c.decls)-1].ID, c.chosen, "gives", got, "not", c.want)
		}
	}
	// a map of its own beside the client's is one more widget, not the map
	maps := roleDecl{ID: "game", Kind: "world", Provides: []byte(`[{"role":"map","window":"map"},{"role":"map","window":"ascii"}]`)}
	got := maps.parsed()
	if len(world.parsed()) != 2 || got[0].source != "platform" || got[1].Role != "other" {
		t.Error("parsed", world.parsed(), got)
	}
}

// A message the preferred widget does not show opens the core one once; the player's pick swaps the
// windows in place and holds.
func TestRoleChoiceAndMessages(t *testing.T) {
	e, _ := newEngine(t)
	decls := []roleDecl{{ID: "c/waypointmu/waypoint-chat"}, {ID: "game", Kind: "world", Provides: []byte(providesJSON)}}
	e.roleSource = func(string, string) []roleDecl { return decls }
	_ = e.Do(func() {
		start := `{"v":1,"mode":"snap","root":{"kind":"split","dir":"row","sizes":[0.7,0.3],"kids":[{"kind":"text"},{"kind":"region","id":"r","tabs":["win:mf-comms"],"active":"win:mf-comms"}]},"floats":{},"closed":["win:waypoint-chat"],"collapsed":[],"input":"full"}`
		if err := e.writeWidgets("w", json.RawMessage(start)); err != nil {
			t.Fatal(err)
		}
		closed := func() string {
			var l struct{ Closed []string }
			_ = json.Unmarshal([]byte(e.widgetsOf("w")), &l)
			return strings.Join(l.Closed, " ")
		}
		e.providesMessage("w", "comm.channel") // theirs shows it
		e.providesMessage("w", "Room.Info")    // no room widget here
		if closed() != "win:waypoint-chat" {
			t.Fatal(closed())
		}
		e.providesMessage("w", "Comm.Channel.Text")
		if closed() != "" {
			t.Fatal("not opened:", closed())
		}
		if err := e.chooseRole("w", "chat", "c/waypointmu/waypoint-chat"); err != nil {
			t.Fatal(err)
		}
		if closed() != "win:mf-comms" {
			t.Fatal(closed())
		}
		if err := e.chooseRole("w", "chat", "game"); err != nil {
			t.Fatal(err)
		}
		if closed() != "win:waypoint-chat" || !strings.Contains(e.widgetsOf("w"), "win:mf-comms") {
			t.Fatal(e.widgetsOf("w"))
		}
		if err := e.chooseRole("w", "chat", "nobody"); err == nil {
			t.Fatal("chose a package that does not offer it")
		}
	})
}

// The client's widgets list says what a widget is; provides adds what only it names.
func TestDeclaredPanels(t *testing.T) {
	var attrs map[string]any
	_ = json.Unmarshal([]byte(`{"provides":[{"role":"map","window":"map","title":"Map"},{"role":"chat","window":"mf-c","title":"old","insteadOf":["x"]}],
	 "waypointmu-client":{"widgets":[{"id":"comms","name":"Comms","icon":"@","description":"Channels.","region":"right","role":"chat","window":"mf-c",
	  "when":{"op":"any","items":[{"kind":"oob","values":["comm.channel"]}]},"settings":[],"source":{"package":"g","plugin":"aw-chat"}}]}}`), &attrs)
	got := roleDecl{ID: "g", Kind: "world", Provides: declaredPanels(attrs)}.parsed()
	if len(got) != 2 || got[0].ID != "comms" || got[0].Title != "Comms" || got[0].From.Plugin != "aw-chat" || got[0].InsteadOf[0] != "x" || got[1].source != "platform" {
		t.Fatalf("%+v", got)
	}
}
