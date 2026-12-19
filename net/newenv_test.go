// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net_test

import (
	"testing"

	"github.com/waypointmu/waypointmu/net/nettest"
	"github.com/waypointmu/waypointmu/net/telnet"
)

func envVV(name, val string) []byte {
	b := append([]byte{0}, name...)
	if val != "" {
		b = append(append(b, 1), val...)
	}
	return b
}

// MNES: NEW-ENVIRON SEND is answered with IS and the requested variables.
func TestNewEnvironMNES(t *testing.T) {
	_, srv, env := newConn(t)
	env.Do(func(e *telnet.EnvInfo) { e.ClientName, e.ClientVer = "GTF", "9.9" })
	srv.Send(nettest.IAC(telnet.DO, telnet.OptNewEnv))
	srv.Expect(nettest.IAC(telnet.WILL, telnet.OptNewEnv))
	ask := []byte{1}
	for _, n := range []string{"CHARSET", "CLIENT_NAME", "CLIENT_VERSION", "MTTS", "TERMINAL_TYPE", "IPADDRESS"} {
		ask = append(append(ask, 0), n...)
	}
	srv.Send(nettest.SB(telnet.OptNewEnv, ask...))
	want := []byte{0}
	for _, p := range [][]byte{envVV("CHARSET", "UTF-8"), envVV("CLIENT_NAME", "GTF"), envVV("CLIENT_VERSION", "9.9"),
		envVV("MTTS", "15"), envVV("TERMINAL_TYPE", "XTERM-256COLOR"), envVV("IPADDRESS", "")} {
		want = append(want, p...)
	}
	srv.Expect(nettest.SB(telnet.OptNewEnv, want...))
}

// A screen reader turned on while connected: the game that negotiated NEW-ENVIRON is told the new MTTS (an INFO,
// RFC 1572), and the next MTTS answer carries bit 64. Turning it on again changes nothing.
func TestScreenReaderInfoAndAnswer(t *testing.T) {
	c, srv, _ := newConn(t)
	srv.Send(nettest.IAC(telnet.DO, telnet.OptNewEnv))
	srv.Expect(nettest.IAC(telnet.WILL, telnet.OptNewEnv))
	if !c.SetScreenReader(true) {
		t.Fatal("SetScreenReader(true) reported no change")
	}
	srv.Expect(nettest.SB(telnet.OptNewEnv, append([]byte{2}, envVV("MTTS", "79")...)...)) // 15 + 64
	if c.SetScreenReader(true) {
		t.Error("setting the same value again reported a change")
	}
	srv.Send(nettest.SB(telnet.OptNewEnv, 1, 0, 'M', 'T', 'T', 'S'))
	srv.Expect(nettest.SB(telnet.OptNewEnv, append([]byte{0}, envVV("MTTS", "79")...)...))
}
