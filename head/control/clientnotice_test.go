// SPDX-License-Identifier: GPL-3.0-or-later

package control

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func TestTextForNamesTheClientThatTookControl(t *testing.T) {
	cases := []struct {
		who  Client
		want string
	}{
		{Client{}, "Another client application has taken control of this session. Type /control take to take it back."},
		{Client{Kind: ClientDesktop}, "WaypointMU Desktop has taken control of this session. Type /control take to take it back."},
		{Client{Kind: ClientDesktop, Name: "Home Mac"}, "WaypointMU Desktop (Home Mac) has taken control of this session. Type /control take to take it back."},
		{Client{Kind: ClientWeb}, "WaypointMU Web has taken control of this session. Type /control take to take it back."},
		{Client{Kind: ClientTerminal, Name: "Den"}, "WaypointMU Terminal (wpmu) (Den) has taken control of this session. Type /control take to take it back."},
		{Client{Name: "Phone"}, "Another client application (Phone) has taken control of this session. Type /control take to take it back."},
		{Client{Kind: "futurekind"}, "Another client application has taken control of this session. Type /control take to take it back."}, // an unknown kind is the generic wording
	}
	for _, c := range cases {
		if got := TextFor(NoticeMoved, "Relay1", c.who, false); got != c.want {
			t.Errorf("%+v: %q", c.who, got)
		}
		if got := TextFor(NoticeMoved, "Relay1", c.who, true); got != "% "+c.want {
			t.Errorf("%+v percent: %q", c.who, got)
		}
	}
	// the other kinds do not change with a client, and Text is TextFor without one
	for _, k := range Kinds {
		if k == NoticeMoved || k == NoticeRelayHolds {
			continue
		}
		if TextFor(k, "R", Client{Kind: ClientWeb, Name: "x"}, false) != Text(k, "R", false) {
			t.Errorf("%s changed with a client", k)
		}
	}
	if got := TextFor(NoticeRelayHolds, "Relay1", Client{Kind: ClientWeb}, false); !strings.Contains(got, "WaypointMU Web let go of it") || !strings.HasPrefix(got, "Relay1 (the relay)") {
		t.Errorf("relay_holds: %q", got)
	}
	if TextFor(NoticeRelayHolds, "Relay1", Client{}, false) != Text(NoticeRelayHolds, "Relay1", false) {
		t.Error("relay_holds fallback")
	}
}

func TestCleanNameAndKind(t *testing.T) {
	if CleanName("  Home\n Mac\t ") != "Home Mac" || CleanName("\x00\x1b[31m") != "[31m" || CleanName(" \n ") != "" {
		t.Fatal("clean")
	}
	if got := CleanName(strings.Repeat("é", 100)); len([]rune(got)) != MaxNameRunes {
		t.Fatalf("cut to %d", len([]rune(got)))
	}
	if CleanKind(" Desktop ") != "desktop" || CleanKind("toaster") != "" || CleanKind("") != "" {
		t.Fatal("kind")
	}
	// a name that looks like a placeholder is shown as typed, never expanded
	if got := TextFor(NoticeMoved, "R1", Client{Kind: ClientWeb, Name: "{relay}"}, false); !strings.Contains(got, "(") || !strings.Contains(got, "({relay})") {
		t.Fatal(got)
	}
}

func TestChangeRecordCarriesTheActingClient(t *testing.T) {
	at := time.UnixMilli(5000)
	c := Change{Session: "s", Controller: "2", Previous: "1", Reason: ReasonAssume, Actor: ActorClient, ActorHead: "2", ActorClass: "desktop", ActorName: "Home Mac", At: at, Seq: 4}
	r := c.Record()
	if r.ClientKind != "desktop" || r.ClientName != "Home Mac" || r.Kind != "moved" {
		t.Fatalf("%+v", r)
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"client_kind":"desktop"`) || !strings.Contains(string(b), `"client_name":"Home Mac"`) {
		t.Fatalf("wire: %s", b)
	}
	var back proto.ControlRecord
	if err := json.Unmarshal(b, &back); err != nil || back != r {
		t.Fatalf("round trip: %+v %v", back, err)
	}
	if ClientOf(back) != (Client{Kind: "desktop", Name: "Home Mac"}) || ChangeOf(back).ActorClass != "desktop" {
		t.Fatal("ClientOf")
	}
	// the relay's or an admin's own act names no client, and a record without the fields (an older
	// relay) is the generic wording
	if r := (Change{Session: "s", Controller: "", Previous: "1", Reason: ReasonLeaseEnded, Actor: ActorRelay, ActorClass: "desktop", At: at}).Record(); r.ClientKind != "" {
		t.Fatalf("%+v", r)
	}
	var old proto.ControlRecord
	_ = json.Unmarshal([]byte(`{"v":1,"t":"control","session":"s","reason":"assume","actor":"client","from":"1","to":"2","kind":"moved"}`), &old)
	if got := TextFor(Kind(old.Kind), "R", ClientOf(old), false); got != Text(NoticeMoved, "R", false) {
		t.Fatalf("old record: %q", got)
	}
}

// The manager fills the actor's class and name from the head that acted, only for a client.
func TestManagerNamesTheActingClient(t *testing.T) {
	r := newRig()
	r.m.Attach(Head{ID: "1", Role: head.Operator, Kind: ActorClient, Account: "a", Class: "desktop", Name: "Home Mac"})
	r.m.Attach(Head{ID: "2", Role: head.Operator, Kind: ActorClient, Account: "a", Class: "web", Name: " Work\nPC "})
	if err := r.m.Request("s", "1"); err != nil {
		t.Fatal(err)
	}
	if err := r.m.Take("s", "2", true); err != nil {
		t.Fatal(err)
	}
	got := r.log
	if len(got) != 2 || got[0].ActorClass != "desktop" || got[0].ActorName != "Home Mac" || got[1].ActorClass != "web" || got[1].ActorName != "Work PC" {
		t.Fatalf("%+v", got)
	}
	if k, ok := NoticeFor(got[1], "1"); !ok || k != NoticeMoved {
		t.Fatal(k, ok)
	}
}
