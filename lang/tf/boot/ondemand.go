// SPDX-License-Identifier: GPL-3.0-or-later

package boot

// ondemand.go: libraries fetched when a feature first needs them (pkg.Need.OnDemand; ruling R6,
// docs/design/16 2.6 and 25 4.4). Start-up offers only the start needs (tf-lib, cairn-tf); the CMCP
// 0.2 presentation is offered when a game first offers CMCP 0.2, the JS UI library when JavaScript
// first runs, Mudlet's Lua library when a Mudlet package chooses it (pkg/mpkg). Every download is
// still verified (signature and sha256, pkg.Libs) and installed only with the person's consent.
//
// Without a person (headless, no terminal) nothing is asked and nothing on demand is downloaded:
// the feature is told "deferred", it falls back (plain text, the built-in screens, native Lua), and
// the library is named once per session with the command that installs it.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/itsnotyoutoday/waypointmu/ledger"
	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// Results of Offer.
const (
	OfferOK        = "ok"        // usable already; nothing was asked
	OfferInstalled = "installed" // the person said yes and it was installed
	OfferDeclined  = "declined"  // the person said no, now or earlier (the ledger)
	OfferDeferred  = "deferred"  // nobody can be asked (headless); nothing downloaded
	OfferOffline   = "offline"   // the registry could not be reached; asked again next time
	OfferFailed    = "failed"    // the download or its check failed
	OfferUnknown   = "unknown"   // not a library this client uses
)

// Usable reports whether a library can be used now (found in range).
func (b *Boot) Usable(id string) bool { return b.state(id) == "ok" }

// Interactive reports whether a person can answer questions.
func (b *Boot) Interactive() bool { return b.cfg.Interactive }

// Offer asks for one library a feature needs now, why being the feature's reason in a sentence
// ("Valhalla offers CMCP 0.2 screens, which need the cmcp-0.2 library."). It is meant for
// on-demand libraries but works for any need. done runs on the engine loop with one of the Offer
// results; concurrent offers of one library share one question. A "no" is recorded in the ledger
// (the ledger is shared by both clients), so the feature is not asked about again until
// /lib decide <id> ask or /lib install <id>.
func (b *Boot) Offer(id, why string, done func(result string)) {
	if done == nil {
		done = func(string) {}
	}
	b.refresh()
	n, ok := b.need(id)
	switch {
	case !ok:
		done(OfferUnknown)
		return
	case b.state(id) == "ok":
		done(OfferOK)
		return
	case b.declined(n):
		b.tell(id, "% "+id+" was declined earlier; `/lib install "+id+"` installs it.")
		done(OfferDeclined)
		return
	case !b.cfg.Interactive:
		b.tell(id, "% "+why+" "+id+" is not installed, and nothing can be asked here, so it is not downloaded; `/lib install "+id+"` (or `wpmu --fetch-libs "+id+"`) installs it.")
		b.cfg.Diag.Infof("lib", "", "%s needed but deferred: no one to ask", id)
		done(OfferDeferred)
		return
	}
	if w, busy := b.offers[id]; busy {
		b.offers[id] = append(w, done)
		return
	}
	b.offers[id] = []func(string){done}
	finish := func(result string) {
		w := b.offers[id]
		delete(b.offers, id)
		for _, f := range w {
			f(result)
		}
	}
	b.Lookup(id, func(m pkg.Missing, err error) {
		if err != nil {
			b.h.Echo("% Cannot reach the library registry (" + err.Error() + "); " + id + " is offered again when it is needed.")
			b.cfg.Diag.Warnf("lib", "", "offering %s: %v", id, err)
			finish(OfferOffline)
			return
		}
		b.setLib(id, func(l *ledger.Lib) { l.LastOffered = b.cfg.Now().Unix() })
		details := append(Describe(m), "It is checked against the WaypointMU registry's signature and its sha256 before it is installed in the shared library folder.")
		b.ask(Question{Title: "Library", Text: why + " Download " + id + " now?", Details: details, Default: true}, func(yes bool) {
			if !yes {
				rng := ""
				if b.state(id) == "outdated" {
					rng = n.Range
				}
				b.setLib(id, func(l *ledger.Lib) { l.Decision, l.DeclinedRange = ledger.Declined, rng })
				b.h.Echo("% Not downloaded; `/lib install " + id + "` fetches it later.")
				finish(OfferDeclined)
				return
			}
			b.Fetch(m, func(_ pkg.Found, err error) {
				if err != nil {
					finish(OfferFailed)
					return
				}
				finish(OfferInstalled)
			})
		})
	})
}

// tell shows a line about an on-demand library once per session.
func (b *Boot) tell(id, line string) {
	if b.told[id] {
		return
	}
	b.told[id] = true
	b.h.Echo(line)
}

// errInstalled is Lookup's answer for a library that needs no download.
var errInstalled = errors.New("already installed")

// Lookup resolves what downloading a library means (version, size, licence, where from), off the
// engine loop; done runs on it. Nothing is downloaded but the registry's signed manifests.
func (b *Boot) Lookup(id string, done func(m pkg.Missing, err error)) {
	n, ok := b.need(id)
	if !ok {
		done(pkg.Missing{}, fmt.Errorf("%w: %s", pkg.ErrNotFound, id))
		return
	}
	var miss []pkg.Missing
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, b.cfg.Timeout)
		defer cancel()
		miss, err = b.cfg.Source.Resolve(ctx, []pkg.Need{n})
	}, func() {
		switch {
		case err != nil:
			done(pkg.Missing{}, err)
		case len(miss) == 0:
			done(pkg.Missing{}, errInstalled)
		default:
			done(miss[0], nil)
		}
	})
}

// Fetch downloads, verifies and installs one resolved library the person has agreed to (a
// question that named it, its size and its licence), records it in the ledger and tells the
// client (Host.Installed); done runs on the engine loop.
func (b *Boot) Fetch(m pkg.Missing, done func(f pkg.Found, err error)) {
	during := !b.finished
	var f pkg.Found
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		f, err = b.cfg.Source.Install(ctx, m)
	}, func() {
		if err != nil {
			b.h.Echo(fmt.Sprintf("%% %s: %v", m.Need.ID, err))
			b.cfg.Diag.Errorf("lib", "", "installing %s %s failed: %v", m.Need.ID, m.Release.Version, err)
			done(f, err)
			return
		}
		b.cfg.Diag.Infof("lib", "", "installed %s %s in %s", f.ID, f.Version, f.Dir)
		b.setLib(f.ID, func(l *ledger.Lib) { l.Decision, l.DeclinedRange, l.Latest = ledger.Installed, "", f.Version })
		b.h.Echo(fmt.Sprintf("%% Installed %s %s (%s) in %s.", f.ID, f.Version, m.Release.Licence, f.Dir))
		b.h.Installed(f, during)
		done(f, nil)
	})
}
