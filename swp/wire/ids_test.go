// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// idsBackend is a holder with one saved record r1 ("trek"): a connect by refId or by the name Ref
// reuses a live session unless fresh is asked for; whatever it saw is kept in seen.
type idsBackend struct {
	*fakeBackend
	mu   sync.Mutex
	seen []proto.World
	live map[string]string // record id -> session id
	n    int
}

func (b *idsBackend) PeerJoined(p Peer) []proto.SessionInfo {
	b.fakeBackend.PeerJoined(p)
	return []proto.SessionInfo{{ID: "s-1", Name: "trek", Host: "h", Port: 1, State: "connected", WorldID: "r1", Temp: true}}
}

func (b *idsBackend) Connect(_ context.Context, _ Peer, req ConnectReq) (proto.SessionInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen = append(b.seen, req.World)
	rec := ""
	switch {
	case req.World.RefID != "":
		rec = req.World.RefID
	case req.World.Ref == "trek" || req.World.Name == "trek":
		rec = "r1"
	}
	if rec != "" && !req.World.Fresh && b.live[rec] != "" {
		return proto.SessionInfo{ID: b.live[rec], Name: "trek", WorldID: rec, State: "connected"}, nil
	}
	b.n++
	id := fmt.Sprintf("s-new%d", b.n)
	if rec != "" {
		b.live[rec] = id
	}
	return proto.SessionInfo{ID: id, Name: "trek", Host: "h", Port: 1, State: "connecting", WorldID: rec, Temp: rec == ""}, nil
}

func idsRig(t *testing.T, holder string, extra ...string) (*rig, *idsBackend) {
	var ib *idsBackend
	r := newRig(t, func(c *ServerConfig) {
		ib = &idsBackend{fakeBackend: c.Backend.(*fakeBackend), live: map[string]string{}}
		c.Backend = ib
		c.HolderID = holder
		c.ExtraFeatures = extra
	})
	return r, ib
}

