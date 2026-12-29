// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

func withHolder(id string) func(*wire.ServerConfig) {
	return func(c *wire.ServerConfig) { c.HolderID = id }
}

// pairOn pairs a service with the rig as name and returns the relay's id on this device.
func pairOn(t *testing.T, s *Service, r *rig, name, role string) string {
	t.Helper()
	code, _, err := r.as.NewPairingRole(0, role)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := s.Pair(r.host, r.port, name, code, "")
	if err != nil {
		t.Fatal(err)
	}
	return pr.ID
}

func oneSquatter(t *testing.T, cfg *memConfig) string {
	t.Helper()
	sq := cfg.Squatters()
	if len(sq) != 1 {
		t.Fatalf("squatters %+v", sq)
	}
	return sq[0].ID
}

func linkState(s *Service, world string) (LinkInfo, bool) {
	for _, l := range s.Links() {
		if l.LocalWorldID == world {
			return l, true
		}
	}
	return LinkInfo{}, false
}

// Pairing the same relay twice does not make a second entry: the relay's announced holder id finds
// the first, which keeps its sq id (and the address and fingerprint it is reached by now).
func TestPairingTheSameRelayTwiceRelinksByHolderID(t *testing.T) {
	r := newRigWith(t, withHolder("holder-A"))
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	first := pairOn(t, s, r, "home", auth.RoleOperator)
	if got := s.HolderID(first); got != "holder-A" {
		t.Fatalf("holder id %q", got)
	}
	second := pairOn(t, s, r, "home again", auth.RoleOperator)
	_ = second
	if got := oneSquatter(t, cfg); got != first {
		t.Fatalf("the relay is now %q, want its first id %q", got, first)
	}
	if q := cfg.Squatters()[0]; q.Name != "home" || !q.Paired {
		t.Fatalf("entry %+v", q)
	}
	eventually(t, "connected under the first id", func() bool {
		for _, x := range s.List() {
			if x.ID == first && x.State == SqConnected {
				return true
			}
		}
		return false
	})
	if n := len(s.List()); n != 1 {
		t.Fatalf("%d relays listed", n)
	}
}

// A relay that announces no holder id (an older one) is found again by the pinned fingerprint.
func TestPairingTheSameRelayTwiceRelinksByFingerprint(t *testing.T) {
	r := newRig(t)
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	first := pairOn(t, s, r, "home", auth.RoleOperator)
	if s.HolderID(first) != first {
		t.Fatalf("holder id %q before one is announced", s.HolderID(first))
	}
	pairOn(t, s, r, "home", auth.RoleOperator)
	if got := oneSquatter(t, cfg); got != first {
		t.Fatalf("the relay is now %q, want %q", got, first)
	}
}

// Forgetting a relay marks its links broken and keeps them; pairing it again finds the old sq id
// by its holder id and the links work again.
func TestForgetThenPairAgainRelinks(t *testing.T) {
	r := newRigWith(t, withHolder("holder-A"))
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	first := pairOn(t, s, r, "home", auth.RoleOperator)
	if err := s.SetLink("w1", first, "r-trek"); err != nil {
		t.Fatal(err)
	}
	if l, _ := linkState(s, "w1"); l.State != LinkLinked || l.Holder != "holder-A" || l.Relay != first {
		t.Fatalf("link %+v", l)
	}
	if err := s.Remove(first); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Squatters()) != 0 {
		t.Fatal("not forgotten")
	}
	l, ok := linkState(s, "w1")
	if !ok || l.State != LinkBroken || l.Reason != BrokenForgotten || l.RecordID != "r-trek" {
		t.Fatalf("after forget %+v %v", l, ok)
	}
	again := pairOn(t, s, r, "home", auth.RoleOperator)
	_ = again
	if got := oneSquatter(t, cfg); got != first {
		t.Fatalf("re-paired as %q, want its old id %q", got, first)
	}
	if l, _ := linkState(s, "w1"); l.State != LinkLinked || l.Relay != first {
		t.Fatalf("after re-pair %+v", l)
	}
	if rel, rec, ok := s.FollowLink("w1"); !ok || rel != first || rec != "r-trek" {
		t.Fatalf("follow %q %q %v", rel, rec, ok)
	}
}

// A relay with another holder id is another relay, whatever its address.
func TestAnotherHolderIsAnotherRelay(t *testing.T) {
	a := newRigWith(t, withHolder("holder-A"))
	b := newRigWith(t, withHolder("holder-B"))
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	pairOn(t, s, a, "a", auth.RoleOperator)
	pairOn(t, s, b, "b", auth.RoleOperator)
	if n := len(cfg.Squatters()); n != 2 {
		t.Fatalf("%d relays", n)
	}
}

