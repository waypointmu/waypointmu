// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"sync"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// fakeBook is a world book on the fake engine's loop: it applies edits with the same base-revision
// rule a relay uses and reports each change through the host before it returns.
type fakeBook struct {
	host   *WorldsHost
	mu     sync.Mutex
	worlds map[string]wire.RelayWorld
	order  []string
	rev    uint64 // the book's
	wrev   uint64 // the last world revision handed out
	busy   map[string]bool
	edits  []WorldEdit
}

func (b *fakeBook) Worlds() wire.WorldsList {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := wire.WorldsList{Rev: b.rev, Groups: []string{"Trek", "Empty"}}
	for _, n := range b.order {
		l.Worlds = append(l.Worlds, b.worlds[n])
	}
	return l
}

func (b *fakeBook) EditWorld(e WorldEdit) (WorldEditResult, error) {
	b.mu.Lock()
	b.edits = append(b.edits, e)
	cur, exists := b.worlds[e.Name]
	conflict := func() error {
		if !exists {
			return &WorldConflict{}
		}
		c := cur
		return &WorldConflict{Current: &c}
	}
	var ch wire.WorldsChange
	switch e.Op {
	case wire.WorldsOpPut:
		if exists != (e.BaseRev != 0) || exists && cur.Rev != e.BaseRev {
			b.mu.Unlock()
			return WorldEditResult{}, conflict()
		}
		b.wrev++
		w := e.World
		w.Rev, w.PassSet = b.wrev, e.Password != "" || (cur.PassSet && !e.ClearPassword)
		if !exists {
			b.order = append(b.order, w.Name)
		}
		b.worlds[w.Name] = w
		ch = wire.WorldsChange{Op: wire.WorldsOpPut, Name: w.Name, World: &w, Created: !exists}
	case wire.WorldsOpRename, wire.WorldsOpDelete:
		switch {
		case !exists:
			b.mu.Unlock()
			return WorldEditResult{}, ErrWorldNotFound
		case cur.Rev != e.BaseRev:
			b.mu.Unlock()
			return WorldEditResult{}, conflict()
		case e.Op == wire.WorldsOpDelete && b.busy[e.Name]:
			b.mu.Unlock()
			return WorldEditResult{}, ErrWorldBusy
		}
		if _, taken := b.worlds[e.NewName]; e.Op == wire.WorldsOpRename && taken {
			b.mu.Unlock()
			return WorldEditResult{}, ErrWorldExists
		}
		delete(b.worlds, e.Name)
		for i, n := range b.order {
			if n == e.Name {
				b.order = append(b.order[:i], b.order[i+1:]...)
				break
			}
		}
		ch = wire.WorldsChange{Op: wire.WorldsOpDelete, Name: e.Name}
		if e.Op == wire.WorldsOpRename {
			b.wrev++
			cur.Name, cur.Rev = e.NewName, b.wrev
			b.worlds[cur.Name] = cur
			b.order = append(b.order, cur.Name)
			ch = wire.WorldsChange{Op: wire.WorldsOpRename, Name: cur.Name, OldName: e.Name, World: &cur}
		}
	}
	b.rev++
	ch.Rev, ch.Author = b.rev, e.Author
	b.mu.Unlock()
	b.host.Changed(ch)
	return WorldEditResult{Change: ch, Saved: e.Save}, nil
}

func worldsRig(t *testing.T) (*rig, *fakeBook) {
	r := newRig(t, false, nil)
	b := &fakeBook{worlds: map[string]wire.RelayWorld{}, busy: map[string]bool{}}
	b.worlds["Trek"] = wire.RelayWorld{TFWorld: proto.TFWorld{Name: "Trek", Host: "trek.example", Port: "1701", Rev: 1},
		Group: "Trek", GameType: "mush", Session: "s1"}
	b.order, b.wrev, b.rev = []string{"Trek"}, 1, 7
	b.busy["Trek"] = true
	b.host = &WorldsHost{Book: b, Hub: func() *head.Hub { return r.e.hub }}
	r.e.srv.Worlds = b.host
	r.e.addSession("s1")
	return r, b
}

func worldChanges(rec *recorder) []WorldsChanged {
	var out []WorldsChanged
	for _, m := range rec.all() {
		if c, ok := m.Payload.(WorldsChanged); ok && c.Op != wire.WorldsOpReset {
			out = append(out, c)
		}
	}
	return out
}

