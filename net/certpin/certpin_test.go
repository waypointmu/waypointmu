// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package certpin_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/certpin"
)

// server is a TLS server with httptest's self-signed certificate (valid for 127.0.0.1 and
// example.com); a second call gives a server with a different certificate.
func server(t *testing.T) (host, port, fp string, cert *x509.Certificate) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.StartTLS()
	t.Cleanup(srv.Close)
	h, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	c := srv.Certificate()
	return h, p, certpin.Fingerprint(c.Raw), c
}

// otherServer has a freshly generated certificate, unlike httptest's fixed one.
func otherServer(t *testing.T) (host, port, fp string) {
	t.Helper()
	cert := genCert(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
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
			go func() { _ = c.(*tls.Conn).Handshake(); time.Sleep(200 * time.Millisecond); c.Close() }()
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	return h, p, certpin.Fingerprint(cert.Certificate[0])
}

func dial(host, port string, ck certpin.Check) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := gnet.TLS{Timeout: 3 * time.Second, ServerName: host, Check: &ck}.Dial(ctx, host, port)
	if err == nil {
		c.Close()
	}
	return err
}

func TestVerifyRefusesSelfSigned(t *testing.T) {
	host, port, fp, _ := server(t)
	err := dial(host, port, certpin.Check{Mode: certpin.ModeVerify})
	ce, ok := certpin.AsError(err)
	if !ok {
		t.Fatalf("want a *certpin.Error, got %v", err)
	}
	if ce.Reason != certpin.Untrusted || ce.Fingerprint != fp {
		t.Fatalf("reason %v fp %s, want untrusted %s", ce.Reason, ce.Fingerprint, fp)
	}
	lines := certpin.Explain(ce, "Foo", "/worldset Foo tls=pin", "/worldset Foo tls=insecure")
	if !strings.Contains(strings.Join(lines, "\n"), fp) {
		t.Fatalf("explanation lacks the fingerprint: %q", lines)
	}
}

func TestVerifyAcceptsTrustedRoot(t *testing.T) {
	host, port, _, cert := server(t)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	if err := dial(host, port, certpin.Check{Mode: certpin.ModeVerify, Roots: roots}); err != nil {
		t.Fatal(err)
	}
	// the host name is checked too
	err := dial(host, port, certpin.Check{Mode: certpin.ModeVerify, Host: "not.example.org", Roots: roots})
	if _, ok := certpin.AsError(err); !ok {
		t.Fatalf("wrong host name accepted: %v", err)
	}
}

func TestInsecureAcceptsAnything(t *testing.T) {
	host, port, _, _ := server(t)
	if err := dial(host, port, certpin.Check{Mode: certpin.ModeInsecure}); err != nil {
		t.Fatal(err)
	}
}

func TestPinFirstUseThenRefuseChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), certpin.FileName)
	st, err := certpin.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	host, port, fp, _ := server(t)
	if err := dial(host, port, st.Check(certpin.ModePin, "Foo", host, port)); err != nil {
		t.Fatal(err)
	}
	p, ok := st.Get("foo")
	if !ok || p.Fingerprint != fp {
		t.Fatalf("pin %+v %v, want %s", p, ok, fp)
	}
	// it was saved
	st2, err := certpin.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if p2, _ := st2.Get("FOO"); p2.Fingerprint != fp {
		t.Fatalf("reloaded pin %q, want %q", p2.Fingerprint, fp)
	}
	// the same certificate is accepted again
	if err := dial(host, port, st2.Check(certpin.ModePin, "Foo", host, port)); err != nil {
		t.Fatal(err)
	}
	// another certificate for the same world is refused, and the pin stays
	h2, p2, fp2 := otherServer(t)
	err = dial(h2, p2, st2.Check(certpin.ModePin, "Foo", h2, p2))
	ce, ok := certpin.AsError(err)
	if !ok || ce.Reason != certpin.Changed || ce.Fingerprint != fp2 || ce.Pinned != fp {
		t.Fatalf("changed certificate: %v %+v", err, ce)
	}
	if p, _ := st2.Get("Foo"); p.Fingerprint != fp {
		t.Fatal("pin replaced by a refused certificate")
	}
}

func TestPinOfferedIsTheOneShown(t *testing.T) {
	st, _ := certpin.Open("")
	host, port, fp, _ := server(t)
	err := dial(host, port, st.Check(certpin.ModeVerify, "Foo", host, port))
	ce, ok := certpin.AsError(err)
	if !ok {
		t.Fatal(err)
	}
	st.Offer("Foo", ce.Fingerprint)
	// under pin with an offered fingerprint, a different certificate is refused
	h2, p2, _ := otherServer(t)
	if err := dial(h2, p2, st.Check(certpin.ModePin, "Foo", h2, p2)); err == nil {
		t.Fatal("a certificate other than the one shown was accepted")
	}
	if _, ok := st.Get("Foo"); ok {
		t.Fatal("pinned after a refusal")
	}
	// and the one shown is accepted and pinned
	if err := dial(host, port, st.Check(certpin.ModePin, "Foo", host, port)); err != nil {
		t.Fatal(err)
	}
	if p, _ := st.Get("Foo"); p.Fingerprint != fp {
		t.Fatalf("pin %q, want %q", p.Fingerprint, fp)
	}
}

func TestParseMode(t *testing.T) {
	for in, want := range map[string]certpin.Mode{"": certpin.ModeVerify, "strict": certpin.ModeVerify, "Verify": certpin.ModeVerify,
		"pin": certpin.ModePin, "insecure": certpin.ModeInsecure} {
		if got, err := certpin.ParseMode(in); err != nil || got != want {
			t.Errorf("ParseMode(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := certpin.ParseMode("maybe"); err == nil {
		t.Error("ParseMode(maybe) accepted")
	}
	if certpin.Normalize("aa bb:cc") != "AA:BB:CC" {
		t.Error(certpin.Normalize("aa bb:cc"))
	}
}

// An accepted certificate is an exception, not a lock: one the roots trust passes though it is not the accepted one.
func TestAcceptedAddressStillTakesATrustedCertificate(t *testing.T) {
	host, port, _, cert := server(t)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	old := "AA:BB"
	ck := certpin.AddressCheck(host, old)
	ck.Roots = roots
	if err := dial(host, port, ck); err != nil {
		t.Fatal(err)
	}
	// one the roots do not trust is still reported as changed
	err := dial(host, port, certpin.AddressCheck(host, old))
	if ce, ok := certpin.AsError(err); !ok || ce.Reason != certpin.Changed {
		t.Fatalf("got %v", err)
	}
}
