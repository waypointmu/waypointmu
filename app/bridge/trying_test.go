// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

// lanAddress is an address of this machine that is not loopback: only there does a new world guess
// at TLS.
func lanAddress(t *testing.T) string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("no address but loopback")
	return ""
}

// A new world tries TLS silently and then plain at one address: the player is told of the attempt
// once.
func TestTryingIsSaidOnce(t *testing.T) {
	host := lanAddress(t)
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			fmt.Fprintf(c, "The Lantern Inn\r\n")
		}
	}()
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	h := &heard{}
	b, err := Start(t.TempDir(), "test", &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var w, s struct {
		ID string `json:"id"`
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Lantern", "host": host, "port": port}), &w)
	_ = json.Unmarshal(call(t, b, "connect", map[string]any{"worldId": w.ID}), &s)
	eventually(t, "the game's first line", func() bool { return h.has("lines", "The Lantern Inn") })
	time.Sleep(200 * time.Millisecond)
	h.mu.Lock()
	var printed []string
	for _, e := range h.events {
		if strings.HasPrefix(e, "lines ") {
			printed = append(printed, e)
		}
	}
	all := strings.Join(printed, "\n")
	h.mu.Unlock()
	if n := strings.Count(all, "Trying to connect to"); n != 1 {
		t.Errorf("said %d times:\n%s", n, all)
	}
}
