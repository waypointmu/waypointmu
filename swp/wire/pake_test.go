// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
)

// pairCert is a certificate for localhost and the pool that trusts it (and nothing else does).
func pairCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}

func tlsServe(t *testing.T, cert tls.Certificate, h http.Handler) string {
	t.Helper()
	ts := httptest.NewUnstartedServer(h)
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	ts.Config.ErrorLog = nil
	ts.StartTLS()
	t.Cleanup(ts.Close)
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	return port
}

// pairRig is a relay with its own certificate.
func pairRig(t *testing.T, mod func(*ServerConfig)) (r *rig, address, fp string, pool *x509.CertPool) {
	t.Helper()
	cert, pool := pairCert(t)
	fp = tlsutil.Fingerprint(cert.Certificate[0])
	r = newRig(t, func(c *ServerConfig) {
		c.TLSBinding = []byte(fp)
		if mod != nil {
			mod(c)
		}
	})
	return r, "wss://127.0.0.1:" + tlsServe(t, cert, r.srv.Handler()) + "/tfsp", fp, pool
}

func pairNow(t *testing.T, address, code string, pool *x509.CertPool) (Paired, []byte, error) {
	t.Helper()
	key, _ := auth.GenerateKey()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := Pair(ctx, address, PairOptions{Key: key, Code: code, DeviceName: "phone", RootCAs: pool})
	return p, key, err
}

func TestPairThenPinnedLogin(t *testing.T) {
	r, address, fp, _ := pairRig(t, nil)
	code, _, _ := r.as.NewPairingRole(0, "viewer")
	// an older code is waiting too: the newest is offered first, and either works
	_, _, _ = r.as.NewPairing()
	p, key, err := pairNow(t, address, strings.ToLower(code), nil)
	if err != nil || p.Fingerprint != fp {
		t.Fatalf("pair: %v %+v", err, p)
	}
	c, err := Dial(context.Background(), address, ClientOptions{Key: key, PinnedFingerprint: p.Fingerprint, VerifyRoots: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Role() != "viewer" {
		t.Fatalf("role %q", c.Role())
	}
	// single use
	if _, _, err := pairNow(t, address, code, nil); err == nil {
		t.Fatal("a used code paired again")
	}
}

func TestPairWrongAndExpiredCode(t *testing.T) {
	r, address, _, _ := pairRig(t, nil)
	now := time.Now()
	r.as.SetClock(func() time.Time { return now })
	code, _, _ := r.as.NewPairing()
	if _, _, err := pairNow(t, address, "AAAA-BBBB", nil); !errors.Is(err, ErrPairCode) {
		t.Fatalf("wrong code: %v", err)
	}
	now = now.Add(auth.PairCodeTTL + time.Second)
	_, _, err := pairNow(t, address, code, nil)
	var pe *ProtoError
	if !errors.As(err, &pe) || !strings.Contains(pe.Message, "no pairing code waiting") {
		t.Fatalf("expired: %v", err)
	}
	if devs, _ := r.as.Devices(); len(devs) != 0 {
		t.Fatalf("devices %v", devs)
	}
}

func TestPairWrongGuessesBurnAndLock(t *testing.T) {
	r, address, _, _ := pairRig(t, nil)
	code, _, _ := r.as.NewPairing()
	for range auth.MaxFailures {
		if _, _, err := pairNow(t, address, "AAAA-BBBB", nil); !errors.Is(err, ErrPairCode) {
			t.Fatal(err)
		}
	}
	_, _, err := pairNow(t, address, code, nil)
	var pe *ProtoError
	if !errors.As(err, &pe) || pe.Code != proto.ErrRateLimited {
		t.Fatalf("expected rate limited, got %v", err)
	}
	// and the code itself is spent for every address
	if _, err := r.as.PairStart("10.1.1.1"); !errors.Is(err, auth.ErrNoPairing) {
		t.Fatalf("still offered: %v", err)
	}
}

// impostor terminates TLS with its own certificate and passes every message on to the relay.
func impostor(t *testing.T, cert tls.Certificate, relay string, seen *[]string, tamper func(string) string) string {
	t.Helper()
	port := tlsServe(t, cert, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		down, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer down.CloseNow()
		ctx := req.Context()
		up, _, err := websocket.Dial(ctx, relay, &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}})
		if err != nil {
			return
		}
		defer up.CloseNow()
		pipe := func(from, to *websocket.Conn, record bool) {
			for {
				typ, data, err := from.Read(ctx)
				if err != nil {
					_ = to.Close(websocket.StatusNormalClosure, "")
					return
				}
				if record {
					*seen = append(*seen, string(data))
					if tamper != nil {
						data = []byte(tamper(string(data)))
					}
				}
				if to.Write(ctx, typ, data) != nil {
					return
				}
			}
		}
		go pipe(up, down, false)
		pipe(down, up, true)
	}))
	return "wss://127.0.0.1:" + port + "/tfsp"
}

