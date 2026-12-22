// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/gfx"
)

// The canvas content form (api_target.go) shows a package's gfx.sketch surface on screen. The
// surface's frames reach the head through Options.Surface; this gate sits in front of it and
//
//   - passes the frames of surfaces no canvas item shows on as they come (the sink may ignore them),
//   - lets at most about 30 frames a second through per surface, the newest one last (a head that
//     is behind drops the older ones),
//   - keeps the last frame (gfx.Surface.Last) for a head that binds the canvas later: the host asks
//     Runtimes.SurfaceFrame when the slots change.

type surfKey struct {
	world, owner string
	id           gfx.SurfaceID
}

type frameGate struct {
	rs      *Runtimes
	inner   gfx.Sink
	last    map[surfKey]time.Time
	pending map[surfKey][]byte
}

func newFrameGate(rs *Runtimes, inner gfx.Sink) gfx.Sink {
	if inner == nil {
		return nil
	}
	return &frameGate{rs: rs, inner: inner, last: map[surfKey]time.Time{}, pending: map[surfKey][]byte{}}
}

func (g *frameGate) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	if !g.rs.canvasBound(world, owner, int(id)) {
		g.inner.Present(world, owner, id, list) // not shown on screen: the sink decides (headless heads, tests)
		return
	}
	k := surfKey{world, owner, id}
	now := g.rs.o.Loop.Clock().Now()
	wait := canvasFrameEvery*time.Millisecond - now.Sub(g.last[k])
	if wait <= 0 {
		g.last[k] = now
		delete(g.pending, k)
		g.inner.Present(world, owner, id, list)
		return
	}
	_, waiting := g.pending[k]
	g.pending[k] = list
	if waiting {
		return // the timer already set sends the newest
	}
	g.rs.o.Loop.After(wait, func() {
		l, ok := g.pending[k]
		if !ok {
			return
		}
		delete(g.pending, k)
		g.last[k] = g.rs.o.Loop.Clock().Now()
		g.inner.Present(world, owner, id, l)
	})
}

func (g *frameGate) Clear(world, owner string, id gfx.SurfaceID) {
	k := surfKey{world, owner, id}
	delete(g.pending, k)
	delete(g.last, k)
	g.inner.Clear(world, owner, id)
}

// canvasBound reports whether a canvas item of a realm owning the surface shows it.
// CanvasBound reports whether a canvas item shows the surface (a gfx.Sink's owner name and id).
func (rs *Runtimes) CanvasBound(world, owner string, id int) bool {
	return rs.canvasBound(world, owner, id)
}

func (rs *Runtimes) canvasBound(world, owner string, id int) bool {
	for _, rt := range rs.worlds {
		for _, r := range rt.realms {
			if w, o := gfxOwner(r); w != world || o != owner {
				continue
			}
			for _, e := range r.bars {
				if e.view.Canvas != nil && e.view.Canvas.Surface == id {
					return true
				}
			}
		}
	}
	return false
}

// SurfaceOwnerPackage is the package id in the surface owner name a gfx.Sink gets ("js\x00<id>").
func SurfaceOwnerPackage(owner string) string {
	if i := strings.LastIndex(owner, "\x00"); i >= 0 {
		return owner[i+1:]
	}
	return owner
}

// CanvasFrame is the latest presented frame of the surface a canvas entry shows (nil: none yet).
// Loop only.
func (rs *Runtimes) CanvasFrame(e SlotEntry) []byte {
	if e.Canvas == nil {
		return nil
	}
	for _, key := range []string{e.World, ""} {
		rt := rs.worlds[key]
		if rt == nil {
			continue
		}
		if r := rt.realms[e.Package]; r != nil && !r.closed {
			w, o := gfxOwner(r)
			if s, err := rs.surfaces.Lookup(w, o, gfx.SurfaceID(e.Canvas.Surface)); err == nil {
				return s.Last()
			}
		}
	}
	return nil
}
