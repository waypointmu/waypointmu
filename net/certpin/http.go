// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package certpin

// The same policy for web addresses. A browser build has no say in certificates.

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

const handshakeTimeout = 20 * time.Second

// GuardTransport makes tr's https connections follow the address policy: the certificate accepted
// for that host:port and no other, else the system's roots. A refusal is a *Error with Address set;
// refused (may be nil) hears of it, on the dialing goroutine. Nothing is ever accepted here.
// tr's DialContext, when set, still makes the connection. A connection through a proxy does not come
// this way and is checked against the system's roots.
func GuardTransport(tr *http.Transport, accepted func(host, port string) string, refused func(*Error)) {
	dial := tr.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	}
	base := tr.TLSClientConfig
	tr.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		fp := ""
		if accepted != nil {
			fp = accepted(host, port)
		}
		raw, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		tc, err := handshake(ctx, raw, base, host, port, fp)
		if err != nil {
			raw.Close()
			if ce, ok := AsError(err); ok && refused != nil {
				refused(ce)
			}
			return nil, err
		}
		return tc, nil
	}
}

func handshake(ctx context.Context, raw net.Conn, base *tls.Config, host, port, accepted string) (*tls.Conn, error) {
	ck := AddressCheck(host, accepted)
	var cfg *tls.Config
	if base != nil {
		if base.ServerName != "" {
			ck.Host = base.ServerName
		}
		ck.Roots = base.RootCAs
		cfg = base.Clone()
		cfg.ServerName = ck.Host
	}
	tc := tls.Client(raw, ck.Apply(cfg))
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	if err := tc.HandshakeContext(ctx); err != nil {
		if ce, ok := AsError(err); ok {
			ce.Address = Address(host, port)
		}
		return nil, err
	}
	return tc, nil
}

// Probe handshakes with host:port and returns the refusal, nil when the certificate passes (or the
// server cannot be reached: the request itself will say so). Nothing is sent.
func (s *Store) Probe(ctx context.Context, host, port string) *Error {
	raw, err := (&net.Dialer{Timeout: handshakeTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return nil
	}
	defer raw.Close()
	_, err = handshake(ctx, raw, nil, host, port, s.Fingerprint(host, port))
	ce, _ := AsError(err)
	return ce
}
