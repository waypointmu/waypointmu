// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// extstart.go: the order of starting. An extension adds its hooks (world.connected, a world field,
// a connect handler) from its start(), so a world is not dialled until every enabled client-level
// extension, and every package of that world, has been loaded and has finished its start(). That
// includes a start() waiting for the player to answer a permission question: the connection waits
// with it. A start() that waits for anything else holds a connection for extensionStartWait at most.

import "time"

const (
	extensionStartWait = 5 * time.Second
	extensionStartPoll = 20 * time.Millisecond
)

// whenExtensionsReady starts what s's world needs and calls fn once it has all started, at once
// when nothing has to be waited for. It does not call fn for a session that ended meanwhile. On
// the loop.
func (e *Engine) whenExtensionsReady(s *session, fn func()) {
	world := s.world.Name
	e.packagesStart(world)
	var waited time.Duration
	var check func()
	check = func() {
		if s.dead() {
			return
		}
		if !e.extensionsStarting(world) || waited >= extensionStartWait {
			fn()
			e.afterTask()
			return
		}
		if len(e.asks.asked) == 0 {
			waited += extensionStartPoll
		}
		e.loop.After(extensionStartPoll, check)
	}
	check()
}

func (e *Engine) extensionsStarting(world string) bool {
	if e.sc == nil || e.sc.rs == nil || e.scriptsDisabled(world) {
		return false
	}
	rs := e.sc.rs
	return rs.Starting("") && !e.scriptsDisabled("") || rs.Starting(world)
}
