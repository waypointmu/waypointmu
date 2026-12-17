// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// inspect.go: what the remote-control server (remotecontrol.go in the app) reads from the engine,
// and the player's /remote command.

import (
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/remotecontrol"
)

// Secrets are the passwords the open sessions log in with, so that nothing which leaves the
// window can repeat one.
func (e *Engine) Secrets() []string {
	var out []string
	_ = e.Do(func() {
		for _, s := range e.order {
			if s.world.Password != "" {
				out = append(out, s.world.Password)
			}
		}
	})
	return out
}

// RemoteGplus is a world's GMCP+ presentation. On the loop (inside Do).
func (e *Engine) RemoteGplus(id string) (remotecontrol.GplusInfo, error) {
	w, _, err := e.gplusWorld(id)
	if err != nil {
		return remotecontrol.GplusInfo{}, err
	}
	return remotecontrol.GplusInfo{World: w, GNext: e.plus.gn}, nil
}

// RemotePackages is the package manager. On the loop (inside Do).
func (e *Engine) RemotePackages() *mpkg.Manager { return e.pkgManager() }

// cmdRemote is /remote: the player's alone. The window asks before it switches anything on.
func (e *Engine) cmdRemote(args string) {
	if !tf.PlayerTyped(e, args, "remote") {
		e.echo(mpkg.NotTyped)
		return
	}
	verb, err := remotecontrol.ParseCommand(args)
	if err != nil {
		e.echo(err.Error())
		return
	}
	if e.o.Remote == nil {
		e.echo("% /remote: not available here")
		return
	}
	e.o.Remote(e.org.tab, verb)
}

// Say shows lines of the client's own in a tab ("" the console). Any goroutine.
func (e *Engine) Say(tab string, lines ...string) {
	_ = e.Do(func() {
		e.typedIn(tab, func() {
			for _, l := range lines {
				e.echo(l)
			}
		})
	})
}
