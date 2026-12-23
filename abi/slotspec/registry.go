// SPDX-License-Identifier: GPL-3.0-or-later

package slotspec

import (
	"errors"
	"sort"
	"time"
)

// Func is a script function: abi.Func has the same method set. CallIn (abi.WorldFunc) is used
// when the function has it, to run in the world of a click.
type Func interface {
	Call(args ...any) (any, error)
}

type worldFunc interface {
	CallIn(world string, args ...any) (any, error)
}

// Rec is one script's entry: what the front end draws (P.View) and what runs when the player
// clicks it. Owner names the script in the registry ("js:<id>", "lua:<name>"); Active reports
// whether it still runs (an entry of a switched-off or closed script is not shown).
type Rec struct {
	Owner string
	// Scope identifies what the owner runs in (a JavaScript realm, a Lua runtime): entries of the same owner name in another scope are another script's.
	Scope  any
	Active func() bool
	P      *Parsed
	// Fns are the callbacks by the numbers in P.Cbs and P.OnEvent (1-based).
	Fns []Func
	// SurfaceWorld and SurfaceOwner name the gfx.sketch surface store keys of a canvas entry's owner.
	SurfaceWorld, SurfaceOwner string
}

// Registry holds every script's slot and window entries, whatever language wrote them. The
// front end reads it (Slots) and clicks it (Run); the table entries put into it. Loop only.
type Registry struct {
	// Notify is told that the slots of a world are another now: at once when the last notice is
	// older than NoticeEvery, else one notice at the end of the window. After and Now are the loop's.
	Notify func(world string)
	After  func(d time.Duration, fn func())
	Now    func() time.Time

	recs map[string]*Rec
	last map[string]time.Time
	wait map[string]bool
}

// NewRegistry makes a registry.
func NewRegistry(notify func(world string), after func(d time.Duration, fn func()), now func() time.Time) *Registry {
	return &Registry{Notify: notify, After: after, Now: now, recs: map[string]*Rec{},
		last: map[string]time.Time{}, wait: map[string]bool{}}
}

func recKey(owner, world, key, id string) string {
	return owner + "\x00" + world + "\x00" + key + "\x00" + id
}

// Changed tells the host that the slots of world are another now.
func (g *Registry) Changed(world string) {
	if g.Notify == nil || g.wait[world] {
		return
	}
	now := g.Now()
	wait := NoticeEvery - now.Sub(g.last[world])
	if wait <= 0 {
		g.last[world] = now
		g.Notify(world)
		return
	}
	g.wait[world] = true
	g.After(wait, func() {
		delete(g.wait, world)
		g.last[world] = g.Now()
		g.Notify(world)
	})
}

// Get returns owner's entry id on target key in world.
func (g *Registry) Get(owner, world, key, id string) *Rec {
	return g.recs[recKey(owner, world, key, id)]
}

// Put adds or replaces an entry.
func (g *Registry) Put(r *Rec) {
	v := r.P.View
	g.recs[recKey(r.Owner, v.World, v.Key(), v.ID)] = r
	g.Changed(v.World)
}

// Remove deletes owner's entry and reports whether it existed.
func (g *Registry) Remove(owner, world, key, id string) bool {
	k := recKey(owner, world, key, id)
	if _, ok := g.recs[k]; !ok {
		return false
	}
	delete(g.recs, k)
	g.Changed(world)
	return true
}

// Drop removes every entry match accepts (its script unloaded).
func (g *Registry) Drop(match func(*Rec) bool) {
	worlds := map[string]bool{}
	for k, r := range g.recs {
		if match(r) {
			worlds[r.P.View.World] = true
			delete(g.recs, k)
		}
	}
	for w := range worlds {
		g.Changed(w)
	}
}

// Count is how many entries owner has on key in world, and how many on windows in world.
func (g *Registry) Count(owner, world, key string) (onKey, onWindows int) {
	for _, r := range g.recs {
		v := r.P.View
		if r.Owner != owner || v.World != world {
			continue
		}
		if v.Key() == key {
			onKey++
		}
		if v.Window != "" {
			onWindows++
		}
	}
	return
}

// Owned lists owner's entries in world; key "" is every target, shell is only the shell slots when
// shellOnly. Sorted by target, then id.
func (g *Registry) Owned(owner, world, key string, shellOnly bool) []Entry {
	out := []Entry{}
	for _, r := range g.recs {
		v := r.P.View
		if r.Owner != owner || v.World != world {
			continue
		}
		if key != "" && v.Key() != key {
			continue
		}
		if shellOnly && v.Slot == "" {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Target != out[j].Target {
			return out[i].Target < out[j].Target
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (g *Registry) shown(r *Rec) bool { return r.Active == nil || r.Active() }

// Slots lists the entries shown in the slots of world (and those for every world), by slot, order,
// package, id.
func (g *Registry) Slots(world string) []Entry {
	out := []Entry{}
	for _, r := range g.recs {
		v := r.P.View
		if !g.shown(r) || !(v.World == world || v.World == AllWorlds) || !(v.Layout != nil || v.Canvas != nil || len(v.Items) > 0) {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.ID < b.ID
	})
	return out
}

// Run runs the callback of a button the player clicked: item is a button's id (an entry of
// buttons) or a layout button's id (then the entry's onEvent gets {id, event: "click"}). Only a
// front end calls it, on the loop, in the scope of a typed line.
func (g *Registry) Run(world, pkg, slot, entry, item string) error {
	var rec *Rec
	for _, r := range g.recs {
		v := r.P.View
		if v.Package == pkg && v.Key() == slot && v.ID == entry && (v.World == world || v.World == AllWorlds) && g.shown(r) {
			rec = r
			if v.World == world {
				break
			}
		}
	}
	if rec == nil {
		return errors.New("no such button")
	}
	call := func(n int, args ...any) error {
		if n < 1 || n > len(rec.Fns) {
			return errors.New("no such button")
		}
		var err error
		if wf, ok := rec.Fns[n-1].(worldFunc); ok {
			_, err = wf.CallIn(world, args...)
		} else {
			_, err = rec.Fns[n-1].Call(args...)
		}
		return err
	}
	p := rec.P
	if p.View.Layout != nil || p.View.Canvas != nil {
		if !p.Buttons[item] || p.OnEvent == 0 {
			return errors.New("no such button")
		}
		return call(p.OnEvent, map[string]any{"id": item, "event": "click"})
	}
	n, ok := p.Cbs[item]
	if !ok {
		return errors.New("no such button")
	}
	for _, it := range p.View.Items {
		if it.ID == item && it.Disabled {
			return errors.New("that button is disabled")
		}
	}
	return call(n)
}

// CanvasBound reports whether a canvas entry shows the surface id of the owner named by the
// surface store (world, owner).
func (g *Registry) CanvasBound(world, owner string, id int) bool {
	for _, r := range g.recs {
		if c := r.P.View.Canvas; c != nil && c.Surface == id && r.SurfaceWorld == world && r.SurfaceOwner == owner && g.shown(r) {
			return true
		}
	}
	return false
}

// CanvasOwner is the surface store key (world, owner) of the entry e's owner: the entry in the
// registry with the same package, world, target and id.
func (g *Registry) CanvasOwner(e Entry) (world, owner string, ok bool) {
	for _, r := range g.recs {
		v := r.P.View
		if v.Package == e.Package && v.World == e.World && v.Key() == e.Key() && v.ID == e.ID && g.shown(r) {
			return r.SurfaceWorld, r.SurfaceOwner, true
		}
	}
	return "", "", false
}
