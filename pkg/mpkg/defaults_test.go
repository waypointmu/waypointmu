// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"testing"
)

func attrsOf(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseDefaults(t *testing.T) {
	d, ok := ParseDefaults(attrsOf(t, `{"waypointmu-client":{"defaults":{"activeByDefault":true,"reason":"  it is how the game talks ","scope":{"gameTypes":["CobraMUSH"],"never":["space"]},
		"widgets":{"Room":{"activeByDefault":true}}}}}`))
	if !ok || !d.ActiveByDefault || d.Reason != "it is how the game talks" || len(d.GameTypes) != 1 || d.GameTypes[0] != "cobramush" || d.Never[0] != "space" {
		t.Fatalf("%+v", d)
	}
	if !d.For("room").ActiveByDefault || d.For("other").Reason == "" {
		t.Fatalf("widget entry or package fallback: %+v", d)
	}
	if f, ok := ParseDefaults(attrsOf(t, `{"waypointmu-client":{"activeByDefault":true}}`)); !ok || !f.ActiveByDefault {
		t.Fatal("the flat form is the package default")
	}
	if _, ok := ParseDefaults(attrsOf(t, `{"waypointmu-client":{"widget":{}}}`)); ok {
		t.Fatal("nothing declared")
	}
	w, _ := ParseDefaults(attrsOf(t, `{"waypointmu-client":{"defaults":{"widgets":{"chat":{"activeByDefault":true}}}}}`))
	if !w.Any() || !w.For("").ActiveByDefault {
		t.Fatal("a widget that asks stands for the package")
	}
}

func TestResolveDefaultOrder(t *testing.T) {
	on := &DefaultDecl{ActiveByDefault: true, GameTypes: []string{"cobramush"}, Reason: "talk"}
	cases := []struct {
		name string
		in   ResolveIn
		on   bool
		src  string
		text string
	}{
		{"builtin", ResolveIn{}, false, "builtin", "off (not on by default)"},
		{"manifest", ResolveIn{Decl: on, GameType: "cobramush", GameKnown: true}, true, "package", "on (package default)"},
		{"scope excludes", ResolveIn{Decl: on, GameType: "evennia", GameKnown: true}, false, "gametype", "off (on by default in cobramush games only)"},
		{"scope waits", ResolveIn{Decl: on}, false, "gametype", "off (waiting to learn what kind of game this is)"},
		{"rule beats a scoped-out default", ResolveIn{Decl: on, GameType: "evennia", GameKnown: true, RuleOn: true, RuleWhy: "it sent Comm.Channel"}, true, "gametype", "on (game type rule: it sent Comm.Channel)"},
		{"never rule holds", ResolveIn{Decl: &DefaultDecl{ActiveByDefault: true}, Held: "held back: space game"}, false, "gametype", "off (held back: space game)"},
		{"player on beats the hold", ResolveIn{Decl: on, Held: "held back", Choice: "on"}, true, "you", "on (you switched it on here)"},
		{"player off beats the default", ResolveIn{Decl: on, GameType: "cobramush", GameKnown: true, Choice: "off"}, false, "you", "off (you switched it off here)"},
		{"default turned off, world on", ResolveIn{Decl: on, DefaultOff: true, Choice: "on"}, true, "you", "on (you switched it on here)"},
		{"default turned off", ResolveIn{Decl: on, GameType: "cobramush", GameKnown: true, DefaultOff: true}, false, "you", "off (you turned its default off)"},
		{"never beats all", ResolveIn{Decl: on, Choice: "on", Never: true}, false, "never", "off (you switched it off everywhere)"},
	}
	for _, c := range cases {
		if r := ResolveDefault(c.in); r.On != c.on || r.Source != c.src || r.Text != c.text {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
	if r := ResolveDefault(ResolveIn{Decl: on, GameType: "cobramush", GameKnown: true}); r.Reason != "talk" {
		t.Errorf("the manifest's reason travels: %+v", r)
	}
}

// A shipped package's defaults section turns it on in a world that made no choice, the manager
// resolves and records why, a game-type scope holds it back, and the player's settings win.
func TestManifestDefaultsResolveWithReason(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const chat, other = "c/waypointmu/chat", "c/waypointmu/thirdparty"
	m.o.Std.Shipped = []string{chat}
	done, _ := ok(t)
	attrs := `,"attributes":{"waypointmu-client":{"defaults":{"activeByDefault":true,"reason":"Chat is how the game talks to you.","scope":{"never":["space"]},"widgets":{"chat":{"activeByDefault":true,"scope":{"never":["space"]},"reason":"Chat is how the game talks to you."}}}}}`
	man, files := worldPkg(chat, "1.0.0", attrs)
	m.InstallShipped(repoArchive(t, repo, man, files), done)
	m.mustStd(t)
	if _, ok := m.DeclaredDefaults(chat); !ok {
		t.Fatal("a shipped package's defaults are read")
	}
	if _, ok := m.DeclaredDefaults(other); ok {
		t.Fatal("an unknown package declares nothing")
	}
	r := m.ResolveFor("W1", chat, "chat", "cobramush", true, false, "", "")
	if !r.On || r.Source != "package" || r.Text != "on (package default)" || r.Reason != "Chat is how the game talks to you." {
		t.Fatalf("manifest default: %+v", r)
	}
	if r := m.ResolveFor("W1", chat, "chat", "space", true, false, "", ""); r.On || r.Source != "gametype" {
		t.Fatalf("never for space: %+v", r)
	}
	if err := m.SwitchOffIn("W3", chat); err != nil {
		t.Fatal(err)
	}
	if r := m.ResolveFor("W3", chat, "chat", "cobramush", true, false, "", ""); r.On || r.Text != "off (you switched it off here)" {
		t.Fatalf("player's per-world off: %+v", r)
	}
	if err := m.SetPackageDefault(chat, false); err != nil {
		t.Fatal(err)
	}
	if r := m.ResolveFor("W1", chat, "chat", "cobramush", true, false, "", ""); r.On || r.Text != "off (you turned its default off)" {
		t.Fatalf("player turned the default off: %+v", r)
	}
}
