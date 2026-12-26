// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/trigger"
)

// The scripting calls every script has: wpmu.echo, use, stats, line.*, events.*, timer.* and
// triggers.*. One handler each; the engines give what is theirs through Hosts (Echo, Use, Stats,
// Line, Events, Triggers) and Ctx (Timer). Lua also keeps its older forms of the same
// capabilities (wpmu.after, wpmu.timer{...}, wpmu.on, wpmu.trigger{...}): they are its idiom.

// EventBus carries engine and custom events. Calls happen on the loop.
type EventBus interface {
	Subscribe(session, name string, fn func(args ...any)) (cancel func())
	Raise(session, name string, args ...any)
}

// LocalBus is an EventBus kept in memory, for an engine the client gives none.
type LocalBus struct {
	subs map[string]map[int]func(args ...any)
	n    int
}

// NewLocalBus returns an empty LocalBus.
func NewLocalBus() *LocalBus { return &LocalBus{subs: map[string]map[int]func(args ...any){}} }

// Subscribe implements EventBus.
func (b *LocalBus) Subscribe(session, name string, fn func(args ...any)) func() {
	k := session + "\x00" + name
	if b.subs[k] == nil {
		b.subs[k] = map[int]func(args ...any){}
	}
	b.n++
	id := b.n
	b.subs[k][id] = fn
	return func() { delete(b.subs[k], id) }
}

// Raise implements EventBus.
func (b *LocalBus) Raise(session, name string, args ...any) {
	m := b.subs[session+"\x00"+name]
	ids := make([]int, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if fn := m[id]; fn != nil {
			fn(args...)
		}
	}
}

// LineHost is the line a trigger handler is running on (the engine's cursor). Each method says
// whether there is a current line to act on.
type LineHost interface {
	Text() (string, bool)
	Gag() bool
	Replace(text string) bool
}

// TriggerSpec is a trigger or alias a script asked for (wpmu.triggers.add), checked. Options the
// engine understands beyond these stay in Raw.
type TriggerSpec struct {
	Pattern  string
	Style    string // "" is the engine's own: a regex in JS, a Lua pattern or regex in Lua
	Kind     string // "line", "prompt" or "alias"
	Name     string
	Group    string
	Priority int
	Shots    int
	Nocase   bool
	Raw      map[string]any
}

// TriggerHost adds and removes a script's triggers in the engine's own rule table.
type TriggerHost interface {
	Add(spec TriggerSpec, fn Func) (handle int, err error)
	Remove(handle int)
	Enable(handle int, on bool) error
}

func echoText(v any) (any, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case []any, map[string]any:
		return x, nil
	}
	return nil, errors.New("echo: text (a string, or a list of styled spans) expected")
}

