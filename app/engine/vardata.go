// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/tfe"
)

// vardata.go: the engine's central item registry and event bus (design note 34). An item is a
// named piece of engine data. The global items are the TinyFugue variables (topic "var.<name>",
// seen as wpmu.vars.<name>); the world items belong to one world (topic "world.<id>.var.<name>",
// seen as wpmu.worldvars.<id>.<name>, <id> being the world's canonical key from resolveWorld).
// A subscriber names a topic, or a prefix ending in "*", and is told each time a matching item
// changes, however it changed (/set, /wrap, a script, a startup file, a shell). Setting an item to
// the value it has is not a change and tells no one.
//
// Subscribers run on the engine loop, so a callback must not block: it hands the value to its own
// goroutine or queue.

// ItemEvent is one change to an item.
type ItemEvent struct {
	Topic string // "var.wrapsize" or "world.trek.var.hp"
	Name  string // the item's name inside its scope
	World string // the world key of a world item; "" for a global one
	Value VarValue
	Old   VarValue
}

// VarSub is one subscription; cancel it with Unsubscribe.
type VarSub struct {
	id      int
	pattern string // a variable name (legacy), or a topic pattern when topic is set
	topic   bool   // pattern is a topic, and fn2 is the callback
	fn      func(name, value string)
	fn2     func(ItemEvent)
}

type varBus struct {
	subs   []*VarSub
	next   int
	worlds map[string]map[string]VarValue // world key -> item name -> value
	decl   map[string]VarKind             // topic -> the kind a set must have
	in     *tfe.Interp                    // knows the types of TinyFugue's special variables
}

// matchVar reports whether name is selected by pattern: an exact name, or a prefix with a trailing "*".
func matchVar(pattern, name string) bool {
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == name
}

func globalTopic(name string) string       { return "var." + name }
func worldTopic(world, name string) string { return "world." + world + ".var." + name }

// publishGlobal tells the subscribers of a TinyFugue variable that it changed. It runs on the
// engine loop, from the interpreter's change hook.
func (b *varBus) publishGlobal(name, old, value string) {
	kind, declared := b.itemKind(globalTopic(name))
	ev := ItemEvent{Topic: globalTopic(name), Name: name, Value: resolveTF(kind, declared, value), Old: resolveTF(kind, declared, old)}
	for _, s := range b.subs {
		switch {
		case s.topic && matchVar(s.pattern, ev.Topic):
			s.fn2(ev)
		case !s.topic && matchVar(s.pattern, name):
			s.fn(name, value)
		}
	}
}

// publishWorld tells the subscribers of a world item that it changed.
func (b *varBus) publishWorld(world, name string, old, value VarValue) {
	ev := ItemEvent{Topic: worldTopic(world, name), Name: name, World: world, Value: value, Old: old}
	for _, s := range b.subs {
		if s.topic && matchVar(s.pattern, ev.Topic) {
			s.fn2(ev)
		}
	}
}

// itemKind is the kind an item is declared to have: the one Declare set, else, for a TinyFugue
// special variable, the type the interpreter gives it (an on/off enum is a boolean, an integer is an
// integer). declared is false for an item with no declared kind.
func (b *varBus) itemKind(topic string) (VarKind, bool) {
	if k, ok := b.decl[topic]; ok {
		return k, true
	}
	if name, ok := strings.CutPrefix(topic, "var."); ok {
		if kind, enum, special := b.in.SpecialVarInfo(name); special {
			switch {
			case kind == "int" || kind == "pos":
				return KindInt, true
			case kind == "enum" && len(enum) == 2 && enum[0] == "off" && enum[1] == "on":
				return KindBool, true
			case kind == "str":
				return KindString, true
			}
		}
	}
	return KindNull, false
}

// checkKind refuses a value whose kind is not the one declared for topic. A null value clears an item
// and is always allowed.
func (b *varBus) checkKind(topic string, v VarValue) error {
	if want, ok := b.itemKind(topic); ok && v.Kind != KindNull && v.Kind != want {
		return fmt.Errorf("%s is %s, not %s", topic, want, v.Kind)
	}
	return nil
}

// Declare fixes the kind of an item, so a set of another kind is refused like a bad enum value.
func (e *Engine) Declare(topic string, kind VarKind) {
	_ = e.Do(func() {
		if e.varBus.decl == nil {
			e.varBus.decl = map[string]VarKind{}
		}
		e.varBus.decl[topic] = kind
	})
}

// worldKey is the canonical key of a world: its relay key, its session id, or, for a world nothing
// is connected to yet, the name as given.
func (e *Engine) worldKey(world string) string {
	if ref, ok := e.resolveWorld(world); ok {
		return ref.key
	}
	return world
}

