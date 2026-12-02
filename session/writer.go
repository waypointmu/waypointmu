// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"sync"
)

// ErrQueueFull is returned when a session's send queue is over its cap: the caller closes the
// session with this reason rather than block the loop (02-concurrency.md, "Connection writer").
var ErrQueueFull = errors.New("session: send queue full")

// ErrWriterClosed is returned by Do and Flush after Close.
var ErrWriterClosed = errors.New("session: writer closed")

// Writer runs a connection's writes in order on its own goroutine, from a bounded queue, so a game
// that stops reading never blocks the loop. Every write to one connection goes through one Writer,
// which keeps text, GMCP and telnet requests in the order the loop produced them.
type Writer struct {
	jobs  chan func()
	onErr func(error)

	// mu: Do and Flush hold it shared while they send into jobs; Close holds it alone to close jobs,
	// so nothing sends on a closed channel and Do never waits for a Flush.
	mu     sync.RWMutex
	closed bool
	wg     sync.WaitGroup
}

// NewWriter starts a writer with room for capacity queued writes. onErr is called on the writer
// goroutine with each failed write (the caller posts it to the loop if it needs to act on it).
func NewWriter(capacity int, onErr func(error)) *Writer {
	if capacity <= 0 {
		capacity = 1
	}
	w := &Writer{jobs: make(chan func(), capacity), onErr: onErr}
	w.wg.Add(1)
	go w.run()
	return w
}

func (w *Writer) run() {
	defer w.wg.Done()
	for job := range w.jobs {
		job()
	}
}

// Do queues write and returns at once. It reports ErrQueueFull when the queue is at its cap and
// ErrWriterClosed after Close; it never blocks.
func (w *Writer) Do(write func() error) error {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return ErrWriterClosed
	}
	select {
	case w.jobs <- func() {
		if err := write(); err != nil && w.onErr != nil {
			w.onErr(err)
		}
	}:
		return nil
	default:
		return ErrQueueFull
	}
}

// Flush waits until every write queued before it has run, or ctx ends. It may block (it is for
// handing a connection over, not for the loop's ordinary work).
func (w *Writer) Flush(ctx context.Context) error {
	done := make(chan struct{})
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return ErrWriterClosed
	}
	select { // a marker after everything queued so far
	case w.jobs <- func() { close(done) }:
	case <-ctx.Done():
		w.mu.RUnlock()
		return ctx.Err()
	}
	w.mu.RUnlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting writes, runs what is queued and waits for the goroutine.
func (w *Writer) Close() {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.jobs)
	}
	w.mu.Unlock()
	w.wg.Wait()
}
