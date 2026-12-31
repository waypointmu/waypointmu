// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package wire

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"

	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/swp/tlsutil"
)

// DialRoots replaces the system's roots (tests).
type DialRoots struct {
	RootCAs *x509.CertPool
}

// dial connects for a passphrase pairing, accepting any certificate and noting it: seen reports
// its fingerprint and whether it is valid for the address's name. The caller decides, before it
// sends anything of the player's.
func (o DialRoots) dial(ctx context.Context, u *url.URL) (*websocket.Conn, func() (string, bool), error) {
	var fingerprint string
	verified := false
	cfg := &tls.Config{MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: true, // #nosec G402 -- judged by the caller, and the exchange is bound to it
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("wire: server presented no certificate")
			}
			fingerprint = tlsutil.Fingerprint(cs.PeerCertificates[0].Raw)
			inter := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				inter.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: o.RootCAs, DNSName: u.Hostname(), Intermediates: inter})
			verified = err == nil
			return nil
		},
	}
	ws, _, err := websocket.Dial(ctx, u.String(), dialOptions(&http.Client{Transport: &http.Transport{TLSClientConfig: cfg,
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}}))
	return ws, func() (string, bool) { return fingerprint, verified }, err
}
