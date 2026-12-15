// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package net_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	gnet "github.com/waypointmu/waypointmu/net"
)

// localhostAddrs is what "localhost" resolves to here; the tests that need both families skip
// without them.
func localhostAddrs(t *testing.T) (v4, v6 bool) {
	t.Helper()
	ips, err := net.DefaultResolver.LookupIPAddr(context.Background(), "localhost")
	if err != nil {
		t.Skipf("localhost does not resolve: %v", err)
	}
	for _, a := range ips {
		if a.IP.To4() != nil {
			v4 = true
		} else {
			v6 = true
		}
	}
	return
}

// listen accepts on addr ("127.0.0.1:0", "[::1]:0") and answers each connection with "hi\n".
func listen(t *testing.T, addr string) (port string) {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", addr, err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("hi\n"))
			c.Close()
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port
}

// closedPort is a port nothing listens on, in either family.
func closedPort(t *testing.T) string {
	t.Helper()
	for range 20 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(ln.Addr().String())
		ln.Close()
		if l6, err := net.Listen("tcp", "[::1]:"+port); err == nil {
			l6.Close()
			return port
		} else if !strings.Contains(err.Error(), "address already in use") {
			return port // no IPv6 loopback: the port is closed there too
		}
	}
	t.Fatal("no free port")
	return ""
}

type traceLog struct {
	mu        sync.Mutex
	tries     []string
	failed    []string
	connected string
}

func (l *traceLog) trace() *gnet.DialTrace {
	return &gnet.DialTrace{
		Try: func(a string) { l.mu.Lock(); l.tries = append(l.tries, a); l.mu.Unlock() },
		Failed: func(a string, err error) {
			l.mu.Lock()
			l.failed = append(l.failed, a+" "+gnet.Reason(err))
			l.mu.Unlock()
		},
		Connected: func(a string) { l.mu.Lock(); l.connected = a; l.mu.Unlock() },
	}
}

func dialTCP(t *testing.T, host, port string, l *traceLog) (net.Conn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if l != nil {
		ctx = gnet.WithDialTrace(ctx, l.trace())
	}
	return gnet.TCP{Timeout: 5 * time.Second}.Dial(ctx, host, port)
}

// A game listening only on 127.0.0.1 is reached by the name localhost, even where localhost
// resolves to ::1 first (macOS): ::1 is refused and 127.0.0.1 is tried.
func TestDialLocalhostReachesIPv4Only(t *testing.T) {
	if v4, _ := localhostAddrs(t); !v4 {
		t.Skip("localhost has no IPv4 address here")
	}
	port := listen(t, "127.0.0.1:0")
	var l traceLog
	c, err := dialTCP(t, "localhost", port, &l)
	if err != nil {
		t.Fatalf("dial localhost %s: %v (tried %v)", port, err, l.tries)
	}
	c.Close()
	if l.connected != "127.0.0.1 "+port {
		t.Fatalf("connected to %q, want 127.0.0.1 %s (tried %v, failed %v)", l.connected, port, l.tries, l.failed)
	}
}

// The other way round: a game listening only on ::1.
func TestDialLocalhostReachesIPv6Only(t *testing.T) {
	if _, v6 := localhostAddrs(t); !v6 {
		t.Skip("localhost has no IPv6 address here")
	}
	port := listen(t, "[::1]:0")
	var l traceLog
	c, err := dialTCP(t, "localhost", port, &l)
	if err != nil {
		t.Fatalf("dial localhost %s: %v (tried %v)", port, err, l.tries)
	}
	c.Close()
	if l.connected != "::1 "+port {
		t.Fatalf("connected to %q, want ::1 %s", l.connected, port)
	}
}

