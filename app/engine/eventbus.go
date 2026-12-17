// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "sort"

// eventBus is the JS runtimes' event bus (lang/js EventBus). Loop-owned.
type eventBus struct {
	subs map[string]map[int]func(args ...any)
	n    int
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
