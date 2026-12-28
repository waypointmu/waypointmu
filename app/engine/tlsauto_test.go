// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/net/certpin"
)

// autoPort is one port that behaves as a TLS port to a TLS client (a ClientHello begins with 0x16) and, to a
// plain one, stays silent (mode "silent"), closes ("close") or plays ("play").
type autoPort struct {
	ln          net.Listener
	mode        string
	conns, tlsd atomic.Int32
	mu          sync.Mutex
	plainGot    []byte
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

func newAutoPort(t *testing.T, mode string, cert *tls.Certificate) (*autoPort, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &autoPort{ln: ln, mode: mode}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n := p.conns.Add(1)
			go func() {
				defer c.Close()
				if p.mode == "close" && n == 1 {
					return
				}
				if p.mode == "play" {
					c.Write([]byte("Welcome, plainly\r\n"))
				}
				br := bufio.NewReader(c)
				first, err := br.Peek(1)
				if err != nil {
					return
				}
				if first[0] == 0x16 && cert != nil {
					tc := tls.Server(peeked{c, br}, &tls.Config{Certificates: []tls.Certificate{*cert}})
					if tc.Handshake() != nil {
						return
					}
					p.tlsd.Add(1)
					tc.Write([]byte("Welcome, securely\r\n"))
					buf := make([]byte, 256)
					for {
						if _, err := tc.Read(buf); err != nil {
							return
						}
					}
				}
				buf := make([]byte, 256)
				for {
					n, err := br.Read(buf)
					p.mu.Lock()
					p.plainGot = append(p.plainGot, buf[:n]...)
					p.mu.Unlock()
					if err != nil || first[0] == 0x16 {
						return
					}
				}
			}()
		}
	}()
	return p, ln.Addr().(*net.TCPAddr).Port
}

func shortSilence(t *testing.T, d time.Duration) {
	old := tlsSilence
	tlsSilence = d
	t.Cleanup(func() { tlsSilence = old })
}

// autoCert is a certificate the test's "system roots" do not hold, pinned when trusted is set: the pin is how a
// test gets a handshake that the normal policy accepts.
func autoCert(t *testing.T, e *Engine, port int, cert tls.Certificate, trusted bool) {
	t.Helper()
	if trusted {
		if err := e.pins().Trust("127.0.0.1", strconv.Itoa(port), certpin.Fingerprint(cert.Certificate[0])); err != nil {
			t.Fatal(err)
		}
	}
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "game"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestTLSAutoDetect(t *testing.T) {
	for _, mode := range []string{"silent", "close"} {
		t.Run(mode, func(t *testing.T) {
			shortSilence(t, 200*time.Millisecond)
			cert := selfSigned(t)
			p, port := newAutoPort(t, mode, &cert)
			e, r := newEngine(t)
			var saved atomic.Int32
			e.SetConnectionSaver(func(n ConnectionNote) (bool, error) {
				if n.Name == "auto" && n.Kind == KindTLS && n.NowTLS {
					saved.Add(1)
				}
				return true, nil
			})
			autoCert(t, e, port, cert, true)
			if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "TLS greeting", func() bool { return r.has("Welcome, securely") })
			eventually(t, r, "the line", func() bool { return r.has("Connection: TLS (encrypted).") })
			in := sessionInfo(t, e, "auto")
			if !in.TLS || in.State != "connected" || saved.Load() != 1 || p.conns.Load() != 2 {
				t.Fatalf("info %+v saved %d conns %d", in, saved.Load(), p.conns.Load())
			}
			var ssl bool
			_ = e.Do(func() { w, _ := e.in.World("auto"); ssl = w.SSL })
			if !ssl {
				t.Fatal("the world definition does not say TLS")
			}
		})
	}
}

func TestTLSAutoDetectBadCertificate(t *testing.T) {
	for _, mode := range []string{"silent", "close"} {
		t.Run(mode, func(t *testing.T) {
			shortSilence(t, 200*time.Millisecond)
			cert := selfSigned(t)
			p, port := newAutoPort(t, mode, &cert)
			e, r := newEngine(t)
			if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "refusal", func() bool { return len(r.named("tls-refused")) == 1 })
			eventually(t, r, "ended", func() bool { return sessionInfo(t, e, "auto").State == "ended" })
			if r.has("Welcome, securely") || sessionInfo(t, e, "auto").TLS || p.conns.Load() != 2 {
				t.Fatalf("conns %d\n%s", p.conns.Load(), r.dump())
			}
		})
	}
}

// No TLS attempt once the game has spoken or the player has sent something; a silent plain port stays as it is.
func TestTLSAutoDetectNot(t *testing.T) {
	cert := selfSigned(t)
	t.Run("spoke", func(t *testing.T) {
		shortSilence(t, 100*time.Millisecond)
		p, port := newAutoPort(t, "play", &cert)
		e, r := newEngine(t)
		if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "greeting", func() bool { return r.has("Welcome, plainly") })
		time.Sleep(400 * time.Millisecond)
		if p.conns.Load() != 1 {
			t.Fatalf("conns %d", p.conns.Load())
		}
	})
	t.Run("sent", func(t *testing.T) {
		shortSilence(t, 700*time.Millisecond)
		p, port := newAutoPort(t, "silent", &cert)
		e, r := newEngine(t)
		if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "connected", func() bool { return sessionInfo(t, e, "auto").State == "connected" })
		e.Head().SendLine("auto", "connect me secret")
		time.Sleep(1100 * time.Millisecond)
		p.mu.Lock()
		got := string(p.plainGot)
		p.mu.Unlock()
		if p.conns.Load() != 1 || !strings.Contains(got, "connect me secret") {
			t.Fatalf("conns %d got %q", p.conns.Load(), got)
		}
	})
	t.Run("plain silent", func(t *testing.T) {
		shortSilence(t, 100*time.Millisecond)
		p, port := newAutoPort(t, "silent", nil)
		e, r := newEngine(t)
		if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "attempts", func() bool { return p.conns.Load() == 3 }) // TLS, then a WebSocket
		time.Sleep(300 * time.Millisecond)
		if in := sessionInfo(t, e, "auto"); in.TLS || in.State != "connected" || p.conns.Load() != 3 {
			t.Fatalf("%+v conns %d", in, p.conns.Load())
		}
	})
}
