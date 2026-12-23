// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"net"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// heardGame is a game that turns GMCP on and keeps everything the client sends it.
func heardGame(t *testing.T, s screenTest, world string) (conn net.Conn, heard func() string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	conns := make(chan net.Conn, 1)
	var mu sync.Mutex
	var got []byte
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
			n, err := c.Read(buf)
			mu.Lock()
			got = append(got, buf[:n]...)
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	if _, err := s.e.Connect(WorldSpec{Name: world, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has(world + "|game|hello from the game") })
	conn = <-conns
	t.Cleanup(func() { conn.Close() })
	return conn, func() string {
		mu.Lock()
		defer mu.Unlock()
		return string(got)
	}
}

// installStd installs an unsigned-by-the-root package into world and says yes to its question.
func installStd(t *testing.T, s screenTest, world, id, lang, permissions, src string) {
	t.Helper()
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"`+id+`","kind":"world","version":"1.0.0","title":"t","scope":"world",
		"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
		"permissions":[`+permissions+`],
		"entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`, map[string]string{"main." + lang: src})
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.e.PackageInstallData(world, "p.mudcpk", base64.StdEncoding.EncodeToString(b))
		done <- err
	}()
	eventually(t, s.r, "the install question for "+id, func() bool { return len(s.e.PendingPackageConsents()) > 0 })
	if err := s.e.AnswerPackageConsent(s.e.PendingPackageConsents()[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A package that declares waypointmu-engine/gmcp:supports asks the game for packages, in either
// language; one that does not declare it is refused.
func TestStdGMCPSupports(t *testing.T) {
	const declared = `{"name":"waypointmu-engine/gmcp:supports","reason":"ask the game for your health"}`
	script := map[string]string{
		"js":  `export function start() { wpmu.gmcp.supports.add("Waypoint.%s 1"); }`,
		"lua": `function start() assert(wpmu.gmcp.supports.add("Waypoint.%s 1")) end`,
	}
	for _, lang := range []string{"js", "lua"} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			_, heard := heardGame(t, s, "gm")
			installStd(t, s, "gm", "me/silent", lang, "", strings.Replace(script[lang], "%s", "Silent", 1))
			installStd(t, s, "gm", "me/asker", lang, declared, strings.Replace(script[lang], "%s", "Asked", 1))
			eventually(t, s.r, "Core.Supports.Add", func() bool { return strings.Contains(heard(), "Waypoint.Asked 1") })
			if strings.Contains(heard(), "Waypoint.Silent") {
				t.Fatalf("a package without the permission changed Core.Supports:\n%q", heard())
			}
		})
	}
}

// The built-in cairn's gmcp.send (JavaScript) reaches the game for a package that declares
// waypointmu-engine/gmcp:<name>. Findings kept in view here: JS lets an undeclared package send as
// well (perm's stdImplicit gives every world package gmcp:<name>), and Lua's check (lang/lua
// abi_bind.go, Runtime.may, grants only) refuses a declared one, so there is no Lua case yet.
func TestStdCairnGMCPSendJS(t *testing.T) {
	const declared = `{"name":"waypointmu-engine/gmcp:Comm.Channel.List","reason":"list the channels"}`
	s := newScreenEngine(t, false)
	_, heard := heardGame(t, s, "gm")
	installStd(t, s, "gm", "me/asker", "js", declared,
		`import * as cairn from "cairn"; export function start() { cairn.gmcp.send("Comm.Channel.List"); cairn.gmcp.send("Comm.Channel.Redirect", { channel: "x" }); }`)
	eventually(t, s.r, "Comm.Channel.Redirect", func() bool {
		return strings.Contains(heard(), "Comm.Channel.List") && strings.Contains(heard(), `Comm.Channel.Redirect {"channel":"x"}`)
	})
}