// ---- global items: the TinyFugue variables ----

// VarGet returns a TinyFugue variable's value as text and whether it is set.
func (e *Engine) VarGet(name string) (string, bool) {
	var v string
	_ = e.Do(func() { v = e.in.Var(name) })
	return v, v != "" // the interpreter does not say whether an empty value is set
}

// VarSet sets a TinyFugue variable through /set, so its checks apply. The error is the
// interpreter's refusal (a value outside an enum, and so on).
func (e *Engine) VarSet(name, value string) error {
	var err error
	_ = e.Do(func() {
		e.in.Exec("/set " + name + "=" + value)
		if got := e.in.Var(name); got != value {
			err = fmt.Errorf("%s: %q was not set (it is %q)", name, value, got)
		}
	})
	return err
}

// GlobalGet is a TinyFugue variable as a typed value: of the kind the item declares, else typed by its
// content (see resolveTF).
func (e *Engine) GlobalGet(name string) (VarValue, bool) {
	s, ok := e.VarGet(name)
	var kind VarKind
	var declared bool
	_ = e.Do(func() { kind, declared = e.varBus.itemKind(globalTopic(name)) })
	return resolveTF(kind, declared, s), ok
}

// GlobalSet sets a TinyFugue variable to a typed value, which TinyFugue stores as its text.
func (e *Engine) GlobalSet(name string, v VarValue) error {
	var err error
	_ = e.Do(func() { err = e.varBus.checkKind(globalTopic(name), v) })
	if err != nil {
		return err
	}
	return e.VarSet(name, v.String())
}

// ---- world items ----

// WorldGet is a world's item and whether it is set. world may be any name resolveWorld knows.
func (e *Engine) WorldGet(world, name string) (VarValue, bool) {
	var v VarValue
	var ok bool
	_ = e.Do(func() { v, ok = e.varBus.worlds[e.worldKey(world)][name] })
	return v, ok
}

// WorldSet sets a world's item. A null value clears it. A set to the value it has changes nothing and
// tells no one.
func (e *Engine) WorldSet(world, name string, v VarValue) error {
	var err error
	_ = e.Do(func() {
		key := e.worldKey(world)
		if err = e.varBus.checkKind(worldTopic(key, name), v); err != nil {
			return
		}
		items := e.varBus.worlds[key]
		old := items[name]
		if old.Equal(v) {
			return
		}
		if v.Kind == KindNull {
			delete(items, name)
		} else {
			if e.varBus.worlds == nil {
				e.varBus.worlds = map[string]map[string]VarValue{}
			}
			if items == nil {
				items = map[string]VarValue{}
				e.varBus.worlds[key] = items
			}
			items[name] = v
		}
		e.varBus.publishWorld(key, name, old, v)
	})
	return err
}

// ---- subscriptions ----

// VarSubscribe calls fn with each change to a TinyFugue variable that pattern selects, with the
// name and the new text. A name that is not a TinyFugue special variable is watched from now on.
func (e *Engine) VarSubscribe(pattern string, fn func(name, value string)) *VarSub {
	s := &VarSub{pattern: pattern, fn: fn}
	_ = e.Do(func() {
		e.addSub(s)
		if !strings.HasSuffix(pattern, "*") {
			e.in.WatchVar(pattern)
		}
	})
	return s
}

// Watch calls fn with each change to an item whose topic pattern selects ("var.wrapsize",
// "var.wrap*", "world.trek.var.*"). A global item that is not a TinyFugue special variable is watched
// from now on when the pattern names it exactly. A prefix pattern over global items ("var.*") turns on
// the interpreter's WatchAllVars, which costs a pass over every variable at each poll; it stays on.
func (e *Engine) Watch(pattern string, fn func(ItemEvent)) *VarSub {
	s := &VarSub{pattern: pattern, topic: true, fn2: fn}
	_ = e.Do(func() {
		e.addSub(s)
		if name, ok := strings.CutPrefix(pattern, "var."); ok {
			if strings.HasSuffix(pattern, "*") {
				e.in.WatchAllVars(true) // a prefix cannot name the user variables it wants
			} else {
				e.in.WatchVar(name)
			}
		}
	})
	return s
}

func (e *Engine) addSub(s *VarSub) {
	e.varBus.next++
	s.id = e.varBus.next
	e.varBus.subs = append(e.varBus.subs, s)
}

// Unsubscribe stops a subscription.
func (e *Engine) Unsubscribe(s *VarSub) {
	_ = e.Do(func() {
		for i, x := range e.varBus.subs {
			if x == s {
				e.varBus.subs = append(e.varBus.subs[:i], e.varBus.subs[i+1:]...)
				return
			}
		}
	})
}