func init() {
	Register(
		&Entry{Path: "echo", Kind: Sync, Params: []Param{{Name: "text", Type: "any"}}, Result: "", Effects: true,
			Forms:   map[string]string{"lua": "wpmu.echo(text_or_spans, world)"},
			PermDoc: "none",
			Doc:     "Shows text in the world's output on this computer only (nothing is sent). A list of styled spans {s, fg, bg, b, i, u, ...} is also accepted; Lua may pass a world name as the second argument.",
			Handler: func(c Ctx, a Args) (any, error) {
				v, err := echoText(a.at(0))
				if err != nil {
					return nil, err
				}
				w, err := c.Target(a.Str(1), "echo")
				if err != nil {
					return nil, err
				}
				f := c.Hosts().Echo
				if f == nil {
					return nil, errors.New("this client has no console to write to")
				}
				return nil, f(w, v)
			}},
		&Entry{Path: "use", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}}, Result: "", Effects: true,
			PermDoc: "none (the player is asked for a package that is not installed)",
			Doc:     "Switches on a widget or an available package for the world.",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().Use
				if f == nil {
					return nil, errors.New("this client has no widgets to switch on")
				}
				return nil, f(a.Str(0))
			}},
		&Entry{Path: "stats", Kind: Sync, Result: "object",
			PermDoc: "none",
			Doc:     "Counts this world's triggers, aliases, timers, keys and scripts of the caller's language: {triggers: {total, temp, active, patterns: {total, active}}, aliases, timers, keys, scripts}.",
			Handler: func(c Ctx, a Args) (any, error) {
				var ps trigger.ProfileStats
				if f := c.Hosts().Stats; f != nil {
					ps = f()
				}
				row := func(s trigger.Stats) map[string]any {
					return map[string]any{"total": s.Total, "temp": s.Temp, "active": s.Active}
				}
				tr := row(ps.Triggers)
				tr["patterns"] = map[string]any{"total": ps.Triggers.Patterns, "active": ps.Triggers.ActivePatterns}
				return map[string]any{"triggers": tr, "aliases": row(ps.Aliases), "timers": row(ps.Timers),
					"keys": row(ps.Keys), "scripts": row(ps.Scripts)}, nil
			}},
		&Entry{Path: "line.text", Kind: Sync, Result: "string",
			PermDoc: "none (only valid inside a trigger handler)",
			Doc:     "Returns the current line's text (only inside a trigger handler).",
			Handler: func(c Ctx, _ Args) (any, error) {
				if h := lineOf(c); h != nil {
					if t, ok := h.Text(); ok {
						return t, nil
					}
				}
				return nil, errors.New("no current line (only inside a trigger handler)")
			}},
		&Entry{Path: "line.gag", Kind: Sync, Result: "", Effects: true,
			PermDoc: "none (only valid inside a trigger handler)",
			Doc:     "Hides the current line (only inside a line trigger handler).",
			Handler: func(c Ctx, _ Args) (any, error) {
				if h := lineOf(c); h != nil && h.Gag() {
					return nil, nil
				}
				return nil, errors.New("no current line (only inside a line trigger handler)")
			}},
		&Entry{Path: "line.replace", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}}, Result: "", Effects: true,
			PermDoc: "none (only valid inside a trigger handler)",
			Doc:     "Replaces the text of the current line (only inside a line trigger handler).",
			Handler: func(c Ctx, a Args) (any, error) {
				if h := lineOf(c); h != nil && h.Replace(a.Str(0)) {
					return nil, nil
				}
				return nil, errors.New("no current line (only inside a trigger handler)")
			}},
		&Entry{Path: "line.style", Kind: Sync, Params: []Param{{Name: "attrs", Type: "object", Doc: "What to change: fg and bg (0-255, \"#rrggbb\", or false for the default colour), and b, dim, i, u, st, blink, rev (true or false). What is left out stays as it is."},
			{Name: "start", Type: "number", Optional: true, Doc: "The first character to change, counted from 0; default 0."},
			{Name: "length", Type: "number", Optional: true, Doc: "How many characters; default the rest of the line."}},
			Result: "", Effects: true,
			PermDoc: "none (only valid inside a trigger handler)",
			Doc:     "Recolours the current line, or part of it (only inside a line trigger handler). Positions count characters, the same in Lua and JavaScript.",
			Handler: lineStyle},
		&Entry{Path: "events.on", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none (ui:worlds for the events that name the player's worlds)",
			Doc:     "Calls fn(...args) when the named event is raised (engine events such as gmcp.<Package> and custom ones); returns a handle for events.off.",
			Handler: func(c Ctx, a Args) (any, error) {
				fn, ok := a.at(1).(Func)
				if !ok {
					return nil, errors.New("events.on(name, fn): fn must be a function")
				}
				name := a.Str(0)
				// events that name the player's worlds: for a client-level extension they need ui:worlds
				if strings.HasPrefix(name, "world.") || c.ClientLevel() && (name == "arrangement.changed" || name == "gplus.changed") {
					if !c.ClientLevel() {
						return nil, WrapPermission("world events are for client-level extensions")
					}
					if err := c.Check("ui:worlds"); err != nil {
						return nil, err
					}
				}
				bus := c.Hosts().Events
				if bus == nil {
					return nil, errors.New("events are not available")
				}
				cancel := bus.Subscribe(c.Session(), name, func(ev ...any) { _, _ = fn.Call(ev...) })
				return c.Hold(cancel), nil
			}},
		&Entry{Path: "events.off", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Stops a handler made with events.on.",
			Handler: func(c Ctx, a Args) (any, error) { c.Release(int(a.Num(0))); return nil, nil }},
		&Entry{Path: "events.raise", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "...args", Type: "any", Optional: true}}, Result: "", Effects: true,
			PermDoc: "none",
			Doc:     "Raises a custom event for the world's scripts: every events.on handler of that name runs with the arguments.",
			Handler: func(c Ctx, a Args) (any, error) {
				bus := c.Hosts().Events
				if bus == nil {
					return nil, errors.New("events are not available")
				}
				var rest []any
				if len(a) > 1 {
					var err error
					if rest, err = eventArgs(a[1:]); err != nil {
						return nil, fmt.Errorf("events.raise: %w", err)
					}
				}
				bus.Raise(c.Session(), a.Str(0), rest...)
				return nil, nil
			}},
		&Entry{Path: "timer.after", Kind: Sync, Params: []Param{{Name: "ms", Type: "number"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"}, Effects: true,
			PermDoc: "none",
			Doc:     "Calls fn once after ms milliseconds; returns a handle for timer.cancel. (Lua also has wpmu.after(seconds, fn).)",
			Handler: func(c Ctx, a Args) (any, error) { return startTimer(c, a, false) }},
		&Entry{Path: "timer.every", Kind: Sync, Params: []Param{{Name: "ms", Type: "number"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"}, Effects: true,
			PermDoc: "none",
			Doc:     "Calls fn every ms milliseconds until cancelled; returns a handle for timer.cancel. (Lua also has wpmu.timer{every = seconds, fn = ..., count = ...}.)",
			Handler: func(c Ctx, a Args) (any, error) { return startTimer(c, a, true) }},
		&Entry{Path: "timer.cancel", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Cancels a timer made with timer.after or timer.every.",
			Handler: func(c Ctx, a Args) (any, error) { c.CancelTimer(int(a.Num(0))); return nil, nil }},
		&Entry{Path: "triggers.add", Kind: Sync, Params: []Param{{Name: "spec", Type: "object"}}, Result: "number", Tier: Shaped, Shapes: []string{"options", "callback", "handle"},
			PermDoc: "none (alias triggers need the input permission)",
			Doc:     "Adds a trigger on game lines, or an alias on the player's input: spec {pattern, fn, style, kind (\"line\", \"prompt\" or \"alias\"), name, group, priority, shots, nocase, color, and, delta, fireLength}; returns a handle. The handler's argument is the match in the engine's own form.",
			Handler: func(c Ctx, a Args) (any, error) {
				spec, ok := a.at(0).(map[string]any)
				if !ok {
					return nil, errors.New("add({pattern, fn, ...}): pattern and fn are required")
				}
				fn, ok := spec["fn"].(Func)
				if !ok {
					return nil, errors.New("add({pattern, fn, ...}): pattern and fn are required")
				}
				ts := TriggerSpec{Pattern: mapStr(spec, "pattern"), Style: mapStr(spec, "style"), Kind: mapStr(spec, "kind"), Name: mapStr(spec, "name"),
					Group: mapStr(spec, "group"), Priority: int(mapNum(spec, "priority")), Shots: int(mapNum(spec, "shots")), Raw: spec}
				ts.Nocase, _ = spec["nocase"].(bool)
				switch ts.Kind {
				case "":
					ts.Kind = "line"
				case "line", "prompt", "alias":
				default:
					return nil, fmt.Errorf("unknown trigger kind %q", ts.Kind)
				}
				h := c.Hosts().Triggers
				if h == nil {
					return nil, errors.New("triggers are not available")
				}
				return h.Add(ts, fn)
			}},
		&Entry{Path: "triggers.remove", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Removes a trigger made with triggers.add.",
			Handler: func(c Ctx, a Args) (any, error) {
				if h := c.Hosts().Triggers; h != nil {
					h.Remove(int(a.Num(0)))
				}
				return nil, nil
			}},
		&Entry{Path: "triggers.enable", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}, {Name: "on", Type: "boolean"}}, Result: "",
			PermDoc: "none",
			Doc:     "Switches a trigger on or off.",
			Handler: func(c Ctx, a Args) (any, error) {
				h := c.Hosts().Triggers
				if h == nil {
					return nil, errors.New("no such trigger")
				}
				on, _ := a.Bool(1)
				return nil, h.Enable(int(a.Num(0)), on)
			}},
	)
}

func lineOf(c Ctx) LineHost {
	if f := c.Hosts().Line; f != nil {
		return f()
	}
	return nil
}

func startTimer(c Ctx, a Args, every bool) (any, error) {
	fn, ok := a.at(1).(Func)
	if !ok {
		return nil, errors.New("timer: fn must be a function")
	}
	ms := a.Num(0)
	if ms != ms || ms < 0 {
		ms = 0
	}
	return c.Timer(time.Duration(ms*float64(time.Millisecond)), every, fn)
}
