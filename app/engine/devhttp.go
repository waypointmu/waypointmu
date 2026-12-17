// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"strings"

	"github.com/waypointmu/waypointmu/perm"
)

// ---- downloads over plain http ----

// allowHTTP is fetch's AllowHTTP for a package's downloads: only when the game runs on this machine
// (the world's host or the address the connection reached is loopback), and the world was opened as
// a local development game or TF's %cmcp_dev_loopback_http is on.
func (e *Engine) allowHTTP(p perm.Principal) bool {
	s := e.sessions[p.World]
	if s == nil {
		return false
	}
	local := loopbackHost(s.world.Host) || loopbackHost(addrHost(s.addr))
	if !local {
		return false
	}
	if e.devHTTP[p.World] {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(e.in.Var("cmcp_dev_loopback_http"))) {
	case "on", "1", "yes", "true":
		return true
	}
	return false
}

// loopbackHost reports a host name or address on this machine.
func loopbackHost(h string) bool {
	h = strings.ToLower(hostOnly(h))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func hostOnly(h string) string { return strings.Trim(strings.TrimSpace(h), "[]") }

// addrHost is the address part of a session's "ip port".
func addrHost(addr string) string {
	if f := strings.Fields(addr); len(f) > 0 {
		return hostOnly(f[0])
	}
	return ""
}