func resets(rec *recorder) int {
	n := 0
	for _, m := range rec.all() {
		if c, ok := m.Payload.(WorldsChanged); ok && c.Op == wire.WorldsOpReset {
			n++
		}
	}
	return n
}

func TestWorldsNotServedWithoutABook(t *testing.T) {
	r := newRig(t, false, nil)
	rec := &recorder{}
	l := r.link(t, rec, wire.RoleAdmin, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatWorlds) {
		t.Fatal("worlds agreed by an engine without a world book")
	}
	if _, err := l.Worlds(ctx5(t)); !errors.Is(err, ErrNoWorlds) {
		t.Fatalf("err %v", err)
	}
	if resets(rec) != 0 {
		t.Fatal("a reset was delivered without the feature")
	}
}

func TestWorldsListForEveryRole(t *testing.T) {
	r, _ := worldsRig(t)
	for _, role := range []string{wire.RoleViewer, wire.RoleOperator, wire.RoleAdmin} {
		rec := &recorder{}
		l := r.link(t, rec, role, nil)
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
		if resets(rec) != 1 {
			t.Fatalf("%s: a new connection should deliver one reset, got %d", role, resets(rec))
		}
		lst, err := l.Worlds(ctx5(t))
		if err != nil {
			t.Fatal(err)
		}
		if lst.Role != role || lst.Rev != 7 || len(lst.Worlds) != 1 || len(lst.Groups) != 2 {
			t.Fatalf("%s: list %+v", role, lst)
		}
		w := lst.Worlds[0]
		if w.Name != "Trek" || w.Group != "Trek" || w.GameType != "mush" || w.Session != "s1" || w.Rev != 1 {
			t.Fatalf("%s: world %+v", role, w)
		}
	}
}

func TestWorldsEditsNeedAdmin(t *testing.T) {
	r, b := worldsRig(t)
	for _, role := range []string{wire.RoleViewer, wire.RoleOperator} {
		l := r.link(t, &recorder{}, role, nil)
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
		_, err := l.PutWorld(ctx5(t), wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "New"}}})
		if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrForbidden {
			t.Fatalf("%s put: %v", role, err)
		}
		_, err = l.RenameWorld(ctx5(t), wire.WorldsRenameReq{Name: "Trek", NewName: "T2", BaseRev: 1})
		if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrForbidden {
			t.Fatalf("%s rename: %v", role, err)
		}
		_, err = l.DeleteWorld(ctx5(t), wire.WorldsDeleteReq{Name: "Trek", BaseRev: 1})
		if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrForbidden {
			t.Fatalf("%s delete: %v", role, err)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.edits) != 0 {
		t.Fatalf("the book saw %d edits from non-admins", len(b.edits))
	}
}

