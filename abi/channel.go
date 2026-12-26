// SPDX-License-Identifier: GPL-3.0-or-later

package abi

// The private events of one running package (wpmu.pkg.on and raise). While a package of several scripts starts, a
// raise nobody listens for is held, and so is every later one of its name, so that a script which starts later still
// gets them. They are delivered in the order raised when every script has started.

import (
	"fmt"
	"maps"
	"slices"
)

// ChannelPrefix starts every package-private channel. Public events are subscribed under the world's name, which
// never starts with it, so no script can name a channel.
const ChannelPrefix = "\x01pkg\x00"

// The most a starting package holds; a raise over either is an error.
const (
	MaxHeldRaises = 64
	MaxHeldBytes  = 1 << 20
)

// Channel is one start of a package: every script of it has the same. It is used on the engine loop only.
type Channel struct {
	key       string
	holding   bool
	listeners map[string]int
	// the buses listened on, by name: the scripts of a package need not share one (a client may give each
	// language its own), and a raise reaches them all
	heard map[string]map[EventBus]int
	held  []heldRaise
	size  int
}

type heldRaise struct {
	bus  EventBus
	name string
	args []any
	size int
}

// NewChannel is a channel; key tells one running instance from another.
func NewChannel(key string) *Channel {
	return &Channel{key: ChannelPrefix + key, listeners: map[string]int{}, heard: map[string]map[EventBus]int{}}
}

// Hold starts holding what nobody listens for: the package has scripts still to start.
func (c *Channel) Hold() { c.holding = true }

// Ready ends the start: what is held goes, in the order it was raised, to who listens now; what nobody listens for
// is dropped.
func (c *Channel) Ready() {
	c.holding = false
	for len(c.held) > 0 {
		c.deliver(0)
	}
}

// Close drops what is held: the package stopped.
func (c *Channel) Close() { c.holding, c.held, c.size = false, nil, 0 }

// Listen is pkg.on; cancel removes the listener.
func (c *Channel) Listen(bus EventBus, name string, fn func(args ...any)) (cancel func()) {
	off := bus.Subscribe(c.key, name, fn)
	c.listeners[name]++
	if c.heard[name] == nil {
		c.heard[name] = map[EventBus]int{}
	}
	c.heard[name][bus]++
	done := false
	return func() {
		if !done {
			done = true
			c.listeners[name]--
			if c.heard[name][bus]--; c.heard[name][bus] == 0 {
				delete(c.heard[name], bus)
			}
			off()
		}
	}
}

// Raise is pkg.raise.
func (c *Channel) Raise(bus EventBus, name string, args []any) error {
	named := func(h heldRaise) bool { return h.name == name }
	waiting := slices.ContainsFunc(c.held, named)
	if c.holding && (waiting || c.listeners[name] == 0) {
		// behind what is held of the same name, so that a script which starts later gets them all, in order
		size := len(name) + dataSize(args)
		if len(c.held) >= MaxHeldRaises || c.size+size > MaxHeldBytes {
			return fmt.Errorf("too much is raised before anything listens (at most %d events, %d bytes, while the package starts)", MaxHeldRaises, MaxHeldBytes)
		}
		c.held, c.size = append(c.held, heldRaise{bus, name, args, size}), c.size+size
		return nil
	}
	// raised by a listener while Ready delivers: what is still held of this name goes first
	for waiting {
		c.deliver(slices.IndexFunc(c.held, named))
		waiting = slices.ContainsFunc(c.held, named)
	}
	c.send(bus, name, args)
	return nil
}

func (c *Channel) deliver(i int) {
	h := c.held[i]
	c.held, c.size = slices.Delete(c.held, i, i+1), c.size-h.size
	c.send(h.bus, h.name, h.args)
}

// send raises on every bus that has a listener of name, the raiser's when none does.
func (c *Channel) send(from EventBus, name string, args []any) {
	to := slices.Collect(maps.Keys(c.heard[name]))
	if len(to) == 0 {
		to = []EventBus{from}
	}
	for _, b := range to {
		b.Raise(c.key, name, args...)
	}
}

// dataSize is roughly the memory event data takes.
func dataSize(v any) int {
	n := 8
	switch x := v.(type) {
	case string:
		n += len(x)
	case []any:
		for _, e := range x {
			n += dataSize(e)
		}
	case map[string]any:
		for k, e := range x {
			n += len(k) + dataSize(e)
		}
	case NumberKeyed:
		n += dataSize(x.M)
	}
	return n
}
