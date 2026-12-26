// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"path/filepath"
	"strings"
	"sync"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/net/certpin"
)

// tlscheck.go is the certificate policy of TLS worlds (waypointmu/net/certpin). TinyFugue never checks a
// certificate; the client does by default. A certificate the player accepted is remembered by host and port
// (tls-pins.json in the data folder), as ssh remembers a host key: that certificate and no other is then accepted
// for the address, whatever its chain. With none accepted, strict (verify, the default) checks the system's roots,
// pin asks about the first certificate, and insecure checks nothing. A refused certificate is reported in the
// session with its SHA-256 fingerprint, and the window asks what to do (event tls-refused; TrustCertificate
// answers). Nothing is remembered that the player has not been shown.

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
	// offered is the certificate each world's server was refused for, with its address: what the player was
	// shown and may accept. Loop-owned.
	offered map[string]tlsOffer
	webOnce sync.Once
	web     webTransport    // certhttp.go
	webSeen map[string]bool // web certificates already asked about this run; loop-owned
	clear   map[string]bool // addresses already noted as not encrypted; loop-owned
}

type tlsOffer struct{ host, port, fingerprint string }

// pins is the store of accepted certificates. Safe from any goroutine.
func (e *Engine) pins() *certpin.Store {
	e.tls.once.Do(func() {
		path := ""
		if e.data != "" {
			path = filepath.Join(e.data, certpin.FileName)
		}
		st, err := certpin.Open(path)
		if err != nil {
			msg := "% " + err.Error()
			go e.post(func() { e.echo(msg) })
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

// acceptedFor is the certificate accepted for a world's address. A pin an older version filed by world name
// without an address is moved to it.
func (e *Engine) acceptedFor(world, host, port string) string {
	st := e.pins()
	if fp := st.Fingerprint(host, port); fp != "" {
		return fp
	}
	if p, ok := st.Get(world); ok && p.Host == "" {
		if err := st.Trust(host, port, p.Fingerprint); err == nil {
			_, _ = st.Delete(world)
		}
		return p.Fingerprint
	}
	return ""
}

// tlsCheck is the check for a connection to w. Loop only; the dialer runs it.
func (e *Engine) tlsCheck(w gtfparser.WorldInfo) *certpin.Check {
	m := e.tls.modes[w.Name]
	if m == certpin.ModeInsecure {
		return &certpin.Check{Mode: m, Host: w.Host}
	}
	fp := e.acceptedFor(w.Name, w.Host, w.Port)
	ck := certpin.AddressCheck(w.Host, fp)
	if fp == "" && m == certpin.ModePin {
		ck.Mode, ck.Ask = certpin.ModePin, true
	}
	return &ck
}

// tlsRefused reports a refused certificate in the session and asks the window.
func (e *Engine) tlsRefused(s *session, ce *certpin.Error) {
	name := s.world.Name
	if ce.Fingerprint != "" {
		if e.tls.offered == nil {
			e.tls.offered = map[string]tlsOffer{}
		}
		e.tls.offered[name] = tlsOffer{host: s.world.Host, port: s.world.Port, fingerprint: ce.Fingerprint}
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

// TrustCertificate answers a refused certificate for a world (by TF world name): "pin" remembers the certificate
// that was refused (the one the dialog showed) for that host and port, "insecure" turns checking off for the world,
// "strict" goes back to verifying (and forgets the address's certificate). The caller saves the choice in the
// world's config and connects again. Only a window the player is at may call it.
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
			if o, ok := e.tls.offered[world]; ok {
				if ierr = st.Trust(o.host, o.port, o.fingerprint); ierr != nil {
					return
				}
				delete(e.tls.offered, world)
				fp = st.Fingerprint(o.host, o.port)
			} else if w, ok := e.in.World(world); ok {
				fp = st.Fingerprint(w.Host, w.Port) // nothing refused: the next connection asks
			}
		case certpin.ModeVerify:
			ierr = e.forgetCert(world)
		}
	})
	if err == nil {
		err = ierr
	}
	return fp, err
}

// forgetCert drops what was accepted for a world's address. Loop only.
func (e *Engine) forgetCert(world string) error {
	st := e.pins()
	if w, ok := e.in.World(world); ok {
		if _, err := st.Forget(w.Host, w.Port); err != nil {
			return err
		}
	} else if p, ok := st.Get(world); ok && p.Host != "" {
		if _, err := st.Forget(p.Host, p.Port); err != nil {
			return err
		}
	}
	delete(e.tls.offered, world)
	_, err := st.Delete(world)
	return err
}

// noteCleartext suggests TLS, once per address in a run, on a connection to another computer that does not use
// it. Logging in without TLS is normal for these games: it is only a line. Loop only.
func (e *Engine) noteCleartext(s *session) {
	host := s.world.Host
	if ip := net.ParseIP(host); s.world.SSL || strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback() {
		return
	}
	a := certpin.Address(host, s.world.Port)
	if e.tls.clear[a] {
		return
	}
	if e.tls.clear == nil {
		e.tls.clear = map[string]bool{}
	}
	e.tls.clear[a] = true
	e.echoTo(s, "", "% Note: this connection is not encrypted. If the game has a TLS port, logging in over TLS is more secure.")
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
