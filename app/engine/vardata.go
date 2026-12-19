// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"strings"
)

// vardata.go: the engine's central variable bus. TinyFugue variables are the shared data every
// part of the client reads and sets: the shell's Preferences, the output window, the TF, Lua and
// JavaScript languages. A subscriber names the variables it cares about ("wrapsize", or a prefix
// such as "wrap*") and is told each time one changes, however it changed (/set, /wrap, a script,
// a startup file). Sets go through TinyFugue's /set, so its own checks apply.
//
// Subscribers run on the engine loop, so a callback must not block: it should hand the value to
// its own goroutine or queue.

// VarSub is one subscription; cancel it with Unsubscribe.
type VarSub struct {
	id      int
	pattern string
	fn      func(name, value string)
}

type varBus struct {
	subs []*VarSub
	next int
}

// vars is the engine's bus; it is loop-owned, like the rest of the engine state.

// matchVar reports whether name is selected by pattern: an exact name, or a prefix with a trailing "*".
func matchVar(pattern, name string) bool {
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(name, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == name
}

// publish tells every subscriber whose pattern selects name. It runs on the engine loop.
func (b *varBus) publish(name, value string) {
	for _, s := range b.subs {
		if matchVar(s.pattern, name) {
			s.fn(name, value)
		}
	}
}

// VarGet returns a variable's current value and whether it is set.
func (e *Engine) VarGet(name string) (string, bool) {
	var v string
	var ok bool
	_ = e.Do(func() {
		v = e.in.Var(name)
		ok = v != "" // the interpreter does not say whether an empty value is set
	})
	return v, ok
}

// VarSet sets a variable through TinyFugue's /set, so its checks apply. The error is the
// interpreter's refusal (an unknown name, a value outside an enum, and so on).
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

// VarSubscribe calls fn with each change to a variable that pattern selects, and returns the
// subscription. A name that is not a TinyFugue special variable is watched from now on.
func (e *Engine) VarSubscribe(pattern string, fn func(name, value string)) *VarSub {
	s := &VarSub{pattern: pattern, fn: fn}
	_ = e.Do(func() {
		e.varBus.next++
		s.id = e.varBus.next
		e.varBus.subs = append(e.varBus.subs, s)
		if !strings.HasSuffix(pattern, "*") {
			e.in.WatchVar(pattern)
		}
	})
	return s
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
