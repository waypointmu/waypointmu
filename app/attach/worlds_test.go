// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"

	"github.com/waypointmu/waypointmu/app/engine"
)

// testBook is a relay's world book: puts and renames by name, each change told to every window.
type testBook struct {
	host   *remote.WorldsHost
	mu     sync.Mutex
	worlds map[string]wire.RelayWorld
	rev    uint64
}

func (b *testBook) Worlds() wire.WorldsList {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := wire.WorldsList{Rev: b.rev, Groups: []string{"Empty"}}
	for _, w := range b.worlds {
		l.Worlds = append(l.Worlds, w)
	}
	return l
}

func (b *testBook) change(ch wire.WorldsChange) wire.WorldsChange {
	b.rev++
	ch.Rev = b.rev
	return ch
}

func (b *testBook) EditWorld(e remote.WorldEdit) (remote.WorldEditResult, error) {
	b.mu.Lock()
	var ch wire.WorldsChange
	switch e.Op {
	case wire.WorldsOpPut:
		w := e.World
		w.Rev = b.rev + 100
		b.worlds[w.Name] = w
		ch = b.change(wire.WorldsChange{Op: e.Op, Name: w.Name, World: &w, Author: e.Author})
	case wire.WorldsOpRename:
		w := b.worlds[e.Name]
		delete(b.worlds, e.Name)
		w.Name = e.NewName
		b.worlds[w.Name] = w
		ch = b.change(wire.WorldsChange{Op: e.Op, Name: w.Name, OldName: e.Name, World: &w, Author: e.Author})
	case wire.WorldsOpDelete:
		if b.worlds[e.Name].Session != "" {
			b.mu.Unlock()
			return remote.WorldEditResult{}, remote.ErrWorldBusy
		}
		delete(b.worlds, e.Name)
		ch = b.change(wire.WorldsChange{Op: e.Op, Name: e.Name, Author: e.Author})
	}
	b.mu.Unlock()
	b.host.Changed(ch)
	return remote.WorldEditResult{Change: ch}, nil
}

func worldsRelay(t *testing.T) (*rig, *testBook) {
	r := newRig(t)
	r.e.addSession("trek") // the relay holds Trek connected as session "trek"
	b := &testBook{worlds: map[string]wire.RelayWorld{
		"trek": {TFWorld: proto.TFWorld{Name: "trek", Host: "game", Port: "4000", Rev: 1}, Group: "Star Trek", Session: "trek"},
		"dune": {TFWorld: proto.TFWorld{Name: "dune", Host: "dune.example", Port: "2000", Rev: 2}},
	}, rev: 5}
	b.host = &remote.WorldsHost{Book: b, Hub: func() *head.Hub { return r.e.hub }}
	r.e.srv.Worlds = b.host
	return r, b
}

func pairAs(t *testing.T, r *rig, role string, onRenamed func(RelayWorldRenamed)) (*Service, *window, string) {
	t.Helper()
	cfg := &memConfig{}
	w := &window{}
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, AwayQuiet: 100 * time.Millisecond, AwayMax: 2 * time.Second,
		OnRelayWorldRenamed: onRenamed})
	t.Cleanup(s.Close)
	code, _, err := r.as.NewPairingRole(0, role)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Pair(r.host, r.port, "Nexus", code, "")
	if err != nil {
		t.Fatal(err)
	}
	return s, w, cfg.Squatters()[0].ID
}

// lastBook is the newest relay-worlds event the window got.
func lastBook(w *window) (RelayBook, bool) {
	all := w.all("relay-worlds")
	if len(all) == 0 {
		return RelayBook{}, false
	}
	return all[len(all)-1].(RelayBook), true
}

func bookHas(b RelayBook, name string) (wire.RelayWorld, bool) {
	for _, x := range b.Worlds {
		if strings.EqualFold(x.Name, name) {
			return x, true
		}
	}
	return wire.RelayWorld{}, false
}