// Links are kept in client-links.json and read again by a new service; a relay that cannot be
// reached shows its links as broken-offline and nothing is deleted.
func TestLinksPersistAndOfflineRelayShowsBrokenOffline(t *testing.T) {
	r := newRigWith(t, withHolder("holder-A"))
	cfg := &memConfig{}
	path := filepath.Join(t.TempDir(), LinksFileName)
	sec := newMemory()
	s := New(Options{Config: cfg, Secrets: sec, Emit: (&window{}).emit, LinksPath: path})
	sq := pairOn(t, s, r, "home", auth.RoleOperator)
	if err := s.SetLink("w1", "holder-A", "r-trek"); err != nil { // by holder id
		t.Fatal(err)
	}
	if err := s.SetLink("w2", sq, "r-trek"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a second world on one record: %v", err)
	}
	s.Close()

	s2 := New(Options{Config: cfg, Secrets: sec, Emit: (&window{}).emit, LinksPath: path})
	t.Cleanup(s2.Close)
	l, ok := linkState(s2, "w1")
	if !ok || l.RecordID != "r-trek" || l.Holder != "holder-A" || l.Relay != sq || l.State != LinkLinked {
		t.Fatalf("reloaded %+v %v", l, ok)
	}
	if !s2.ClearLink("w1") {
		t.Fatal("no link to clear")
	}
	if _, ok := linkState(s2, "w1"); ok {
		t.Fatal("unlinked, still there")
	}
	// back, and the relay goes away
	if err := s2.SetLink("w1", sq, "r-trek"); err != nil {
		t.Fatal(err)
	}
	s2.Start()
	eventually(t, "connected", func() bool { l := s2.List(); return len(l) == 1 && l[0].State == SqConnected })
	r.stop()
	eventually(t, "unreachable", func() bool { return s2.List()[0].State != SqConnected })
	l, _ = linkState(s2, "w1")
	if l.State != LinkBrokenOffline || l.RecordID != "r-trek" {
		t.Fatalf("offline %+v", l)
	}
	if _, _, ok := s2.FollowLink("w1"); !ok {
		t.Fatal("an offline relay's link is not followed any more: it is only shown so")
	}
}

// idsRelay holds the worlds Trek (connected as session "trek") and Dune, with record ids.
func idsRelay(t *testing.T) (*rig, *testBook) {
	t.Helper()
	r := newRigWith(t, withHolder("holder-A"))
	r.e.addSession("trek")
	r.e.mu.Lock()
	r.e.sessions["trek"].info.WorldID = "r-trek"
	r.e.mu.Unlock()
	b := &testBook{worlds: map[string]wire.RelayWorld{
		"trek": {TFWorld: proto.TFWorld{Name: "trek", Host: "game", Port: "4000", Rev: 1}, ID: "r-trek", Session: "trek"},
		"dune": {TFWorld: proto.TFWorld{Name: "dune", Host: "dune.example", Port: "2000", Rev: 2}, ID: "r-dune"},
	}, rev: 5}
	b.host = &remote.WorldsHost{Book: b, Hub: func() *head.Hub { return r.e.hub }}
	r.e.srv.Worlds = b.host
	return r, b
}

