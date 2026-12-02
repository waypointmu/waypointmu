// SPDX-License-Identifier: GPL-3.0-or-later

package core

import "sync"

// Inbox is a bounded per-source queue that feeds the loop in batches. Put reports false when the
// inbox is at or over its cap: the producer (a socket reader) stops reading until Ready fires.
// The value is kept either way.
type Inbox[T any] struct {
	l       *Loop
	src     Source
	cap     int
	deliver func([]T)

	mu        sync.Mutex
	buf       []T
	scheduled bool
	full      bool
	closed    bool // the loop has closed: Put refuses, Ready is closed
	ready     chan struct{}
}

var closedReady = func() chan struct{} { c := make(chan struct{}); close(c); return c }()

// NewInbox returns an inbox that delivers batches to deliver, on the loop.
func NewInbox[T any](l *Loop, src Source, cap int, deliver func([]T)) *Inbox[T] {
	if cap <= 0 {
		cap = 1
	}
	return &Inbox[T]{l: l, src: src, cap: cap, deliver: deliver}
}

// Put adds v and reports whether the producer may keep going. After the loop has closed, Put
// drops v and reports false at once (it never blocks).
func (in *Inbox[T]) Put(v T) bool {
	if in.l.isClosed() {
		in.release()
		return false
	}
	in.mu.Lock()
	if in.closed {
		in.mu.Unlock()
		return false
	}
	in.buf = append(in.buf, v)
	schedule := !in.scheduled
	in.scheduled = true
	ok := len(in.buf) < in.cap
	becameFull := !ok && !in.full
	if becameFull {
		in.full = true
		in.ready = make(chan struct{})
	}
	in.mu.Unlock()
	if becameFull {
		in.l.trackFull(in)
	}
	if schedule {
		in.l.Post(in.src, in.flush)
	}
	return ok
}

// release frees a producer waiting on Ready because the loop has closed.
func (in *Inbox[T]) release() {
	in.mu.Lock()
	in.closed = true
	if in.full {
		in.full = false
		close(in.ready)
	}
	in.mu.Unlock()
}

// Ready returns a channel that is closed once the inbox has been drained after being full, or the
// loop has closed. While the inbox is not full it is already closed.
func (in *Inbox[T]) Ready() <-chan struct{} {
	in.mu.Lock()
	defer in.mu.Unlock()
	if !in.full {
		return closedReady
	}
	return in.ready
}

// Len reports how many values wait for delivery.
func (in *Inbox[T]) Len() int {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.buf)
}

// Flush delivers what waits now, on the calling goroutine. Call it on the loop when work must see
// the input already received before it goes on (a /restart quiescing a connection). A producer
// waiting on Ready is released.
func (in *Inbox[T]) Flush() { in.flush() }

func (in *Inbox[T]) flush() {
	in.mu.Lock()
	batch := in.buf
	in.buf = nil
	in.scheduled = false
	wasFull := in.full
	if in.full {
		in.full = false
		close(in.ready)
	}
	in.mu.Unlock()
	if wasFull {
		in.l.untrackFull(in)
	}
	if len(batch) > 0 {
		in.deliver(batch)
	}
}
