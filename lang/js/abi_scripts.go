// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/trigger"
)

// The engine's side of the scripting entries (abi/scripts.go): what a call needs from the realm.

func (c jsCtx) Target(named, what string) (string, error) {
	if named == "" {
		return c.r.rt.world, nil
	}
	return abi.ResolveWorld(c, named, what)
}

func (c jsCtx) Timer(d time.Duration, repeat bool, fn abi.Func) (int, error) {
	f, ok := fn.(jsFunc)
	if !ok {
		return 0, errors.New("timer: fn must be a function")
	}
	h, err := c.r.timer(f.cb, d, repeat)
	if err != nil {
		return 0, err
	}
	return h.(int), nil
}

func (c jsCtx) CancelTimer(h int) bool {
	_, ok := c.r.timers[h]
	c.r.cancelTimer(h)
	return ok
}

// jsLine is the line a trigger handler runs on: the trigger's cursor, or the input line of an alias.
type jsLine struct{ c *trigger.Context }

func (l jsLine) Text() (string, bool) {
	if l.c.Input != nil {
		return *l.c.Input, true
	}
	return l.c.Cursor.Text(), true
}

func (l jsLine) Gag() bool {
	if l.c.Cursor == nil {
		return false
	}
	l.c.Cursor.Gag()
	return true
}

func (l jsLine) Replace(text string) bool {
	if l.c.Input != nil {
		*l.c.Input = text
		return true
	}
	l.c.Cursor.Replace(text)
	return true
}

// Spans implements abi.LineStyler: a typed line (an alias) and a text-only cursor have none.
func (l jsLine) Spans() ([]proto.Span, bool) {
	if s, ok := l.c.Cursor.(styledCursor); ok && l.c.Input == nil {
		return s.Spans(), true
	}
	return nil, false
}

// SetSpans implements abi.LineStyler.
func (l jsLine) SetSpans(sp []proto.Span) bool {
	s, ok := l.c.Cursor.(styledCursor)
	if ok && l.c.Input == nil {
		s.SetSpans(sp)
		return true
	}
	return false
}

// styledCursor is a line cursor with styled spans (the clients' and the headless host's).
type styledCursor interface {
	Spans() []proto.Span
	SetSpans([]proto.Span)
}

// jsTriggers is the realm's own triggers in the engine's registry.
type jsTriggers struct{ r *Realm }

func (t jsTriggers) Add(spec abi.TriggerSpec, fn abi.Func) (int, error) {
	f, ok := fn.(jsFunc)
	if !ok {
		return 0, errors.New("add({pattern, fn, ...}): pattern and fn are required")
	}
	raw := map[string]any{}
	for k, v := range spec.Raw {
		if k != "fn" {
			raw[k] = v
		}
	}
	b, _ := json.Marshal(raw)
	h, err := t.r.addTrigger(spec, b, f.cb)
	if err != nil {
		return 0, err
	}
	return h.(int), nil
}

func (t jsTriggers) Remove(h int) {
	if id, ok := t.r.defs[h]; ok && t.r.rt.rs.o.Triggers != nil {
		t.r.rt.rs.o.Triggers.Remove(id)
	}
	delete(t.r.defs, h)
}

func (t jsTriggers) Enable(h int, on bool) error {
	id, ok := t.r.defs[h]
	if !ok || t.r.rt.rs.o.Triggers == nil {
		return errors.New("no such trigger")
	}
	return t.r.rt.rs.o.Triggers.Enable(id, on)
}

// spansText is the plain text of an echo argument: a string, or the "s" of each styled span.
func spansText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		s, _ := x["s"].(string)
		return s
	case []any:
		var b strings.Builder
		for _, e := range x {
			b.WriteString(spansText(e))
		}
		return b.String()
	}
	return ""
}

// scriptHosts fills the scripting services of Hosts.
func (r *Realm) scriptHosts(h *abi.Hosts) {
	o := r.rt.rs.o
	if o.Echo != nil {
		h.Echo = func(world string, text any) error { o.Echo(world, spansText(text)); return nil }
	}
	if o.Use != nil {
		h.Use = func(id string) error { return o.Use(r.rt.world, r.owner, id) }
	}
	if o.Triggers != nil {
		h.Stats = func() trigger.ProfileStats { return o.Triggers.Stats(r.rt.world, trigger.LangJS) }
	}
	h.Line = func() abi.LineHost {
		if r.cur == nil {
			return nil
		}
		return jsLine{r.cur}
	}
	h.Events = r.rt.rs.bus
	h.Triggers = jsTriggers{r}
}