// A record deleted on the relay breaks the links to it and keeps them; it is not a deleted world.
func TestRecordDeletedMakesABrokenLinkThatIsKept(t *testing.T) {
	r, _ := idsRelay(t)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	sq := pairOn(t, s, r, "home", auth.RoleAdmin)
	eventually(t, "the book", func() bool { b, ok := lastBook(w); return ok && len(b.Worlds) == 2 && b.Worlds[0].ID != "" })
	if err := s.SetLink("wd", sq, "r-dune"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRelayWorld(sq, wire.WorldsDeleteReq{ID: "r-dune", Name: "dune"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "broken", func() bool { l, _ := linkState(s, "wd"); return l.State == LinkBroken })
	l, _ := linkState(s, "wd")
	if l.Reason != BrokenDeleted || l.RecordID != "r-dune" {
		t.Fatalf("link %+v", l)
	}
	if _, _, ok := s.FollowLink("wd"); ok {
		t.Fatal("a broken link is followed")
	}
}

// The window gets the holder's own record id and the local world as two fields, and a tab that
// reconnects as a new relay session keeps its tab key.
func TestTabKeyIsStableAcrossAReconnect(t *testing.T) {
	for _, linked := range []bool{false, true} {
		r := newRigWith(t, withHolder("holder-A"))
		r.e.addSession("old")
		r.e.mu.Lock()
		r.e.sessions["old"].info = proto.SessionInfo{ID: "old", Name: "Trek", Host: "game", Port: 4000, State: proto.StateEnded,
			EndReason: proto.EndConnectFailed, WorldID: "r-trek"}
		r.e.mu.Unlock()
		r.e.srv.Reconnect = func(wire.Peer, string) (proto.SessionInfo, error) {
			r.e.addSession("new")
			r.e.mu.Lock()
			defer r.e.mu.Unlock()
			r.e.sessions["new"].info = proto.SessionInfo{ID: "new", Name: "Trek", Host: "game", Port: 4000, State: proto.StateConnected, WorldID: "r-trek"}
			return r.e.sessions["new"].info, nil
		}
		cfg := &memConfig{}
		w := &window{}
		s := newService(t, cfg, w)
		sq := pairOn(t, s, r, "home", auth.RoleOperator)
		old := Join(sq, "old")
		eventually(t, "the tab", func() bool { _, ok := w.session(old); return ok })
		world := "r:r-trek"
		if linked {
			if err := s.SetLink("w1", sq, "r-trek"); err != nil {
				t.Fatal(err)
			}
			world = "w:w1"
		}
		v0, _ := s.SessionView(old)
		if v0.RelayWorldID != "r-trek" || v0.WorldID != "" || (linked && v0.LocalWorldID != "w1") || (!linked && v0.LocalWorldID != "") {
			t.Fatalf("linked=%v: old view %+v", linked, v0)
		}
		if want := "holder-A|" + world + "|1"; v0.TabKey != want {
			t.Fatalf("tab key %q, want %q", v0.TabKey, want)
		}
		in, err := s.ReconnectWorld(old)
		if err != nil {
			t.Fatal(err)
		}
		if in.ID == old {
			t.Fatal("the reconnect kept the session id: nothing to prove")
		}
		v1, _ := s.SessionView(in.ID)
		if v1.TabKey != v0.TabKey {
			t.Fatalf("linked=%v: the tab key changed from %q to %q", linked, v0.TabKey, v1.TabKey)
		}
		if len(v1.TabAliases) != 1 || v1.TabAliases[0] != old {
			t.Fatalf("aliases %v, want the old id %q", v1.TabAliases, old)
		}
		if got := s.SessionOfTab(v0.TabKey); got != in.ID {
			t.Fatalf("the tab is now %q, want the live session %q", got, in.ID)
		}
		// the window was told with the fields
		var last SessionView
		for _, d := range w.all("session") {
			if sv := d.(SessionView); sv.ID == in.ID {
				last = sv
			}
		}
		if last.TabKey != v0.TabKey || last.RelayWorldID != "r-trek" {
			t.Fatalf("event %+v", last)
		}
	}
}

// A second live session of one world is ordinal 2; closing the first does not renumber it.
func TestOrdinalsDoNotRenumber(t *testing.T) {
	r := newRigWith(t, withHolder("holder-A"))
	for _, id := range []string{"a", "b"} {
		r.e.addSession(id)
		r.e.mu.Lock()
		r.e.sessions[id].info = proto.SessionInfo{ID: id, Name: "Trek", Host: "game", Port: 4000, State: proto.StateConnected, WorldID: "r-trek"}
		r.e.mu.Unlock()
	}
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	sq := pairOn(t, s, r, "home", auth.RoleOperator)
	eventually(t, "both", func() bool { _, a := w.session(Join(sq, "a")); _, b := w.session(Join(sq, "b")); return a && b })
	va, _ := s.SessionView(Join(sq, "a"))
	vb, _ := s.SessionView(Join(sq, "b"))
	if !strings.HasSuffix(va.TabKey, "|1") || !strings.HasSuffix(vb.TabKey, "|2") || va.TabKey == vb.TabKey {
		t.Fatalf("keys %q %q", va.TabKey, vb.TabKey)
	}
	if err := s.Dismiss(Join(sq, "a")); err != nil {
		t.Fatal(err)
	}
	vb2, _ := s.SessionView(Join(sq, "b"))
	if vb2.TabKey != vb.TabKey {
		t.Fatalf("renumbered: %q -> %q", vb.TabKey, vb2.TabKey)
	}
}

// Opening a world by its record id: the request carries refId, never fresh, unless asked.
func TestConnectRequestCarriesRefIDAndFreshOnlyWhenAsked(t *testing.T) {
	r := newRigWith(t, withHolder("holder-A"))
	var got []wire.ConnectReq
	r.e.connectFn = func(q wire.ConnectReq) (proto.SessionInfo, error) {
		got = append(got, q)
		return proto.SessionInfo{ID: "n", Name: "Dune", Host: "dune.example", Port: 2000, State: proto.StateConnecting, WorldID: q.World.RefID}, nil
	}
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	sq := pairOn(t, s, r, "home", auth.RoleOperator)
	if _, err := s.OpenWorld(sq, proto.World{RefID: "r-dune", Name: "Dune", Host: "dune.example", Port: 2000}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenWorld(sq, proto.World{RefID: "r-dune", Name: "Dune", Host: "dune.example", Port: 2000, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].World.RefID != "r-dune" || got[0].World.Fresh || !got[1].World.Fresh {
		t.Fatalf("requests %+v", got)
	}
}