func TestRelayGroupLiveWorlds(t *testing.T) {
	r, b := worldsRelay(t)
	var mu sync.Mutex
	var renamed []RelayWorldRenamed
	s, w, id := pairAs(t, r, auth.RoleAdmin, func(x RelayWorldRenamed) {
		mu.Lock()
		renamed = append(renamed, x)
		mu.Unlock()
	})

	// the window is told the relay's worlds once the link is up; RelayWorlds answers from that copy
	eventually(t, "the book arrived", func() bool { bk, ok := lastBook(w); return ok && len(bk.Worlds) == 2 })
	bk, err := s.RelayWorlds(id)
	if err != nil {
		t.Fatal(err)
	}
	if bk.Relay != id || bk.Role != auth.RoleAdmin || bk.Rev != 5 || bk.Worlds[0].Name != "dune" ||
		strings.Join(bk.Groups, ",") != "Empty,Star Trek" {
		t.Fatalf("book %+v", bk)
	}

	// an admin's put comes back as a change event, kept in the copy
	ch, err := s.PutRelayWorld(id, wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "arrakis", Host: "a", Port: "1"}, Group: "Sand"}})
	if err != nil || ch.Name != "arrakis" {
		t.Fatalf("put %+v %v", ch, err)
	}
	eventually(t, "the put reached the window", func() bool {
		bk, _ := lastBook(w)
		x, ok := bookHas(bk, "arrakis")
		return ok && x.Group == "Sand" && bk.Rev == 6 && strings.Contains(strings.Join(bk.Groups, ","), "Sand")
	})

	// the relay's own terminal renames Trek: the book, the window and local shortcuts follow
	r.e.loop.Post(1, func() {
		b.mu.Lock()
		t := b.worlds["trek"]
		delete(b.worlds, "trek")
		t.Name = "voyager"
		b.worlds["voyager"] = t
		ch := b.change(wire.WorldsChange{Op: wire.WorldsOpRename, Name: "voyager", OldName: "trek", World: &t})
		b.mu.Unlock()
		b.host.Changed(ch)
	})
	eventually(t, "the rename reached the window", func() bool {
		bk, _ := lastBook(w)
		_, old := bookHas(bk, "trek")
		_, nw := bookHas(bk, "voyager")
		return !old && nw && len(w.all("relay-world-renamed")) == 1
	})
	mu.Lock()
	if len(renamed) != 1 || renamed[0] != (RelayWorldRenamed{Relay: id, From: "trek", To: "voyager"}) {
		t.Fatalf("shortcuts told %+v", renamed)
	}
	mu.Unlock()

	// a connected world cannot be deleted there
	if err := s.DeleteRelayWorld(id, wire.WorldsDeleteReq{Name: "voyager", BaseRev: 1}); err == nil || !strings.Contains(err.Error(), "disconnect it first") {
		t.Fatalf("delete of a connected world: %v", err)
	}

	// opening a world the relay holds connected shows its session; one it does not is connected there
	in, err := s.OpenRelayWorld(id, "voyager")
	if err != nil || in.ID != Join(id, "trek") {
		t.Fatalf("open voyager: %+v %v", in, err)
	}
	if _, err := s.OpenRelayWorld(id, "dune"); err == nil || !strings.Contains(err.Error(), "Nexus") {
		t.Fatalf("open dune (the fake relay refuses connects): %v", err)
	}

	// a missed change (a revision gap) lists again
	r.e.loop.Post(1, func() { b.host.Changed(wire.WorldsChange{Op: wire.WorldsOpDelete, Name: "dune", Rev: 99}) })
	eventually(t, "listed again after a gap", func() bool {
		bk, _ := lastBook(w)
		return bk.Rev == b.Worlds().Rev
	})
}

