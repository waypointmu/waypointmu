// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package engine

// Web certificates (scripts' requests, package downloads, pictures) follow the same rule as a world's connection:
// the certificate accepted for that host and port, else the system's roots. A download never accepts one. When the
// refused address is on the host of an open world the player is asked, once a run, and a later try uses the answer.

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

type webTransport = *http.Transport

// GuardTransport makes a transport's https connections follow the rule.
func (e *Engine) GuardTransport(tr *http.Transport) {
	certpin.GuardTransport(tr,
		func(host, port string) string { return e.pins().Fingerprint(host, port) },
		func(ce *certpin.Error) {
			c := *ce
			go e.post(func() { e.askWebCertificate(&c) })
		})
}

// webClient is the client for web requests: Options.HTTP when the program gave one.
func (e *Engine) webClient(timeout time.Duration) fetch.HTTPClient {
	if e.o.HTTP != nil {
		return e.o.HTTP
	}
	e.tls.webOnce.Do(func() {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		e.GuardTransport(tr)
		e.tls.web = tr
	})
	return &http.Client{Transport: e.tls.web, Timeout: timeout}
}

// packageHTTP is how the standard's repositories and offers are fetched.
func (e *Engine) packageHTTP() gmcpkg.HTTPOptions {
	return gmcpkg.HTTPOptions{Client: e.webClient(10 * time.Minute)}
}

// packageCertificates is where the package manager asks about a game's web certificate (nil when the program
// supplies the client: its downloads are its own affair).
func (e *Engine) packageCertificates() *certpin.Store {
	if e.o.HTTP != nil {
		return nil
	}
	return e.pins()
}

// askWebCertificate asks the player about a refused web certificate of an open world's host. Loop only.
func (e *Engine) askWebCertificate(ce *certpin.Error) {
	host, port, err := net.SplitHostPort(ce.Address)
	if err != nil || ce.Fingerprint == "" {
		return
	}
	key := ce.Address + " " + ce.Fingerprint
	if e.tls.webSeen[key] {
		return
	}
	for _, s := range e.order {
		if !strings.EqualFold(strings.Trim(s.world.Host, "[]"), host) {
			continue
		}
		if e.tls.webSeen == nil {
			e.tls.webSeen = map[string]bool{}
		}
		e.tls.webSeen[key] = true
		e.echoTo(s, "", "% A download was refused: "+ce.Error()+".")
		pkgAsker{e}.Confirm(mpkg.CertQuestion(s.id(), ce), func(yes bool) {
			if !yes {
				return
			}
			if err := e.pins().Trust(host, port, ce.Fingerprint); err != nil {
				e.echo("% " + err.Error())
				return
			}
			e.echo("% Accepted the certificate of " + ce.Address + ". Try the download again.")
		})
		return
	}
}
