// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strconv"
	"strings"
	"testing"
)

// wpmu.session.connection gives the world's host, port and state to Lua and JavaScript.
func TestSessionConnection(t *testing.T) {
	s := newScreenEngine(t, false)
	g := newFakeGame(t)
	info, err := s.e.Connect(WorldSpec{ID: "conn", Name: "conn", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("game|Welcome") })
	_ = info
	s.e.PlayerSend("conn", `/lua local c = wpmu.session.connection() wpmu.echo("lua " .. c.host .. " " .. c.port .. " " .. tostring(c.connected) .. " " .. tostring(c.tls))`)
	s.e.PlayerSend("conn", `/js const c = wpmu.session.connection(); wpmu.echo(["js", c.host, c.port, c.connected, c.tls].join(" "))`)
	want := "127.0.0.1 " + strconv.Itoa(g.port()) + " true false"
	eventually(t, s.r, "both languages", func() bool {
		return strings.Contains(s.r.dump(), "lua "+want) && strings.Contains(s.r.dump(), "js "+want)
	})
}
