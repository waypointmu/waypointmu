// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/net"
)

// EventSource is what a Pump reads: a connection's event stream (net.Conn satisfies it).
type EventSource interface {
	Events() <-chan net.Event
}

// Pump moves a connection's events to the loop through a bounded core.Inbox. It runs the
// connection's reader goroutine side: when the inbox is full it waits for the loop to take the
// events, which stops it reading the connection, so a flooding game is slowed at the socket (TCP
// backpressure) instead of piling up in memory (docs/design/02-concurrency.md, "Connection reader").
//
// net.Paused is not delivered: it signals Paused() instead, so a /restart that runs on the loop
// can wait for it and then Flush.
type Pump struct {
	inq    *core.Inbox[net.Event]
	paused chan struct{}
	done   <-chan struct{}
}

// StartPump creates the inbox and starts the reader goroutine. deliver runs on the loop with each
// batch, in order. done ends the goroutine early when the owner is gone (the connection's
// remaining events are then discarded). Call it on the loop.
func StartPump(l *core.Loop, src core.Source, conn EventSource, capacity int, deliver func([]net.Event), done <-chan struct{}) *Pump {
	p := &Pump{inq: core.NewInbox(l, src, capacity, deliver), paused: make(chan struct{}, 1), done: done}
	go p.run(conn)
	return p
}

func (p *Pump) run(conn EventSource) {
	for ev := range conn.Events() {
		if _, ok := ev.(net.Paused); ok {
			select {
			case p.paused <- struct{}{}:
			default:
			}
			continue
		}
		if !p.inq.Put(ev) {
			select {
			case <-p.inq.Ready():
			case <-p.done:
				for range conn.Events() { // the owner is gone: let the connection finish
				}
				return
			}
		}
	}
}

// Paused receives once after the connection's Pause has stopped its reader: every event before it
// is in the inbox.
func (p *Pump) Paused() <-chan struct{} { return p.paused }

// Flush delivers the events queued so far, now. Call it on the loop.
func (p *Pump) Flush() { p.inq.Flush() }

// Len reports how many events wait for the loop.
func (p *Pump) Len() int { return p.inq.Len() }
