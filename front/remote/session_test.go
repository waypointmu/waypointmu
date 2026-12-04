// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

func TestReconnectOverTheLink(t *testing.T) {
	r := newRig(t, false, nil)
	var mu sync.Mutex
	var asked []string
	r.e.srv.Reconnect = func(p wire.Peer, session string) (proto.SessionInfo, error) {
		mu.Lock()
		asked = append(asked, session)
		mu.Unlock()
		if session == "live" {
			return proto.SessionInfo{}, wire.Errf(proto.ErrBadRequest, "still connected")
		}
		return proto.SessionInfo{ID: "s2", Name: "World", Host: "game.example", Port: 4201, State: proto.StateConnecting}, nil
	}
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if !l.Has(FeatSession) {
		t.Fatalf("session not agreed: %v", l.Info().Features)
	}
	in, err := l.Reconnect(ctx5(t), "s1")
	if err != nil || in.ID != "s2" || in.Host != "game.example" {
		t.Fatalf("reconnect: %+v %v", in, err)
	}
	if _, err := l.Reconnect(ctx5(t), "live"); err == nil || !strings.Contains(err.Error(), "still connected") {
		t.Fatalf("an engine's refusal: %v", err)
	}
	mu.Lock()
	if len(asked) != 2 || asked[0] != "s1" {
		t.Fatalf("asked %v", asked)
	}
	mu.Unlock()

	// a viewer may not
	lv := r.link(t, &recorder{}, wire.RoleViewer, nil)
	if err := lv.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := lv.Reconnect(ctx5(t), "s1"); err == nil || !strings.Contains(err.Error(), "viewer") {
		t.Fatalf("viewer: %v", err)
	}
}

func TestReconnectNotServedByAnOlderEngine(t *testing.T) {
	r := newRig(t, false, nil) // no Server.Reconnect: as an engine from before the feature
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatSession) {
		t.Fatal("session agreed by an engine that does not serve it")
	}
	if _, err := l.Reconnect(ctx5(t), "s1"); !errors.Is(err, ErrNoReconnect) {
		t.Fatalf("err %v", err)
	}
}

func TestRouteTyped(t *testing.T) {
	for _, c := range []struct {
		line string
		want Route
	}{
		{"look", ToRelay},
		{"/connect localhost 4101", Here},
		{"  /CONNECT -r Nexus mud 23", Here},
		{"/@connect x 1", Here},
		{"/quit", Here},
		{"/devtools net", Here},
		{"/help connect", Here},
		{"/def -t* x = y", ToRelay},
		{"/send hi", ToRelay},
		{"/lua print(1)", ToRelay},
		{"/set foo=1", ToRelay},
		{"/package list", ToRelay},
		{"", ToRelay},
		{"/", ToRelay},
	} {
		if got := RouteTyped(c.line); got != c.want {
			t.Errorf("%q: %v, want %v", c.line, got, c.want)
		}
	}
	if !IsLocalCommand("/Connect") || IsLocalCommand("def") || len(LocalCommands()) < 20 {
		t.Fatal("IsLocalCommand / LocalCommands")
	}
}
