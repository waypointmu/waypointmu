// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"time"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// The engine's side of the scripting entries (abi/scripts.go).

func (c luaCtx) Target(named, what string) (string, error) {
	w := named
	if w == "" {
		w = c.r.cur.world
	}
	if w == "" {
		return "", errors.New("no current world (pass a world name)")
	}
	return w, c.r.checkTarget(w)
}

func (c luaCtx) Timer(d time.Duration, repeat bool, fn abi.Func) (int, error) {
	f, ok := fn.(luaFunc)
	if !ok {
		return 0, errors.New("timer: fn must be a function")
	}
	r := c.r
	if d < r.opts.MinTimerInterval {
		return 0, errors.New("timer interval must be at least " + r.opts.MinTimerInterval.String())
	}
	if len(r.timers) >= r.opts.MaxTimers {
		return 0, errors.New("too many timers")
	}
	r.nextID++
	left := -1
	if !repeat {
		left = 1
	}
	tr := &timerRec{id: r.nextID, owner: c.so.name, world: r.cur.world, fn: f.fn, every: d, left: left}
	r.timers[tr.id] = tr
	r.arm(tr)
	return tr.id, nil
}

func (c luaCtx) CancelTimer(h int) bool {
	if _, ok := c.r.timers[h]; !ok {
		return false
	}
	return c.r.remove(h)
}

// luaLine is the line a handler is running on.
type luaLine struct{ st *lineState }

func (l luaLine) Text() (string, bool) { return l.st.text, true }
func (l luaLine) Gag() bool            { l.st.gag = true; return true }
func (l luaLine) Replace(text string) bool {
	l.st.setSpans([]proto.Span{{S: text}})
	return true
}

// Spans implements abi.LineStyler.
func (l luaLine) Spans() ([]proto.Span, bool) { return l.st.spans, true }

// SetSpans implements abi.LineStyler.
func (l luaLine) SetSpans(sp []proto.Span) bool { l.st.setSpans(sp); return true }

// luaTriggers is the script's own triggers in the runtime's rule table.
type luaTriggers struct {
	r  *Runtime
	so *scriptEnv
}

func (t luaTriggers) Add(spec abi.TriggerSpec, fn abi.Func) (int, error) {
	f, ok := fn.(luaFunc)
	if !ok {
		return 0, errors.New("add({pattern, fn, ...}): pattern and fn are required")
	}
	L := t.r.L
	tbl := L.NewTable()
	for k, v := range spec.Raw { // the Lua-only options (gag, fg, bg, hilite, world, color, and ...) pass through
		if k != "fn" && k != "pattern" && k != "style" && k != "kind" && k != "nocase" {
			tbl.RawSetString(k, toLua(L, v))
		}
	}
	tbl.RawSetString("match", glua.LString(spec.Pattern))
	tbl.RawSetString("regex", glua.LBool(spec.Style == "regex"))
	tbl.RawSetString("icase", glua.LBool(spec.Nocase))
	tbl.RawSetString("fn", f.fn)
	kind := kTrigger
	if spec.Kind == "alias" {
		kind = kAlias
	}
	id := t.r.patternFromTable(L, t.so, kind, tbl)
	if id == 0 {
		return 0, errors.New("not while replaying")
	}
	return id, nil
}

func (t luaTriggers) Remove(h int) { t.r.remove(h) }

func (t luaTriggers) Enable(h int, on bool) error {
	for _, ru := range t.r.rules {
		if ru.id == h {
			ru.off = !on
			return nil
		}
	}
	return errors.New("no such trigger")
}

// scriptHosts fills the scripting services of Hosts.
func (c luaCtx) scriptHosts(h *abi.Hosts) {
	r := c.r
	h.Echo = func(world string, text any) error {
		spans, err := spansFromLua(toLua(r.L, text))
		if err != nil {
			return &abi.ArgError{Arg: 0, Msg: err.Error()}
		}
		r.host.Echo(world, spans)
		return nil
	}
	if v, ok := useFns.Load(r); ok {
		h.Use = func(id string) error { return v.(UseFunc)(r.cur.world, c.so.name, c.PlayerScript(), id) }
	}
	h.Stats = r.Stats
	h.Line = func() abi.LineHost {
		if r.line == nil {
			return nil
		}
		return luaLine{r.line}
	}
	if r.bus == nil {
		if r.opts.Events != nil {
			r.bus = r.opts.Events
		} else {
			r.bus = abi.NewLocalBus()
		}
	}
	h.Events = r.bus
	h.Triggers = luaTriggers{r, c.so}
}
