// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// A game's web port often has a self-signed certificate. As ssh does for a host key, the player is shown it
// once; the answer is remembered by host and port, and a different certificate later is a warning.

import (
	"context"
	"net"
	"net/url"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/net/certpin"
)

// Consent.Question of a refused web certificate. Both default to "no".
const (
	QuestionCertificate        = "certificate"
	QuestionCertificateChanged = "certificate-changed"
)

// CertQuestion is the question about a refused web certificate (ce.Address set), asked in world.
func CertQuestion(world string, ce *certpin.Error) Consent {
	c := Consent{World: world, Kind: KindStd, Name: ce.Address, Question: QuestionCertificate,
		Title: "Trust the certificate of " + ce.Address + "?",
		Yes:   "trust this certificate", No: "cancel"}
	if ce.Subject != "" {
		c.Lines = append(c.Lines, "Certificate: "+ce.Subject)
	}
	c.Lines = append(c.Lines, "SHA-256 "+ce.Fingerprint)
	if ce.Reason == certpin.Changed {
		c.Question = QuestionCertificateChanged
		c.Title = "WARNING: the certificate of " + ce.Address + " has CHANGED"
		c.Lines = append(c.Lines, "Accepted before: SHA-256 "+ce.Pinned,
			"Someone may be intercepting the connection, or the game renewed its certificate. Ask the game's staff first.")
		return c
	}
	if ce.Err != nil {
		c.Lines = append(c.Lines, "Not verified: "+ce.Err.Error())
	}
	c.Lines = append(c.Lines, "Many games use a self-signed certificate. It is remembered for this address; a different one later is warned about.")
	return c
}

// askCertificates asks about each of the game's own web addresses that offers are fetched from and whose
// certificate does not pass. An offer whose certificate the player does not accept is taken out and reported.
// then runs on the loop, at once when there is nothing to check.
func (m *Manager) askCertificates(j *job, world, origin string, relayed bool, offers []gmcpkg.Offer, asker Asker,
	then func(keep []gmcpkg.Offer, refused []OfferResult)) {
	st := m.o.Certificates
	host, _, _ := net.SplitHostPort(origin)
	address := func(o gmcpkg.Offer) string {
		u, err := url.Parse(o.URL)
		if err != nil || o.Data != nil || u.Scheme != "https" || u.User != nil {
			return ""
		}
		here := loopbackName(u.Hostname())
		if here && relayed || !(strings.EqualFold(u.Hostname(), host) || here && loopbackName(host)) {
			return "" // not fetched from here, or not the game's own host: nothing to ask
		}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		return certpin.Address(u.Hostname(), port)
	}
	var addrs []string
	seen := map[string]bool{}
	for _, o := range offers {
		if a := address(o); a != "" && !seen[a] {
			seen[a] = true
			addrs = append(addrs, a)
		}
	}
	if st == nil || len(addrs) == 0 {
		then(offers, nil)
		return
	}
	run(m, func(context.Context) ([]*certpin.Error, error) {
		ctx, cancel := context.WithTimeout(j.context(), stallFirst)
		defer cancel()
		var out []*certpin.Error
		for _, a := range addrs {
			h, p, _ := net.SplitHostPort(a)
			if ce := st.Probe(ctx, h, p); ce != nil && ce.Fingerprint != "" {
				out = append(out, ce)
			}
		}
		return out, nil
	}, func(asks []*certpin.Error, _ error) {
		declined := map[string]bool{}
		if len(asks) > 0 {
			j.stage(TransferWaiting, "Waiting for your answer…")
		}
		var next func(i int)
		next = func(i int) {
			if i == len(asks) {
				var keep []gmcpkg.Offer
				var refused []OfferResult
				said := map[string]bool{}
				for _, o := range offers {
					a := address(o)
					if !declined[a] {
						keep = append(keep, o)
						continue
					}
					r := OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: "denied", Detail: "certificate not accepted"}
					if !said[a] {
						said[a] = true
						r.Line = "% The game's packages were not downloaded: the certificate of " + a + " was not accepted."
					}
					refused = append(refused, r)
				}
				then(keep, refused)
				return
			}
			ce := asks[i]
			m.askerFor(asker).Confirm(CertQuestion(world, ce), func(yes bool) {
				if yes {
					h, p, _ := net.SplitHostPort(ce.Address)
					if err := st.Trust(h, p, ce.Fingerprint); err != nil {
						m.logf(world, "%% %v", err)
					}
				} else {
					declined[ce.Address] = true
				}
				next(i + 1)
			})
		}
		next(0)
	})
}
