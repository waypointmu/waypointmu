// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import (
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// TimerHost schedules timers on the engine loop; *core.Loop satisfies it.
type TimerHost interface {
	After(d time.Duration, fn func()) core.TimerID
	Every(d time.Duration, fn func()) core.TimerID
	Stop(id core.TimerID) bool
}

// TimerDef is a Lua or JS timer (TF's /repeat stays in gtfparser).
type TimerDef struct {
	Owner    Principal
	Lang     string // "lua" | "js"
	World    string
	Name     string
	Group    string
	Interval time.Duration
	Repeat   bool // false: fires once after Interval
	Shots    int  // repeating timers: 0 = unlimited, otherwise firings left
	Enabled  bool // a disabled timer keeps its schedule but skips its firings
	Handler  func()
}

type timer struct {
	def  TimerDef
	core core.TimerID
}

// AddTimer schedules a timer. Its handler runs on the loop under the language's call limits.
func (r *Registry) AddTimer(td TimerDef) (ID, error) {
	if r.host == nil {
		return 0, ErrNoTimers
	}
	if td.Lang == LangTF {
		return 0, ErrTFDefs
	}
	if td.Handler == nil {
		return 0, ErrNoHandler
	}
	if td.Interval <= 0 {
		return 0, ErrBadInterval
	}
	if td.Shots < 0 {
		return 0, ErrBadShots
	}
	r.nextID++
	id := r.nextID
	t := &timer{def: td}
	r.timers[id] = t
	fire := func() { r.fireTimer(id) }
	if td.Repeat {
		t.core = r.host.Every(td.Interval, fire)
	} else {
		t.core = r.host.After(td.Interval, fire)
	}
	return id, nil
}

// RemoveTimer cancels a timer. It reports whether it existed.
func (r *Registry) RemoveTimer(id ID) bool {
	t, ok := r.timers[id]
	if !ok {
		return false
	}
	delete(r.timers, id)
	r.host.Stop(t.core)
	return true
}

func (r *Registry) fireTimer(id ID) {
	t, ok := r.timers[id]
	if !ok {
		return
	}
	if !t.def.Repeat {
		delete(r.timers, id)
	}
	if !t.def.Enabled {
		return
	}
	r.guard.Call(t.def.Lang, Line, t.def.World, t.def.Name, t.def.Handler)
	if t.def.Repeat && t.def.Shots > 0 {
		t.def.Shots--
		if t.def.Shots == 0 {
			r.RemoveTimer(id)
		}
	}
}
