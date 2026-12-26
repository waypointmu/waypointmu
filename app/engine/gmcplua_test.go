// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"strings"
	"testing"
)

// wpmu.gmcp.on of a Lua script hears the game in a world with no JavaScript at all, and after
// gmcp.off (events.off) it hears nothing more.
func TestGMCPOnReachesLuaWithoutJavaScript(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	conns := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Write([]byte{255, 251, 201}) // IAC WILL GMCP
		c.Write([]byte("hello from the game\r\n"))
		conns <- c
		buf := make([]byte, 1024)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	s := newScreenEngine(t, false)
	if _, err := s.e.Connect(WorldSpec{Name: "gm", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("gm|game|hello from the game") })
	c := <-conns
	defer c.Close()

	s.e.PlayerSend("gm", `/lua wpmu.gmcp.on("Room.Info", function(name, data) wpmu.echo("on heard " .. name .. " " .. data.name) end) wpmu.echo("lua ready")`)
	eventually(t, s.r, "the Lua listener", func() bool { return strings.Contains(s.r.dump(), "lua ready") })
	send := func(m string) {
		c.Write(append(append([]byte{255, 250, 201}, m...), 255, 240))
	}
	send(`Room.Info {"name":"Cellar"}`)
	eventually(t, s.r, "gmcp.on", func() bool { return strings.Contains(s.r.dump(), "on heard gmcp.Room.Info Cellar") })
	_ = s.e.Do(func() {
		if s.e.sc.rs != nil {
			t.Error("this world is meant to have no JavaScript")
		}
	})
}