func TestRelayGroupReadOnlyWithoutAdmin(t *testing.T) {
	r, b := worldsRelay(t)
	s, w, id := pairAs(t, r, auth.RoleOperator, nil)
	eventually(t, "the book arrived", func() bool { _, ok := lastBook(w); return ok })
	if bk, _ := s.RelayWorlds(id); bk.Role != auth.RoleOperator {
		t.Fatalf("role %q", bk.Role)
	}
	_, err := s.PutRelayWorld(id, wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "x", Host: "h", Port: "1"}}})
	if !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("an operator's put: %v", err)
	}
	if err := s.DeleteRelayWorld(id, wire.WorldsDeleteReq{Name: "dune", BaseRev: 2}); !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("an operator's delete: %v", err)
	}
	if len(b.Worlds().Worlds) != 2 {
		t.Fatal("the relay's book changed")
	}
}

// Pairing a relay again (a new code, address or name, from its relay group) keeps its id, so the
// worlds, shortcuts and settings that name it stay its own; a failed attempt leaves it paired. (The
// device key is the device's identity: a relay that knows it accepts it again without a new code.)
func TestPairAgainKeepsTheRelay(t *testing.T) {
	r, _ := worldsRelay(t)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "Nexus", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := cfg.Squatters()[0].ID

	// an address that does not answer: refused, and the relay is still paired as it was
	if _, err := s.Pair("127.0.0.1", 1, "Home", r.code(t), id); err == nil {
		t.Fatal("paired again at an address that does not answer")
	}
	if qs := cfg.Squatters(); len(qs) != 1 || qs[0].ID != id || qs[0].Name != "Nexus" || !qs[0].Paired {
		t.Fatalf("after a failed attempt: %+v", qs)
	}

	_, err = s.Pair(r.host, r.port, "Home", r.code(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if qs := cfg.Squatters(); len(qs) != 1 || qs[0].ID != id || qs[0].Name != "Home" || !qs[0].Paired {
		t.Fatalf("paired again: %+v", qs)
	}
	if _, err := s.Pair(r.host, r.port, "x", "code", "nope"); err == nil {
		t.Fatal("pairing again a relay that is not paired")
	}
}

func TestPairAgainNeedsNoCode(t *testing.T) {
	r, _ := worldsRelay(t)
	cfg := &memConfig{}
	s := newService(t, cfg, &window{})
	_, err := s.Pair(r.host, r.port, "Nexus", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := cfg.Squatters()[0].ID
	_, err = s.Pair(r.host, r.port, "Moved", "", id)
	if err != nil {
		t.Fatal(err)
	}
	if qs := cfg.Squatters(); len(qs) != 1 || qs[0].Name != "Moved" || qs[0].ID != id {
		t.Fatalf("%+v", qs)
	}
}

// A relay's session takes its world's encoding and game type from the relay's book: the input bar
// offers emoji in a UTF-8 world, and the MU* tools follow the game type.
func TestRelaySessionTakesItsWorldsSettings(t *testing.T) {
	r, b := worldsRelay(t)
	b.mu.Lock()
	w := b.worlds["trek"]
	w.GameType = "cobramush"
	b.worlds["trek"] = w
	b.mu.Unlock()
	s, _, id := pairAs(t, r, auth.RoleAdmin, nil)

	session := func() (in engine.SessionInfo) {
		for _, x := range s.Sessions() {
			if x.Via == id {
				in = x
			}
		}
		return in
	}
	eventually(t, "the world's game type", func() bool { return session().GameFamily == "mush" })
	if in := session(); !in.UTF8 || in.Charset != "UTF-8" || in.GameType != "cobramush" {
		t.Fatalf("session %+v", in)
	}

	// a changed world record reaches the open session
	w.Charset, w.GameType = "latin1", ""
	if _, err := s.PutRelayWorld(id, wire.WorldsPutReq{World: w}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new encoding", func() bool { in := session(); return !in.UTF8 && in.Charset == "latin1" && in.GameFamily == "" })
}
