// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "sort"

// eventBus is the JS runtimes' event bus (lang/js EventBus). Loop-owned.
type eventBus struct {
	subs map[string]map[int]func(args ...any)
	n    int
	// kept is an event a later subscriber is still given (history.load: a package that was slow to
	// start); late runs that delivery on a later turn of the loop.
	kept map[string]map[string]any
	late func(func())
}

func newEventBus() *eventBus { return &eventBus{subs: map[string]map[int]func(args ...any){}} }

func (b *eventBus) Subscribe(session, name string, fn func(args ...any)) func() {
	k := session + "\x00" + name
	if b.subs[k] == nil {
		b.subs[k] = map[int]func(args ...any){}
	}
	b.n++
	id := b.n
	b.subs[k][id] = fn
	if p := b.kept[k]; p != nil && b.late != nil {
		b.late(func() {
			if fn := b.subs[k][id]; fn != nil {
				fn(p)
			}
		})
	}
	return func() { delete(b.subs[k], id) }
}

func (b *eventBus) Raise(session, name string, args ...any) {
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

// Kept is what Keep holds for session's name, nil when nothing.
func (b *eventBus) Kept(session, name string) map[string]any { return b.kept[session+"\x00"+name] }

// Keep holds payload for those who subscribe from now on (nil drops it).
func (b *eventBus) Keep(session, name string, payload map[string]any) {
	k := session + "\x00" + name
	if payload == nil {
		delete(b.kept, k)
		return
	}
	if b.kept == nil {
		b.kept = map[string]map[string]any{}
	}
	b.kept[k] = payload
}