// When every address refuses, the error names each one and why, and unwraps to the errno.
func TestDialAllRefusedNamesEachAddress(t *testing.T) {
	v4, v6 := localhostAddrs(t)
	port := closedPort(t)
	var l traceLog
	_, err := dialTCP(t, "localhost", port, &l)
	var de *gnet.DialError
	if !errors.As(err, &de) {
		t.Fatalf("want a *DialError, got %T %v", err, err)
	}
	want := 0
	if v4 {
		want++
		if !strings.Contains(err.Error(), "127.0.0.1 connection refused") {
			t.Fatalf("error %q does not name 127.0.0.1", err)
		}
	}
	if v6 {
		want++
		if !strings.Contains(err.Error(), "::1 connection refused") {
			t.Fatalf("error %q does not name ::1", err)
		}
	}
	if len(de.Attempts) != want || !strings.HasPrefix(err.Error(), "localhost "+port+":") {
		t.Fatalf("attempts %+v, error %q", de.Attempts, err)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("%v is not ECONNREFUSED", err)
	}
	if len(l.failed) != want {
		t.Fatalf("trace failed %v", l.failed)
	}
	// a literal address: one attempt, said plainly
	_, err = dialTCP(t, "127.0.0.1", port, nil)
	if err == nil || err.Error() != "127.0.0.1 "+port+": connection refused" {
		t.Fatalf("literal address error %q", err)
	}
}

// Happy Eyeballs: an address that does not answer does not hold up the next one, which starts
// after the attempt delay; the timeout covers all the attempts together.
func TestDialRacesPastAHangingAddress(t *testing.T) {
	port := listen(t, "127.0.0.1:0")
	// 10.255.255.1 is a non-routable address: a connect to it hangs (or fails at once where
	// there is no route); either way 127.0.0.1 must win well inside the timeout.
	addrs := []string{"10.255.255.1", "127.0.0.1"}
	var l traceLog
	ctx := gnet.WithDialTrace(context.Background(), l.trace())
	start := time.Now()
	c, err := gnet.DialAddrs(ctx, "game.test", port, addrs, 5*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c.Close()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v: the second address waited for the first", d)
	}
	if l.connected != "127.0.0.1 "+port || len(l.tries) != 2 {
		t.Fatalf("connected %q tries %v", l.connected, l.tries)
	}
}

// The resolver's order is kept with the families interleaved (RFC 8305 section 4).
func TestInterleave(t *testing.T) {
	ips := []net.IPAddr{{IP: net.ParseIP("::1")}, {IP: net.ParseIP("2001:db8::2")}, {IP: net.ParseIP("127.0.0.1")},
		{IP: net.ParseIP("::1")}, {IP: net.ParseIP("10.0.0.2")}}
	got := strings.Join(gnet.Interleave(ips), " ")
	if got != "::1 127.0.0.1 2001:db8::2 10.0.0.2" {
		t.Fatalf("order %q", got)
	}
	ips = []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}, {IP: net.ParseIP("::1")}}
	if got := strings.Join(gnet.Interleave(ips), " "); got != "127.0.0.1 ::1" {
		t.Fatalf("order %q", got)
	}
}

// localhostCert is a certificate for the name localhost only (no IP addresses), so it verifies
// only when the check is against the name.
func localhostCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

// TLS to a name: whichever address answers, SNI and the certificate check use the name.
func TestTLSDialUsesTheHostName(t *testing.T) {
	if v4, _ := localhostAddrs(t); !v4 {
		t.Skip("localhost has no IPv4 address here")
	}
	cert, pool := localhostCert(t)
	sni := make(chan string, 4)
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		sni <- h.ServerName
		return nil, nil
	}}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Write([]byte("hi\n")); c.Close() }()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	var l traceLog
	ctx, cancel := context.WithTimeout(gnet.WithDialTrace(context.Background(), l.trace()), 10*time.Second)
	defer cancel()
	c, err := gnet.TLS{Timeout: 5 * time.Second, Verify: true, Config: &tls.Config{RootCAs: pool}}.Dial(ctx, "localhost", port)
	if err != nil {
		t.Fatalf("TLS dial localhost: %v", err)
	}
	c.Close()
	if got := <-sni; got != "localhost" {
		t.Fatalf("SNI %q, want localhost", got)
	}
	if l.connected != "127.0.0.1 "+port {
		t.Fatalf("connected %q", l.connected)
	}
}
