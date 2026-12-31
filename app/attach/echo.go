// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import "github.com/waypointmu/waypointmu/front/gui"

// echo.go: a relay records and sends on every line it is given, typed here, on another device or
// at the relay itself. Whether they are shown is the viewing client's choice, as for a direct
// connection: the linked world's Local echo setting, else %kecho. The lines are kept either way
// (the ring and the spool), so turning echo on shows them when the history is read again. A
// password is never echoed by the relay at all.

// showsKind reports whether the window gets a line of this kind in session rid.
func (c *conn) showsKind(rid, kind string) bool {
	if kind != gui.KindEcho {
		return true
	}
	c.mu.Lock()
	id := ""
	if r := c.sess[rid]; r != nil {
		id = c.localWorldLocked(rid, r)
	}
	c.mu.Unlock()
	if id != "" {
		for _, w := range c.s.savedWorlds() {
			if w.ID == id && (w.LocalEcho == "on" || w.LocalEcho == "off") {
				return w.LocalEcho == "on"
			}
		}
	}
	if f := c.s.o.Echoes; f != nil {
		return f()
	}
	if e, ok := c.s.o.Scripts.(interface{ EchoesTyped() bool }); ok {
		return e.EchoesTyped()
	}
	return true
}
