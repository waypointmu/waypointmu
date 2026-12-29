// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"

	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// A relay tab knows the relay's world it was opened from (its rename goes there), and a held live
// session of an address and name is found for a new connection to attach to.
func TestRelayWorldOfAndFindHeld(t *testing.T) {
	r, _ := worldsRelay(t)
	s, w, id := pairAs(t, r, auth.RoleAdmin, nil)
	eventually(t, "the book arrived", func() bool { bk, ok := lastBook(w); return ok && len(bk.Worlds) == 2 })
	tab := Join(id, "trek")
	eventually(t, "the tab", func() bool { _, ok := w.session(tab); return ok })

	relay, rec, rev, ok := s.RelayWorldOf(tab)
	if !ok || relay != id || rec.Name != "trek" || rev != 5 {
		t.Fatalf("RelayWorldOf %q %+v %d %v", relay, rec, rev, ok)
	}
	if _, err := s.RenameRelayWorld(relay, wire.WorldsRenameReq{Name: rec.Name, NewName: "voyager", BaseRev: rev}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "renamed", func() bool { bk, _ := lastBook(w); _, ok := bookHas(bk, "voyager"); return ok })

	_, raw, ok := s.SessionRaw(tab)
	if !ok || !s.SessionLive(tab) {
		t.Fatalf("raw %+v %v", raw, ok)
	}
	in, ok := s.FindHeld(id, proto.World{Name: raw.Name, Host: raw.Host, Port: raw.Port}, "")
	if !ok || in.ID != tab {
		t.Fatalf("held %+v %v", in, ok)
	}
	if _, ok := s.FindHeld(id, proto.World{Name: raw.Name, Host: raw.Host, Port: raw.Port}, tab); ok {
		t.Fatal("the skipped session was answered")
	}
	if _, ok := s.FindHeld(id, proto.World{Name: raw.Name, Host: "elsewhere.example", Port: raw.Port}, ""); ok {
		t.Fatal("another address matched")
	}
	if _, ok := s.FindHeld(id, proto.World{Name: "someone else", Host: raw.Host, Port: raw.Port}, ""); ok && raw.Name != "" {
		t.Fatal("another name matched")
	}
}

// An operator device cannot rename on the relay: the role error is what the window shows.
func TestRelayTabRenameNeedsAdmin(t *testing.T) {
	r, _ := worldsRelay(t)
	s, w, id := pairAs(t, r, auth.RoleOperator, nil)
	eventually(t, "the book arrived", func() bool { _, ok := lastBook(w); return ok })
	if _, err := s.RenameRelayWorld(id, wire.WorldsRenameReq{Name: "trek", NewName: "x"}); err == nil || err != ErrNotAdmin {
		t.Fatalf("err %v", err)
	}
}

// Reconnecting an ended tab attaches to a live session of that address the relay holds already,
// and asks the relay to connect only when there is none.
func TestReconnectAttachesToAHeldSession(t *testing.T) {
	r := newRig(t)
	for id, st := range map[string]proto.SessionInfo{
		"old":  {ID: "old", Name: "(unnamed1)", Host: "localhost", Port: 4101, State: proto.StateEnded, EndReason: proto.EndConnectFailed},
		"live": {ID: "live", Name: "(unnamed2)", Host: "localhost", Port: 4101, State: proto.StateConnected},
	} {
		r.e.addSession(id)
		r.e.mu.Lock()
		r.e.sessions[id].info = st
		r.e.mu.Unlock()
	}
	r.e.srv.Reconnect = func(wire.Peer, string) (proto.SessionInfo, error) {
		t.Error("the relay was asked to connect again")
		return proto.SessionInfo{}, wire.Errf(proto.ErrNoSuchSession, "no")
	}
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "Nexus-tailscale", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	q := cfg.Squatters()[0].ID
	eventually(t, "both tabs", func() bool {
		_, a := w.session(Join(q, "old"))
		_, b := w.session(Join(q, "live"))
		return a && b
	})
	in, err := s.ReconnectWorld(Join(q, "old"))
	if err != nil {
		t.Fatal(err)
	}
	if in.ID != Join(q, "live") {
		t.Fatalf("reconnected as %q, want the held session", in.ID)
	}
}
