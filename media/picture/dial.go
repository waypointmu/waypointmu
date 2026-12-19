// SPDX-License-Identifier: GPL-3.0-or-later

package picture

import (
	"context"
	"net"
)

type ctxKey struct{}

// dialPolicy rides the request context to the dialler.
type dialPolicy struct {
	pol        Policy
	ownPrivate bool
	used       *bool // set when a private address was dialled
}

func withPolicy(ctx context.Context, d *dialPolicy) context.Context {
	return context.WithValue(ctx, ctxKey{}, d)
}

func (f *Fetcher) lookup(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if f.c.Lookup != nil {
		return f.c.Lookup(ctx, host)
	}
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// Public reports whether ip is an address a game may point a picture at: not loopback, private,
// link-local, multicast or unspecified.
func Public(ip net.IP) bool {
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	// carrier-grade NAT 100.64/10 and 0/8 are not public either
	if ip4 := ip.To4(); ip4 != nil && (ip4[0] == 0 || (ip4[0] == 100 && ip4[1]&0xc0 == 64)) {
		return false
	}
	return true
}

// ownPrivate reports whether the world's own host is itself loopback or private (a game on this
// machine or the LAN), which lets that host serve pictures from there.
func (f *Fetcher) ownPrivate(ctx context.Context, p Policy) bool {
	if p.OwnHost == "" {
		return false
	}
	ips, err := f.lookup(ctx, p.OwnHost)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if Public(ip) {
			return false
		}
	}
	return true
}

// dialContext resolves the host itself and dials only an address that passes, so the address
// checked is the address connected to (a second lookup by the dialler cannot give another answer).
func (f *Fetcher) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrBadURL
	}
	dp, _ := ctx.Value(ctxKey{}).(*dialPolicy)
	ips, err := f.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	privOK := dp != nil && dp.ownPrivate && OwnHost(host, dp.pol.OwnHost)
	var last error = ErrBlocked
	for _, ip := range ips {
		if !Public(ip) && !privOK {
			continue
		}
		var c net.Conn
		target := net.JoinHostPort(ip.String(), port)
		if f.c.Dial != nil {
			c, err = f.c.Dial(ctx, network, target)
		} else {
			d := net.Dialer{Timeout: Timeout, KeepAlive: -1}
			c, err = d.DialContext(ctx, network, target)
		}
		if err == nil {
			if !Public(ip) && dp != nil {
				*dp.used = true
			}
			return c, nil
		}
		last = err
	}
	return nil, last
}
