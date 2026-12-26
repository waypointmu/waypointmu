// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

// wpmu.line.style recolours the same characters from a Lua trigger and from a JavaScript one.
func TestLineStyleInBothLanguages(t *testing.T) {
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
	if _, err := s.e.Connect(WorldSpec{Name: "st", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("st|game|hello from the game") })
	c := <-conns
	defer c.Close()

	// "é" is one character (two bytes), the astral "𝄞" one character (two UTF-16 units)
	s.e.PlayerSend("st", `/lua wpmu.triggers.add({pattern="^lua ", style="regex", fn=function() wpmu.line.style({fg="#ff0000", b=true}, 6, 3) end}) wpmu.echo("lua ready")`)
	s.e.PlayerSend("st", `/js wpmu.triggers.add({pattern: "^jsc ", style: "regex", fn: () => wpmu.line.style({fg: "#ff0000", b: true}, 6, 3)}); wpmu.echo("js ready")`)
	eventually(t, s.r, "the triggers", func() bool {
		return strings.Contains(s.r.dump(), "lua ready") && strings.Contains(s.r.dump(), "js ready")
	})
	c.Write([]byte("lua é𝄞RED after\r\njsc é𝄞RED after\r\n"))
	eventually(t, s.r, "the lines", func() bool { return s.r.has("jsc é𝄞RED after") })
	got := map[string]string{}
	for _, batch := range s.r.named("lines") {
		for _, l := range batch.([]any) {
			m := l.(map[string]any)
			var text strings.Builder
			for _, sp := range m["spans"].([]any) {
				text.WriteString(sp.(map[string]any)["s"].(string))
			}
			if x := text.String(); strings.HasSuffix(x, "RED after") {
				b, _ := json.Marshal(m["spans"])
				got[x[:3]] = string(b)
			}
		}
	}
	for _, p := range []string{"lua", "jsc"} {
		want := `[{"s":"` + p + ` é𝄞"},{"b":true,"fg":"#ff0000","s":"RED"},{"s":" after"}]`
		if got[p] != want {
			t.Errorf("%s: spans %s, want %s", p, got[p], want)
		}
	}
}
