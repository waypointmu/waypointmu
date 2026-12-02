// SPDX-License-Identifier: GPL-3.0-or-later

package head

import (
	"sync"
	"time"
)

// attached is one head in the hub: its info, outbox and writer goroutine.
type attached struct {
	hub  *Hub
	hd   Head
	info Info
	out  *outbox

	mu      sync.Mutex
	busy    time.Time // Deliver started at (zero: idle)
	stopped bool
	stopCh  chan struct{}
	done    chan struct{}
}

func newAttached(h *Hub, hd Head, info Info) *attached {
	a := &attached{hub: h, hd: hd, info: info, stopCh: make(chan struct{}), done: make(chan struct{})}
	a.out = &outbox{a: a, notify: make(chan struct{}, 1)}
	go a.write()
	return a
}

func (a *attached) busySince() (time.Time, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.busy, !a.busy.IsZero()
}

func (a *attached) stop() {
	a.mu.Lock()
	if !a.stopped {
		a.stopped = true
		close(a.stopCh)
	}
	a.mu.Unlock()
}

// write is the head's writer goroutine: it drains the outbox into Deliver, never on the loop.
func (a *attached) write() {
	defer close(a.done)
	clock := a.hub.l.Clock()
	for {
		select {
		case <-a.stopCh:
			return
		case <-a.out.notify:
		}
		batch := a.out.take()
		if len(batch) == 0 {
			continue
		}
		a.mu.Lock()
		a.busy = clock.Now()
		a.mu.Unlock()
		err := a.hd.Deliver(batch)
		a.mu.Lock()
		a.busy = time.Time{}
		a.mu.Unlock()
		if err != nil { // the head is gone: drop it silently
			id := a.info.ID
			a.hub.l.Post(a.hub.src, func() {
				if cur, ok := a.hub.heads[id]; ok && cur == a {
					a.hub.Detach(id, "gone")
				}
			})
			return
		}
	}
}

// outbox is one head's bounded queue with the class drop rules.
type outbox struct {
	a      *attached
	mu     sync.Mutex
	items  []Message
	bytes  int
	notify chan struct{}
}

func (o *outbox) signal() {
	select {
	case o.notify <- struct{}{}:
	default:
	}
}

func (o *outbox) take() []Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	b := o.items
	o.items, o.bytes = nil, 0
	return b
}

func (o *outbox) putAll(ms []Message) {
	for _, m := range ms {
		o.put(m)
	}
}

// put runs on the loop. Over the cap, the message's class decides (05, "How a slow head is handled").
func (o *outbox) put(m Message) {
	h := o.a.hub
	o.mu.Lock()
	full := len(o.items) >= h.o.QueueCap || (m.Size > 0 && o.bytes+m.Size > h.o.QueueBytes)
	resync := false
	switch m.Class {
	case Reply:
		o.append(m) // never dropped, bypasses the cap
	case Model:
		o.removeLocked(func(x Message) bool { return x.Class == Model && x.Session == m.Session })
		o.append(m)
	case State:
		o.removeLocked(func(x Message) bool { return x.Class == State && x.Session == m.Session && x.Key == m.Key })
		o.append(m)
	case Cue:
		now := h.l.Clock().Now()
		o.removeLocked(func(x Message) bool { return x.Class == Cue && now.Sub(x.At) > h.o.CueMaxAge })
		if !full && now.Sub(m.At) <= h.o.CueMaxAge {
			o.append(m)
		}
	case Ephemeral:
		if full {
			for i, x := range o.items {
				if x.Class == Ephemeral {
					o.removeAt(i)
					full = false
					break
				}
			}
		}
		if !full {
			o.append(m)
		}
	default: // Entry
		if full {
			resync = true
			o.removeLocked(func(x Message) bool { return x.Class == Entry })
		} else {
			o.append(m)
		}
	}
	o.mu.Unlock()
	if resync && h.o.Snapshot != nil {
		// the head is made whole again from the snapshot (the ring replay, for SWP heads)
		for _, s := range h.o.Snapshot(o.a.info) {
			o.mu.Lock()
			o.append(s)
			o.mu.Unlock()
		}
	}
	o.signal()
}

func (o *outbox) append(m Message) {
	o.items = append(o.items, m)
	o.bytes += m.Size
}

func (o *outbox) removeAt(i int) {
	o.bytes -= o.items[i].Size
	o.items = append(o.items[:i], o.items[i+1:]...)
}

func (o *outbox) removeLocked(drop func(Message) bool) {
	kept := o.items[:0]
	bytes := 0
	for _, x := range o.items {
		if drop(x) {
			continue
		}
		kept = append(kept, x)
		bytes += x.Size
	}
	o.items, o.bytes = kept, bytes
}