func connectWorld(t *testing.T, c *Client, w proto.World) proto.SessionInfo {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	in, err := c.Connect(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestIDsFieldsRoundTrip(t *testing.T) {
	// new fields survive an encode/decode round trip
	in := proto.SessionInfo{ID: "s", WorldID: "r1", Temp: true}
	b, _ := json.Marshal(in)
	var out proto.SessionInfo
	if err := json.Unmarshal(b, &out); err != nil || out.WorldID != "r1" || !out.Temp {
		t.Fatalf("session info: %s %+v %v", b, out, err)
	}
	w := proto.World{Name: "n", RefID: "r1", Fresh: true}
	b, _ = json.Marshal(ConnectReq{World: w})
	var cr ConnectReq
	if err := json.Unmarshal(b, &cr); err != nil || cr.World.RefID != "r1" || !cr.World.Fresh {
		t.Fatalf("connect: %s %+v %v", b, cr, err)
	}
	b, _ = json.Marshal(RelayWorld{ID: "r1"})
	var rw RelayWorld
	if err := json.Unmarshal(b, &rw); err != nil || rw.ID != "r1" {
		t.Fatalf("relay world: %s %v", b, err)
	}
	b, _ = json.Marshal(WorldsChange{Op: "rename", Name: "b", ID: "r1"})
	var wc WorldsChange
	if err := json.Unmarshal(b, &wc); err != nil || wc.ID != "r1" {
		t.Fatalf("change: %s %v", b, err)
	}
	b, _ = json.Marshal(WorldsRenameReq{ID: "r1", NewName: "z"})
	var rr WorldsRenameReq
	if err := json.Unmarshal(b, &rr); err != nil || rr.ID != "r1" || rr.Name != "" {
		t.Fatalf("rename: %s %v", b, err)
	}
	b, _ = json.Marshal(WorldsDeleteReq{ID: "r1"})
	var dr WorldsDeleteReq
	if err := json.Unmarshal(b, &dr); err != nil || dr.ID != "r1" {
		t.Fatalf("delete: %s %v", b, err)
	}
	// old payloads without them decode with zero values, and omit nothing the old peer needs
	for _, old := range []string{`{"id":"s","name":"x","host":"h","port":1}`} {
		var si proto.SessionInfo
		if err := json.Unmarshal([]byte(old), &si); err != nil || si.WorldID != "" || si.Temp {
			t.Fatalf("old session info: %+v %v", si, err)
		}
	}
	var ow WorldsRenameReq
	if err := json.Unmarshal([]byte(`{"name":"a","newName":"b","baseRev":2}`), &ow); err != nil || ow.ID != "" || ow.Name != "a" {
		t.Fatalf("old rename: %+v %v", ow, err)
	}
	// an empty World encodes without the new members
	b, _ = json.Marshal(proto.World{Name: "n", Host: "h", Port: 1})
	if s := string(b); containsAny(s, "refId", "fresh") {
		t.Fatalf("new members leaked into an old-style world: %s", s)
	}
	// refId alone is a valid connect (no host/port); old-style still needs them
	for _, c := range []struct {
		frame string
		ok    bool
	}{
		{`{"v":1,"t":"session.connect","id":"1","world":{"refId":"r1"}}`, true},
		{`{"v":1,"t":"session.connect","id":"1","world":{"ref":"trek"}}`, true},
		{`{"v":1,"t":"session.connect","id":"1","world":{"name":"x"}}`, false},
	} {
		if _, _, err := DecodeClient([]byte(c.frame)); (err == nil) != c.ok {
			t.Fatalf("%s: err %v", c.frame, err)
		}
	}
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		for i := 0; i+len(x) <= len(s); i++ {
			if s[i:i+len(x)] == x {
				return true
			}
		}
	}
	return false
}

func TestIDsBothAgree(t *testing.T) {
	r, ib := idsRig(t, "holder-7")
	c, err := r.dial(ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HolderID() != "holder-7" || !c.HasIDs() {
		t.Fatalf("holder id %q ids %v features %v", c.HolderID(), c.HasIDs(), c.Features())
	}
	if s := c.Sessions(); len(s) != 1 || s[0].WorldID != "r1" || !s[0].Temp {
		t.Fatalf("welcome sessions: %+v", s)
	}
	// refId wins over Ref (a name that would be another record) and over host/port
	a := connectWorld(t, c, proto.World{Name: "x", Ref: "other", RefID: "r1", Host: "ignored", Port: 9})
	if a.WorldID != "r1" || a.Name != "trek" {
		t.Fatalf("created: %+v", a)
	}
	if w := ib.seen[0]; w.RefID != "r1" || w.Ref != "other" {
		t.Fatalf("backend saw %+v", w)
	}
	// a repeated connect attaches to the live session; fresh makes another
	if again := connectWorld(t, c, proto.World{RefID: "r1"}); again.ID != a.ID {
		t.Fatalf("repeat should attach: %s vs %s", again.ID, a.ID)
	}
	f := connectWorld(t, c, proto.World{RefID: "r1", Fresh: true})
	if f.ID == a.ID || f.WorldID != "r1" {
		t.Fatalf("fresh should create a second session: %+v", f)
	}
	if ib.seen[2].Fresh != true {
		t.Fatalf("fresh not delivered: %+v", ib.seen[2])
	}
}

func TestIDsServerWithoutFeature(t *testing.T) {
	r, ib := idsRig(t, "")
	c, err := r.dial(ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HolderID() != "" || c.HasIDs() {
		t.Fatalf("an old holder announces nothing: %q %v %v", c.HolderID(), c.HasIDs(), c.Features())
	}
	if s := c.Sessions(); s[0].WorldID != "" || s[0].Temp {
		t.Fatalf("ids sent to a peer that did not agree: %+v", s[0])
	}
	// the client does not send refId/fresh: it connects by name and address
	in := connectWorld(t, c, proto.World{Name: "trek", Host: "h", Port: 1, RefID: "r1", Fresh: true})
	if w := ib.seen[0]; w.RefID != "" || w.Fresh || w.Host != "h" {
		t.Fatalf("backend saw %+v", w)
	}
	if in.WorldID != "" {
		t.Fatalf("created reply carried an id to a peer that did not agree: %+v", in)
	}
}

func TestIDsOldClientNewServer(t *testing.T) {
	r, ib := idsRig(t, "holder-7")
	c, err := r.dial(ClientOptions{NoIDs: true}) // as a client that predates ids
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HolderID() != "" || c.HasIDs() {
		t.Fatalf("holder announced to a client that did not offer: %q %v", c.HolderID(), c.Negotiated())
	}
	if s := c.Sessions(); s[0].WorldID != "" || s[0].Temp {
		t.Fatalf("ids sent to a client that did not offer: %+v", s[0])
	}
	// the server ignores refId/fresh from it (the connect still has its name and address)
	in := connectWorld(t, c, proto.World{Name: "x", Host: "h", Port: 2, RefID: "r1", Fresh: true})
	if w := ib.seen[0]; w.RefID != "" || w.Fresh {
		t.Fatalf("server honoured ids without agreement: %+v", w)
	}
	if in.WorldID != "" || in.Temp {
		t.Fatalf("created reply carried ids: %+v", in)
	}
}