func TestPairThroughAnImpostorFails(t *testing.T) {
	r, address, _, _ := pairRig(t, nil)
	code, _, _ := r.as.NewPairing()
	cert, _ := pairCert(t)
	var seen []string
	middle := impostor(t, cert, address, &seen, nil)
	if _, _, err := pairNow(t, middle, code, nil); !errors.Is(err, ErrPairCode) {
		t.Fatalf("through an impostor: %v", err)
	}
	if devs, _ := r.as.Devices(); len(devs) != 0 {
		t.Fatalf("devices %v", devs)
	}
	plain := strings.ReplaceAll(code, "-", "")
	for _, m := range seen {
		if strings.Contains(m, code) || strings.Contains(m, plain) || strings.Contains(m, TPairFinish) {
			t.Fatalf("the client gave away %q", m)
		}
	}
	// the code still works on the real connection
	if _, _, err := pairNow(t, address, code, nil); err != nil {
		t.Fatal(err)
	}
}

// An impostor with a certificate the client's system trusts for its own name cannot use that to
// borrow the relay's name binding.
func TestPairHostBindingNeedsTheRelaysName(t *testing.T) {
	r, address, _, _ := pairRig(t, func(c *ServerConfig) { c.PublicURL = "wss://relay.example.org/tfsp" })
	code, _, _ := r.as.NewPairing()
	cert, pool := pairCert(t)
	var seen []string
	middle := strings.Replace(impostor(t, cert, address, &seen, nil), "127.0.0.1", "localhost", 1)
	if _, _, err := pairNow(t, middle, code, pool); !errors.Is(err, ErrPairCode) {
		t.Fatalf("name borrowed: %v", err)
	}
}

// Behind a TLS proxy the client sees the proxy's certificate: with the relay's public address set and
// a certificate the client trusts, pairing binds to the name and nothing is pinned.
func TestPairBehindAProxy(t *testing.T) {
	cert, pool := pairCert(t)
	var relayURL string
	r := newRig(t, func(c *ServerConfig) {
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	})
	back, _ := url.Parse(r.ts.URL)
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(back)
		p.Out.URL.Path = "/tfsp" // the proxy strips its prefix
		p.SetXForwarded()
	}}
	port := tlsServe(t, cert, proxy)
	relayURL = "wss://localhost:" + port + "/relay/tfsp"

	// not configured: refused with a reason, and no code spent
	code, _, _ := r.as.NewPairing()
	_, _, err := pairNow(t, relayURL, code, pool)
	var pe *ProtoError
	if !errors.As(err, &pe) || !strings.Contains(pe.Message, "squatter_public_url") {
		t.Fatalf("unconfigured: %v", err)
	}

	r.srv.cfg.PublicURL = relayURL
	// a client that does not trust the certificate never accepts the name binding
	if _, _, err := pairNow(t, relayURL, code, nil); err == nil {
		t.Fatal("paired by name over an unverified certificate")
	}
	p, key, err := pairNow(t, relayURL, code, pool)
	if err != nil || p.Fingerprint != "" {
		t.Fatalf("pair: %v %+v", err, p)
	}
	c, err := Dial(context.Background(), relayURL, ClientOptions{Key: key, VerifyRoots: true, RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if _, err := Dial(context.Background(), relayURL, ClientOptions{Key: key, VerifyRoots: true}); err == nil {
		t.Fatal("unverified certificate accepted for a relay paired by name")
	}
}

func TestClientIPBehindProxies(t *testing.T) {
	s := &Server{cfg: ServerConfig{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("10.0.0.0/24")}}}
	for _, c := range []struct{ peer, header, want string }{
		{"127.0.0.1:5", "203.0.113.7", "203.0.113.7"},
		{"127.0.0.1:5", "1.2.3.4, 203.0.113.7, 10.0.0.2", "203.0.113.7"}, // what the client claimed is ignored
		{"127.0.0.1:5", "nonsense", "127.0.0.1"},
		{"127.0.0.1:5", "", "127.0.0.1"},
		{"198.51.100.9:5", "203.0.113.7", "198.51.100.9"}, // not a trusted proxy
	} {
		req := &http.Request{RemoteAddr: c.peer, Header: http.Header{}, Body: io.NopCloser(nil)}
		if c.header != "" {
			req.Header.Set("X-Forwarded-For", c.header)
		}
		if got := s.clientIP(req); got != c.want {
			t.Fatalf("%s %q: %q, want %q", c.peer, c.header, got, c.want)
		}
	}
}
