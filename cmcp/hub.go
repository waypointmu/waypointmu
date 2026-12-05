// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

// Hub holds the core of each world's current connection, and listeners that outlive a connection
// (a script subscribed to a world's CMCP events keeps them across a reconnect). Loop-owned.
type Hub struct {
	cur  map[string]*Session
	stop map[string]func()
	ls   map[string][]listener
	next int
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{cur: map[string]*Session{}, stop: map[string]func(){}, ls: map[string][]listener{}}
}

// Set makes s the world's core (nil: the world has none now). World listeners follow it; a
// replaced core is closed.
func (h *Hub) Set(world string, s *Session) {
	if old := h.cur[world]; old != nil && old != s {
		h.stop[world]()
		delete(h.stop, world)
		old.Close()
	}
	if s == nil {
		delete(h.cur, world)
		h.emit(world, Event{Kind: Changed})
		return
	}
	if h.cur[world] == s {
		return
	}
	h.cur[world] = s
	h.stop[world] = s.Listen(func(e Event) { h.emit(world, e) })
	h.emit(world, Event{Kind: Changed})
}

// Get is the world's core (nil when none).
func (h *Hub) Get(world string) *Session { return h.cur[world] }

// Listen calls fn for every event of the world's current and later cores.
func (h *Hub) Listen(world string, fn func(Event)) (cancel func()) {
	h.next++
	id := h.next
	h.ls[world] = append(h.ls[world], listener{id, fn})
	return func() {
		for w, l := range h.ls { // by id: the world may have been renamed since
			for i := range l {
				if l[i].id == id {
					h.ls[w] = append(l[:i:i], l[i+1:]...)
					return
				}
			}
		}
	}
}

// RenameWorld moves the world's core and listeners to its new name (the world was renamed while
// connected): the core keeps its state and the listeners keep receiving its events.
func (h *Hub) RenameWorld(world, newName string) {
	if world == newName {
		return
	}
	if l, ok := h.ls[world]; ok {
		delete(h.ls, world)
		h.ls[newName] = append(h.ls[newName], l...)
	}
	s := h.cur[world]
	if s == nil {
		return
	}
	h.stop[world]()
	delete(h.stop, world)
	delete(h.cur, world)
	s.o.World = newName
	h.cur[newName] = s
	h.stop[newName] = s.Listen(func(e Event) { h.emit(newName, e) })
}

func (h *Hub) emit(world string, e Event) {
	for _, l := range append([]listener(nil), h.ls[world]...) {
		l.fn(e)
	}
}