func TestWorldsEditBroadcastsBeforeAnswering(t *testing.T) {
	r, b := worldsRig(t)
	adm, view := &recorder{}, &recorder{}
	la := r.link(t, adm, wire.RoleAdmin, func(c *LinkConfig) { c.DeviceName = "laptop" })
	lv := r.link(t, view, wire.RoleViewer, nil)
	for _, l := range []*Link{la, lv} {
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
	}

	// add: the requester's sink already has the change when the answer arrives
	res, err := la.PutWorld(ctx5(t), wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "Dune", Host: "dune.example", Port: "2000",
		Rev: 99, PassSet: true, MFile: ""}, Group: "Sand", GameType: "mud", Session: "x"}, Password: "pw", Save: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Change == nil || res.Change.Op != wire.WorldsOpPut || !res.Change.Created || res.Change.Rev != 8 || res.Change.Author != "laptop" || !res.Saved {
		t.Fatalf("answer %+v", res)
	}
	got := worldChanges(adm)
	if len(got) != 1 || got[0].Name != "Dune" || got[0].World == nil || got[0].World.Group != "Sand" {
		t.Fatalf("requester's changes when the answer came: %+v", got)
	}
	eventually(t, "the viewer heard the change", func() bool { return len(worldChanges(view)) == 1 })
	b.mu.Lock()
	e := b.edits[0]
	b.mu.Unlock()
	if e.World.Session != "" || e.World.Rev != 0 || e.World.PassSet || e.Password != "pw" || !e.Save || e.Author != "laptop" {
		t.Fatalf("edit as the book saw it: %+v", e)
	}

	// a stale base revision: conflict with the current record
	_, err = la.PutWorld(ctx5(t), wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "Dune", Host: "h", Port: "1"}}, BaseRev: 1})
	wc, ok := errors.AsType[*WorldConflict](err)
	if !ok || wc.Current == nil || wc.Current.Host != "dune.example" {
		t.Fatalf("stale put: %v", err)
	}
	// adding a world that exists (base 0) is a conflict too
	if _, err := la.PutWorld(ctx5(t), wire.WorldsPutReq{World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "Trek"}}}); !errors.As(err, &wc) {
		t.Fatalf("put over an existing world: %v", err)
	}

	// rename, then delete; a connected world cannot be deleted
	res, err = la.RenameWorld(ctx5(t), wire.WorldsRenameReq{Name: "Trek", NewName: "Voyager", BaseRev: 1})
	if err != nil || res.Change.OldName != "Trek" || res.Change.Name != "Voyager" || res.Change.World.Session != "s1" {
		t.Fatalf("rename %+v %v", res, err)
	}
	if _, err := la.DeleteWorld(ctx5(t), wire.WorldsDeleteReq{Name: "Voyager", BaseRev: res.Change.World.Rev}); err != nil {
		t.Fatalf("delete of the renamed world (not busy under its new name in the fake): %v", err)
	}
	b.mu.Lock()
	b.busy["Dune"] = true
	b.mu.Unlock()
	_, err = la.DeleteWorld(ctx5(t), wire.WorldsDeleteReq{Name: "Dune", BaseRev: 2})
	if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrBusy {
		t.Fatalf("delete of a connected world: %v", err)
	}
	_, err = la.DeleteWorld(ctx5(t), wire.WorldsDeleteReq{Name: "Nowhere"})
	if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != wire.ErrWorldNotFound {
		t.Fatalf("delete of no world: %v", err)
	}
	eventually(t, "the viewer heard every change in order", func() bool { return len(worldChanges(view)) == 3 })
	v := worldChanges(view)
	if v[1].Op != wire.WorldsOpRename || v[2].Op != wire.WorldsOpDelete || v[2].Rev != v[0].Rev+2 {
		t.Fatalf("viewer's changes %+v", v)
	}
	eventually(t, "the requester's broadcasts arrived", func() bool { return len(worldChanges(adm)) >= 3 })
	if a := worldChanges(adm); len(a) != 3 {
		t.Fatalf("the requester got each change once (answer and broadcast carry it): %+v", a)
	}
}

func TestWorldsRelayChangesReachEveryDisplay(t *testing.T) {
	r, b := worldsRig(t)
	rec := &recorder{}
	l := r.link(t, rec, wire.RoleViewer, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	// the relay's own terminal renamed a world: no author given means the relay itself
	r.e.on(func() {
		b.host.Changed(wire.WorldsChange{Op: wire.WorldsOpRename, Name: "Voyager", OldName: "Trek", Rev: 8})
	})
	eventually(t, "the change arrived", func() bool { return len(worldChanges(rec)) == 1 })
	c := worldChanges(rec)[0]
	if c.Author != "local" || c.OldName != "Trek" || c.Rev != 8 {
		t.Fatalf("change %+v", c)
	}
}

func TestWorldsBadRequests(t *testing.T) {
	r, _ := worldsRig(t)
	l := r.link(t, &recorder{}, wire.RoleAdmin, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	for name, req := range map[string]wire.WorldsPutReq{
		"no name":    {},
		"macro file": {World: wire.RelayWorld{TFWorld: proto.TFWorld{Name: "X", MFile: "evil.tf"}}},
	} {
		_, err := l.PutWorld(ctx5(t), req)
		if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrBadRequest {
			t.Fatalf("%s: %v", name, err)
		}
	}
	_, err := l.RenameWorld(ctx5(t), wire.WorldsRenameReq{Name: "Trek"})
	if pe, ok := errors.AsType[*wire.ProtoError](err); !ok || pe.Code != proto.ErrBadRequest {
		t.Fatalf("rename without a new name: %v", err)
	}
}
