// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

var t0 = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

func newMgr(a Asker) *Manager {
	return NewManager(Options{Clock: core.NewFakeClock(t0), Asker: a})
}

var (
	user = Principal{Kind: User}
	game = Principal{Kind: Game, World: "nexus"}
	pkg  = Principal{Kind: WorldPkg, ID: "nexus-ui", World: "nexus", Hash: "ed25519:AAA"}
	ext  = Principal{Kind: Extension, ID: "object-editor", World: "nexus", Hash: "ed25519:BBB"}
)

func TestPolicyTable(t *testing.T) {
	m := newMgr(nil)
	m.SetManifest(ext, []Capability{UIWorkspace, SessionCapture, GMCP("Char")})
	cases := []struct {
		p    Principal
		c    Capability
		want Decision
	}{
		{user, Process, Allow}, {user, Net("x.example"), Allow},
		{game, GMCP("Char.Vitals"), Allow}, {game, Net("x"), Deny}, {game, GMCPSupports, Deny},
		{pkg, UIWorld, Allow}, {pkg, Store, Allow}, {pkg, Media, Allow}, {pkg, FetchGamePacks, Allow},
		{pkg, SessionSend, Allow}, {pkg, GMCP("Room.Info"), Allow},
		{pkg, Net("maps.nexus.example"), Ask}, {pkg, Notify, Ask}, {pkg, UIClient, Deny}, {pkg, WorldsAll, Deny}, {pkg, SessionCapture, Allow}, {pkg, FSRead("/x"), Ask},
		{pkg, GMCPSupports, Ask}, {pkg, Process, Deny},
		{ext, UIWorkspace, Allow}, {ext, SessionCapture, Allow}, {ext, GMCP("Char.Status"), Allow},
		{ext, GMCP("Room"), Ask}, {ext, Net("x"), Ask}, {ext, Process, Ask},
	}
	for _, c := range cases {
		if got := m.Check(c.p, c.c); got != c.want {
			t.Errorf("Check(%v %s, %s) = %v, want %v", c.p.Kind, c.p.ID, c.c, got, c.want)
		}
	}
}

func TestCovers(t *testing.T) {
	for _, c := range []struct {
		g, w Capability
		ok   bool
	}{
		{GMCP("Char"), GMCP("Char.Vitals"), true}, {GMCP("Char"), GMCP("Character"), false},
		{GMCP("Char"), GMCPSupports, false},
		{FSRead("/maps"), FSRead("/maps/a.json"), true}, {FSRead("/maps"), FSRead("/mapsx"), false},
		{FSWrite("/maps"), FSRead("/maps/a"), true}, {FSRead("/maps"), FSWrite("/maps/a"), false},
		{Net("a.example"), Net("b.example"), false}, {Net("A.Example"), Net("a.example"), true},
	} {
		if got := Covers(c.g, c.w); got != c.ok {
			t.Errorf("Covers(%s, %s) = %v", c.g, c.w, got)
		}
	}
}

type fakeAsker struct {
	asked []Question
	reply Answer
}

func (f *fakeAsker) Ask(q Question, answer func(Answer)) {
	f.asked = append(f.asked, q)
	answer(f.reply)
}

func TestRequestAnswers(t *testing.T) {
	a := &fakeAsker{reply: AllowOnce}
	m := newMgr(a)
	net := Net("maps.nexus.example")
	var got bool
	m.Request(pkg, net, "map tiles", func(g bool) { got = g })
	if !got || len(a.asked) != 1 || m.Check(pkg, net) != Allow {
		t.Fatalf("once: got=%v asked=%d", got, len(a.asked))
	}
	if len(m.Remembered()) != 0 {
		t.Fatal("a once grant was remembered")
	}
	a.reply = DenyAnswer
	m.Request(pkg, Notify, "", func(g bool) { got = g })
	if got || m.Check(pkg, Notify) != Deny {
		t.Fatal("deny not kept for the session")
	}
	m.Request(pkg, Notify, "", func(g bool) { got = g })
	if len(a.asked) != 2 {
		t.Fatal("a denied capability asked again in the same session")
	}
	a.reply = AllowAlways
	m.Request(pkg, ClipboardRead, "", func(g bool) { got = g })
	if r := m.Remembered(); len(r) != 1 || r[0].Cap != ClipboardRead || !r[0].Since.Equal(t0) {
		t.Fatalf("remembered %+v", r)
	}
	// a new signer starts with nothing
	other := pkg
	other.Hash = "ed25519:NEW"
	if m.Check(other, ClipboardRead) != Ask {
		t.Fatal("grant survived a signer change")
	}
	if err := m.Revoke(pkg, ClipboardRead); err != nil || m.Check(pkg, ClipboardRead) != Ask {
		t.Fatalf("revoke: %v", err)
	}
	if NewManager(Options{}).Check(pkg, Notify) != Ask {
		t.Fatal("no asker: Check should still say Ask")
	}
	var nilGot = true
	NewManager(Options{}).Request(pkg, Notify, "", func(g bool) { nilGot = g })
	if nilGot {
		t.Fatal("no asker must deny")
	}
	if err := m.Grant(pkg, Process, true); err == nil {
		t.Fatal("process granted to a world package")
	}
}

