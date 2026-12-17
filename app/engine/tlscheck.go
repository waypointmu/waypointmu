// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"path/filepath"
	"sync"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/net/certpin"
)

// tlscheck.go is the certificate policy of TLS worlds, as in wpmu (waypointmu/net/certpin). TinyFugue never checks a
// certificate; the client does by default. A world's policy is its tlsVerify field: strict (verify, the default), pin
// (trust on first use, then refuse a different certificate) or insecure. Pins are in tls-pins.json in the data folder,
// shared with wpmu. A refused certificate is reported in the session with its SHA-256 fingerprint, and the window asks
// what to do (event tls-refused; TrustCertificate answers).

// TLSQuestion is a refused certificate, for the window's dialog (event "tls-refused").
type TLSQuestion struct {
	Session     string `json:"session"`
	WorldID     string `json:"worldId,omitempty"` // the saved world ("" for a quick connect)
	World       string `json:"world"`
	Host        string `json:"host"`
	Port        string `json:"port"`
	Reason      string `json:"reason"` // untrusted | changed | none
	Fingerprint string `json:"fingerprint"`
	Pinned      string `json:"pinned,omitempty"` // the pinned fingerprint (changed)
	Subject     string `json:"subject,omitempty"`
	Why         string `json:"why,omitempty"`
}

type tlsState struct {
	once  sync.Once
	store *certpin.Store
	modes map[string]certpin.Mode // world name -> policy (from WorldSpec.TLSVerify or TrustCertificate); loop-owned
}

func (e *Engine) pins() *certpin.Store {
	e.tls.once.Do(func() {
		path := ""
		if e.data != "" {
			path = filepath.Join(e.data, certpin.FileName)
		}
		st, err := certpin.Open(path)
		if err != nil {
			e.echo("% " + err.Error())
		}
		e.tls.store = st
	})
	return e.tls.store
}

// setTLSMode records a world's policy (an unknown value is strict). Loop only.
func (e *Engine) setTLSMode(world, v string) {
	m, err := certpin.ParseMode(v)
	if err != nil {
		m = certpin.ModeVerify
	}
	if e.tls.modes == nil {
		e.tls.modes = map[string]certpin.Mode{}
	}
	e.tls.modes[world] = m
}

// tlsCheck is the check for a connection to w. Loop only; the dialer runs it.
func (e *Engine) tlsCheck(w gtfparser.WorldInfo) *certpin.Check {
	ck := e.pins().Check(e.tls.modes[w.Name], w.Name, w.Host, w.Port)
	if first := ck.OnFirstUse; first != nil {
		name := w.Name
		ck.OnFirstUse = func(fp string) {
			first(fp)
			e.post(func() {
				if s := e.sessions[name]; s != nil {
					e.echoTo(s, "", "% Pinned the TLS certificate of "+name+": SHA-256 "+fp+". A different certificate will be refused.")
				}
			})
		}
	}
	return &ck
}

// tlsRefused reports a refused certificate in the session and asks the window.
func (e *Engine) tlsRefused(s *session, ce *certpin.Error) {
	name := s.world.Name
	if ce.Fingerprint != "" {
		e.pins().Offer(name, ce.Fingerprint)
	}
	for _, l := range certpin.Explain(ce, name, `choose "Pin and connect" (World Manager: TLS certificate, pin)`,
		`choose "Connect insecurely" (World Manager: TLS certificate, insecure)`) {
		e.echoTo(s, "", "% "+l)
	}
	q := TLSQuestion{Session: s.id(), WorldID: s.worldID, World: name, Host: s.world.Host, Port: s.world.Port,
		Fingerprint: ce.Fingerprint, Pinned: ce.Pinned, Subject: ce.Subject}
	switch ce.Reason {
	case certpin.Changed:
		q.Reason = "changed"
	case certpin.NoCertificate:
		q.Reason = "none"
	default:
		q.Reason = "untrusted"
		if ce.Err != nil {
			q.Why = ce.Err.Error()
		}
	}
	e.emitOnce(s.id(), "tls-refused", q)
}

// tlsInsecureNote is the warning on every connection with checking off.
func (e *Engine) tlsInsecureNote(s *session) {
	e.echoTo(s, "", "% Warning: the TLS certificate of "+s.world.Name+" is not checked (insecure); the connection could be intercepted.")
}

// TrustCertificate answers a refused certificate for a world (by TF world name): "pin" pins the certificate that
// was refused (the one the dialog showed), "insecure" turns checking off, "strict" goes back to verifying (and
// forgets the pin). The caller saves the choice in the world's config and connects again.
func (e *Engine) TrustCertificate(world, mode string) (string, error) {
	m, err := certpin.ParseMode(mode)
	if err != nil {
		return "", err
	}
	var fp string
	var ierr error
	err = e.Do(func() {
		st := e.pins()
		e.setTLSMode(world, mode)
		switch m {
		case certpin.ModePin:
			host, port := "", ""
			if w, ok := e.in.World(world); ok {
				host, port = w.Host, w.Port
			}
			ok, perr := st.PinOffered(world, host, port)
			if perr != nil {
				ierr = perr
				return
			}
			if p, have := st.Get(world); have {
				fp = p.Fingerprint
			}
			_ = ok // nothing refused yet: the next connection pins (fp stays "")
		default:
			_, ierr = st.Delete(world)
		}
	})
	if err == nil {
		err = ierr
	}
	return fp, err
}

// SetWorldTLS sets the certificate policy of the saved worlds (TF world name -> strict | pin | insecure), so that a
// /connect typed in the window follows the world's setting too.
func (e *Engine) SetWorldTLS(byName map[string]string) {
	_ = e.Do(func() {
		for n, v := range byName {
			e.setTLSMode(n, v)
		}
	})
}
