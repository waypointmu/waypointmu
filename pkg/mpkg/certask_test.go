// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/net/certpin"
)

type answers struct {
	say  bool
	seen []Consent
}

func (a *answers) Confirm(c Consent, answer func(bool)) { a.seen = append(a.seen, c); answer(a.say) }

// An offer from the game's self-signed web port is asked about before it is fetched: "no" drops the offer and
// remembers nothing, "yes" remembers the certificate by host and port, and it is not asked again until it changes.
func TestOfferCertificateAsked(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	st, _ := certpin.Open(filepath.Join(t.TempDir(), certpin.FileName))
	m := NewManager(Options{DataDir: t.TempDir(), Certificates: st})
	offers := []gmcpkg.Offer{{ID: "dev/a/one", Version: "1.0.0", URL: srv.URL + "/one"}}
	run := func(a *answers) (keep []gmcpkg.Offer, refused []OfferResult) {
		m.askCertificates(nil, "w", net.JoinHostPort(host, "4201"), false, offers, a, func(k []gmcpkg.Offer, r []OfferResult) {
			keep, refused = k, r
		})
		return
	}
	no := &answers{}
	keep, refused := run(no)
	if len(keep) != 0 || len(refused) != 1 || len(no.seen) != 1 || no.seen[0].Question != QuestionCertificate ||
		len(st.Accepted()) != 0 {
		t.Fatal(keep, refused, no.seen)
	}
	yes := &answers{say: true}
	if keep, _ = run(yes); len(keep) != 1 || len(yes.seen) != 1 || st.Fingerprint(host, port) == "" {
		t.Fatal(keep, yes.seen)
	}
	if keep, _ = run(no); len(keep) != 1 || len(no.seen) != 1 {
		t.Fatal("asked again about an accepted certificate", no.seen)
	}
	if err := st.Trust(host, port, certpin.Fingerprint(nil)); err != nil {
		t.Fatal(err)
	}
	keep, _ = run(no)
	if len(keep) != 0 || len(no.seen) != 2 || no.seen[1].Question != QuestionCertificateChanged {
		t.Fatal("a changed certificate is not warned about", no.seen)
	}
}
