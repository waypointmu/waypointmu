// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// idBook resolves an edit addressed by record id to the name the fake book keys on.
type idBook struct{ *fakeBook }

func (b idBook) EditWorld(e WorldEdit) (WorldEditResult, error) {
	if e.ID != "" {
		b.mu.Lock()
		for n, w := range b.worlds {
			if w.ID == e.ID {
				e.Name = n
			}
		}
		b.mu.Unlock()
	}
	return b.fakeBook.EditWorld(e)
}

func withoutWorldIDs() []string {
	return slices.DeleteFunc(slices.Clone(AllFeatures), func(f string) bool { return f == FeatWorldIDs })
}

func TestWorldIDsAndHolderID(t *testing.T) {
	r := newRig(t, false, func(c *wire.ServerConfig) { c.HolderID = "holder-9" })
	b := &fakeBook{worlds: map[string]wire.RelayWorld{}, busy: map[string]bool{}}
	b.worlds["Trek"] = wire.RelayWorld{TFWorld: proto.TFWorld{Name: "Trek", Host: "trek.example", Port: "1701", Rev: 1}, ID: "r-trek"}
	b.order, b.wrev, b.rev = []string{"Trek"}, 1, 7
	ib := idBook{b}
	b.host = &WorldsHost{Book: ib, Hub: func() *head.Hub { return r.e.hub }}
	r.e.srv.Worlds = b.host

	// a display that agreed worldids: ids in the list, rename by id alone
	la := r.link(t, &recorder{}, wire.RoleAdmin, nil)
	if err := la.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if la.Info().HolderID != "holder-9" {
		t.Fatalf("link info holder id %q", la.Info().HolderID)
	}
	lst, err := la.Worlds(ctx5(t))
	if err != nil || lst.Worlds[0].ID != "r-trek" {
		t.Fatalf("list %+v %v", lst, err)
	}
	res, err := la.RenameWorld(ctx5(t), wire.WorldsRenameReq{ID: "r-trek", NewName: "Voyager", BaseRev: 1})
	if err != nil || res.Change.Name != "Voyager" || res.Change.World.ID != "r-trek" {
		t.Fatalf("rename by id: %+v %v", res, err)
	}

	// a display that did not: no ids in its list, and its id in a request is dropped by the link
	old := r.link(t, &recorder{}, wire.RoleAdmin, func(c *LinkConfig) { c.Features = withoutWorldIDs() })
	if err := old.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if old.Has(FeatWorldIDs) {
		t.Fatal("worldids agreed though not offered")
	}
	lst, err = old.Worlds(ctx5(t))
	if err != nil || lst.Worlds[0].ID != "" || lst.Worlds[0].Name != "Voyager" {
		t.Fatalf("old display list %+v %v", lst, err)
	}
	res, err = old.RenameWorld(ctx5(t), wire.WorldsRenameReq{ID: "r-trek", Name: "Voyager", NewName: "Trek", BaseRev: res.Change.World.Rev})
	if err != nil || res.Change.Name != "Trek" || res.Change.ID != "" || res.Change.World.ID != "" {
		t.Fatalf("rename by name: %+v %v", res, err)
	}
	b.mu.Lock()
	last := b.edits[len(b.edits)-1]
	b.mu.Unlock()
	if last.ID != "" {
		t.Fatalf("the engine saw an id from a display that did not agree: %+v", last)
	}
}

func TestHolderIDAbsentWhenNotSet(t *testing.T) {
	r := newRig(t, false, nil)
	l := r.link(t, &recorder{}, wire.RoleAdmin, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Info().HolderID != "" {
		t.Fatalf("holder id %q", l.Info().HolderID)
	}
}