func TestExtensionGrantsPerWorldForSessionCaps(t *testing.T) {
	m := newMgr(nil)
	m.Grant(ext, SessionSend, true)
	m.Grant(ext, Notify, true)
	elsewhere := ext
	elsewhere.World = "other"
	if m.Check(elsewhere, SessionSend) != Ask {
		t.Fatal("session capability leaked to another world")
	}
	if m.Check(elsewhere, Notify) != Allow {
		t.Fatal("world-independent capability not shared across worlds")
	}
}

func TestKillSwitchAndPush(t *testing.T) {
	m := newMgr(nil)
	m.SetScriptsOff("nexus", true)
	if m.Check(pkg, UIWorld) != Deny || m.Check(user, Process) != Allow {
		t.Fatal("kill switch")
	}
	other := pkg
	other.World = "else"
	if m.Check(other, UIWorld) != Allow {
		t.Fatal("kill switch spread to another world")
	}
	m.SetScriptsOff("nexus", false)
	m.SetScriptsOff("", true)
	if m.Check(other, UIWorld) != Deny {
		t.Fatal("global kill switch")
	}
	if m.MudletPush("nexus") != PushNever {
		t.Fatal("default push policy must be Never")
	}
	m.SetMudletPush("nexus", PushAsk)
	m.SetMudletPush("", PushAutomatic)
	if m.MudletPush("nexus") != PushAsk || m.MudletPush("x") != PushAutomatic {
		t.Fatal("push overrides")
	}
	m.ClearMudletPush("nexus")
	if m.MudletPush("nexus") != PushAutomatic {
		t.Fatal("clear override")
	}
	for _, s := range []string{"never", "Ask", "automatic"} {
		if _, err := ParsePushPolicy(s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ParsePushPolicy("sometimes"); err == nil {
		t.Fatal("bad policy accepted")
	}
}

func TestFilesRoundTrip(t *testing.T) {
	m := newMgr(nil)
	m.Grant(pkg, Net("maps.nexus.example"), true)
	m.Grant(ext, Notify, true)
	m.Grant(ext, SessionCapture, true)
	m.Grant(pkg, ClipboardRead, false) // not remembered: not saved
	want := m.Remembered()
	if len(want) != 3 {
		t.Fatalf("remembered %d", len(want))
	}

	var tf bytes.Buffer
	if err := WriteTF(&tf, want); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tf.String(), "/grant -w nexus -s 2026-12-02 nexus-ui ed25519:AAA net:maps.nexus.example") {
		t.Fatalf("tf:\n%s", tf.String())
	}
	got, err := ReadTF(&tf)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("tf round trip:\n%+v\n%+v %v", got, want, err)
	}
	// the spec's own example line (no date) parses
	ex, err := ReadTF(strings.NewReader("/grant -w nexus nexus-ui ed25519:4Qm...b8 net:maps.nexus.example\n"))
	if err != nil || len(ex) != 1 || ex[0].World != "nexus" || ex[0].Cap != "net:maps.nexus.example" {
		t.Fatalf("spec example: %+v %v", ex, err)
	}
	if _, err := ReadTF(strings.NewReader("/grant onlytwo fields\n")); err == nil {
		t.Fatal("short line accepted")
	}

	var js bytes.Buffer
	if err := WriteJSON(&js, want); err != nil {
		t.Fatal(err)
	}
	got, err = ReadJSON(&js)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("json round trip:\n%+v\n%+v %v", got, want, err)
	}

	m2 := newMgr(nil)
	m2.Load(got)
	if m2.Check(pkg, Net("maps.nexus.example")) != Allow || m2.Check(ext, Notify) != Allow {
		t.Fatal("loaded grants not applied")
	}
}

// A renamed world keeps its grants, overrides and kill switch; other worlds' and every-world
// grants are untouched.
func TestRenameWorld(t *testing.T) {
	m := newMgr(nil)
	m.Grant(pkg, ClipboardRead, true)
	m.Grant(ext, SessionSend, true)
	m.SetScriptsOff("nexus", true)
	m.SetMudletPush("Nexus", PushAsk)
	other := pkg
	other.World = "else"
	m.Grant(other, Notify, true)
	m.RenameWorld("NEXUS", "haven")
	moved := pkg
	moved.World = "haven"
	if m.Check(moved, ClipboardRead) != Deny { // scripts are off in haven now
		t.Fatal("kill switch did not follow the rename")
	}
	m.SetScriptsOff("haven", false)
	if m.Check(moved, ClipboardRead) != Allow || m.Check(pkg, ClipboardRead) != Ask {
		t.Fatal("grant did not move")
	}
	me := ext
	me.World = "haven"
	if m.Check(me, SessionSend) != Allow {
		t.Fatal("extension's per-world grant did not move")
	}
	if m.MudletPush("haven") != PushAsk || m.MudletPush("nexus") != PushNever {
		t.Fatal("push override did not move")
	}
	if m.Check(other, Notify) != Allow {
		t.Fatal("another world's grant changed")
	}
	for _, g := range m.Remembered() {
		if strings.EqualFold(g.World, "nexus") {
			t.Fatalf("a remembered grant kept the old name: %+v", g)
		}
	}
}
