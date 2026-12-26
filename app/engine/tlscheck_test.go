// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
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
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/net/certpin"
)

// tlsGame is a TLS game with a freshly made self-signed certificate.
func tlsGame(t *testing.T) (port int, fp string) {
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
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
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
			go func() {
				if c.(*tls.Conn).Handshake() == nil {
					c.Write([]byte("Welcome to the TLS game\r\n"))
				}
				buf := make([]byte, 512)
				for {
					if _, err := c.Read(buf); err != nil {
						c.Close()
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, certpin.Fingerprint(der)
}

func TestTLSRefusedAskedPinned(t *testing.T) {
	port, fp := tlsGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "sec", Host: "127.0.0.1", Port: port, TLS: true}); err != nil {
		t.Fatal(err)
	}
	// strict (the default) refuses the self-signed certificate: the fingerprint is in the session and the window is asked
	eventually(t, r, "refusal", func() bool { return r.has("SHA-256 fingerprint: " + fp) })
	eventually(t, r, "tls-refused event", func() bool { return len(r.named("tls-refused")) == 1 })
	q := r.named("tls-refused")[0].(map[string]any)
	if q["fingerprint"] != fp || q["reason"] != "untrusted" || q["world"] != "sec" {
		t.Fatalf("question %+v", q)
	}
	if r.has("Welcome to the TLS game") {
		t.Fatal("connected through a refused certificate")
	}

	// Pin and connect: the certificate shown is pinned, and the reconnect works
	got, err := e.TrustCertificate("sec", "pin")
	if err != nil || got != fp {
		t.Fatalf("TrustCertificate = %q, %v; want %s", got, err, fp)
	}
	if _, err := e.Reconnect("sec"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("Welcome to the TLS game") })

	// the answer is remembered by host and port: another world at the address connects, the same world at
	// another port is asked about as new
	if _, ok := e.pins().Pinned("127.0.0.1", strconv.Itoa(port)); !ok {
		t.Fatal("not remembered by host and port")
	}
	port2, fp2 := tlsGame(t)
	if err := e.Disconnect("sec"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Connect(WorldSpec{Name: "sec", Host: "127.0.0.1", Port: port2, TLS: true, TLSVerify: "pin"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "second port", func() bool { return len(r.named("tls-refused")) == 2 })
	q = r.named("tls-refused")[1].(map[string]any)
	if q["reason"] != "untrusted" || q["fingerprint"] != fp2 {
		t.Fatalf("question %+v", q)
	}
	// that address showing another certificate than the one accepted is a warning
	if err := e.pins().Trust("127.0.0.1", strconv.Itoa(port2), fp); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Reconnect("sec"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "changed", func() bool { return len(r.named("tls-refused")) == 3 })
	q = r.named("tls-refused")[2].(map[string]any)
	if q["reason"] != "changed" || q["fingerprint"] != fp2 || q["pinned"] != fp {
		t.Fatalf("question %+v", q)
	}
	if !strings.Contains(r.dump(), "has CHANGED") {
		t.Fatalf("no warning:\n%s", r.dump())
	}

	// insecure connects with a warning and forgets the pin
	if _, err := e.TrustCertificate("sec", "insecure"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Reconnect("sec"); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "insecure warning", func() bool { return r.has("is not checked (insecure)") })
	if _, ok := e.pins().Pinned("127.0.0.1", strconv.Itoa(port2)); !ok {
		t.Fatal("turning checking off for a world forgot the address's certificate")
	}
}
