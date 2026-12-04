// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// GlobalEventHost is the optional part of the Host that carries an event from one world's scripts
// to the other worlds' (Mudlet's raiseGlobalEvent). The client delivers it to every other world's
// Runtime with FireEventFor(world, GlobalEventName, GlobalEvent{...}, true); the sending world
// does not receive it. A host without it delivers nowhere (one world only).
type GlobalEventHost interface {
	RaiseGlobalEvent(from string, ev GlobalEvent)
}

// GlobalEventName is the event name a GlobalEvent is delivered under.
const GlobalEventName = "global"

// GlobalEvent is an event raised for every other world: Name, then Args (each a string, float64,
// bool or nil), and the world that raised it.
type GlobalEvent struct {
	From string
	Name string
	Args []any
}

// GlobalEvents is the host's GlobalEventHost, or nil.
func (r *Runtime) GlobalEvents() GlobalEventHost {
	g, _ := r.host.(GlobalEventHost)
	return g
}
