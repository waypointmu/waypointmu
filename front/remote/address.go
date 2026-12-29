// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Address is where a relay is, as typed or pasted.
type Address struct {
	Host string
	Port int
	Path string // "" is the engine's usual endpoint
	Code string // "" unless the pasted line carried one
}

// DefaultPort is wpmu's squatter port.
const DefaultPort = 10328

// ParseAddress reads "host", "host:port", "wss://host[:port][/path]", each optionally followed by a
// space and a pairing code (the line /relay pair prints). port is used when the text names none:
// DefaultPort when it is 0, and 443 for a wss:// address.
func ParseAddress(text string, port int) (Address, error) {
	bad := errors.New("a host and a port between 1 and 65535 are required")
	f := strings.Fields(text)
	if len(f) == 0 {
		return Address{}, bad
	}
	a := Address{Code: strings.Join(f[1:], " "), Port: port}
	s := f[0]
	if strings.HasPrefix(strings.ToLower(s), "ws://") {
		return Address{}, errors.New("a relay is reached over wss:// (TLS), not ws://")
	}
	scheme := strings.HasPrefix(strings.ToLower(s), "wss://")
	if !scheme {
		if net.ParseIP(s) != nil && strings.Contains(s, ":") {
			s = "[" + s + "]" // a bare IPv6 address
		}
		s = "wss://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return Address{}, bad
	}
	a.Host = u.Hostname()
	if p := u.Port(); p != "" {
		a.Port, err = strconv.Atoi(p)
		if err != nil {
			return Address{}, bad
		}
	} else if a.Port == 0 {
		a.Port = DefaultPort
		if scheme || (u.Path != "" && u.Path != "/") {
			a.Port = 443
		}
	}
	if u.Path != "/" {
		a.Path = u.EscapedPath()
	}
	if a.Port < 1 || a.Port > 65535 {
		return Address{}, bad
	}
	return a, nil
}
