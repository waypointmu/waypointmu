// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// reconnect.go: wpmu.sessions.reconnect for the client's own client-level extensions (waypointmu
// docs/design/28). It closes a world's connection, connects it again WITHOUT the world's saved
// login (TinyFugue's -l), waits for the game's login screen, sends one login line the extension
// supplied straight to the game, and resolves when the game has answered. The line goes to the
// game only: not through TinyFugue, not into input history, not echoed, not into scrollback, and
// no error or log line carries it.

import (
	"errors"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/lang/js"
)

var _ js.ReconnectHost = jsSessions{}

const (
	reconnectTimeout = 45 * time.Second
	reconnectPoll    = 100 * time.Millisecond
	// the game is taken to be waiting at its login screen once it has said something and then
	// been quiet this long; its answer to the login likewise
	reconnectQuiet = 500 * time.Millisecond
)

// loginRefused are what games say to a login that did not work (lower case).
var loginRefused = []string{"either that player does not exist", "has a different password", "invalid password",
	"incorrect password", "login failed", "login incorrect", "no such player", "unknown user", "authentication failed"}

// ReconnectAs implements js.ReconnectHost. On the loop; done runs on the loop, once.
func (j jsSessions) ReconnectAs(world, template, user, password string, done func(error)) {
	j.e.reconnectAs(world, template, user, password, done)
}

func (e *Engine) reconnectAs(world, template, user, password string, done func(error)) {
	s := e.sessions[world]
	if s == nil {
		done(errors.New("no world " + world))
		return
	}
	lines := loginLines(strings.NewReplacer("{user}", "{name}").Replace(template), user, password)
	if len(lines) != 1 {
		done(errors.New("the login template must be one line"))
		return
	}
	deadline := e.o.Now().Add(reconnectTimeout)
	finished := false
	finish := func(err error) {
		if !finished {
			finished = true
			done(err)
		}
	}
	// wait polls cond on the loop until it holds, then runs next; a deadline ends it
	var wait func(cond func() bool, what string, next func())
	wait = func(cond func() bool, what string, next func()) {
		if finished {
			return
		}
		if cond() {
			next()
			return
		}
		if e.o.Now().After(deadline) {
			finish(errors.New("timed out waiting for " + what))
			return
		}
		e.loop.After(reconnectPoll, func() { wait(cond, what, next); e.afterTask() })
	}
	var ns *session
	quiet := func() bool {
		return ns != nil && !ns.lastRecv.IsZero() && e.o.Now().Sub(ns.lastRecv) >= reconnectQuiet
	}
	connect := func() {
		if err := e.host.ConnectWith(world, gtfparser.ConnectOptions{Foreground: true, NoLogin: true}); err != nil {
			finish(errors.New("could not connect again: " + err.Error()))
			return
		}
		wait(func() bool {
			ns = e.sessions[world]
			return ns != nil && ns != s && ns.open()
		}, "the connection", func() {
			wait(quiet, "the login screen", func() {
				mark := ns.lastRecv
				if err := ns.sendLine(lines[0]); err != nil {
					finish(errors.New("could not send the login"))
					return
				}
				wait(func() bool { return ns.lastRecv.After(mark) && quiet() }, "the game's answer", func() {
					low := strings.ToLower(ns.lastText)
					for _, bad := range loginRefused {
						if strings.Contains(low, bad) {
							finish(errors.New("the game refused the login"))
							return
						}
					}
					finish(nil)
				})
			})
		})
	}
	if s.open() {
		if err := e.sessDisconnect(world); err != nil {
			finish(errors.New("could not disconnect: " + err.Error()))
			return
		}
	}
	wait(func() bool { cur := e.sessions[world]; return cur == nil || cur.dead() }, "the connection to close", connect)
}
