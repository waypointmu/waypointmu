// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A web request to the self-signed port of an open world's host fails, the player is asked once, and a later
// request passes only after a yes.
func TestWebCertificateAsked(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	port, _ := tlsGame(t)
	e, r := newEngine(t)
	e.o.HTTP = nil // the real client
	if _, err := e.Connect(WorldSpec{Name: "sec", Host: "127.0.0.1", Port: port, TLS: true}); err != nil {
		t.Fatal(err)
	}
	get := func() error {
		res, err := e.webClient(10 * time.Second).Get(srv.URL)
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	for range 2 {
		if get() == nil {
			t.Fatal("accepted a certificate nobody saw")
		}
	}
	eventually(t, r, "question", func() bool { return len(r.named("package.consent")) == 1 })
	qs := e.PendingPackageConsents()
	if len(qs) != 1 || qs[0].Question != "certificate" {
		t.Fatal(qs)
	}
	if err := e.AnswerPackageConsent(qs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "accepted", func() bool { return get() == nil })
}
