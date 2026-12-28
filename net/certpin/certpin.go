// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package certpin is the certificate policy of a world's TLS connection: verify
// (the default), pin (trust on first use) or insecure, and the pin store that
// remembers the pinned fingerprints (tls-pins.json in the data folder).
//
// TinyFugue never checks a certificate. WaypointMU does by default; because many
// games use a self-signed certificate, a failed check says which certificate the
// server sent (its SHA-256 fingerprint) so that the user can pin it.
//
// It imports only the standard library.
package certpin

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
)

// Mode is a world's certificate policy.
type Mode int

const (
	// ModeVerify checks the certificate chain and host name against the system's roots.
	ModeVerify Mode = iota
	// ModePin accepts the certificate the first time and remembers its fingerprint;
	// afterwards only that certificate is accepted.
	ModePin
	// ModeInsecure accepts any certificate (the explicit opt-out).
	ModeInsecure
)

func (m Mode) String() string {
	switch m {
	case ModePin:
		return "pin"
	case ModeInsecure:
		return "insecure"
	}
	return "verify"
}

// ParseMode reads a setting value: verify (also "strict", and "" for the default),
// pin, or insecure. Case and blanks are ignored.
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "verify", "strict", "on", "1", "true", "yes":
		return ModeVerify, nil
	case "pin", "tofu":
		return ModePin, nil
	case "insecure", "off", "0", "false", "no", "none":
		return ModeInsecure, nil
	}
	return ModeVerify, fmt.Errorf("tls must be verify, pin or insecure, not %q", s)
}

// Fingerprint is the SHA-256 digest of a DER certificate as upper-case hex pairs
// joined by colons (AA:BB:...), the form browsers and openssl show.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	var sb strings.Builder
	for i, b := range sum {
		if i > 0 {
			sb.WriteByte(':')
		}
		fmt.Fprintf(&sb, "%02X", b)
	}
	return sb.String()
}

// Normalize canonicalises a fingerprint typed by a user (case, colons, blanks).
func Normalize(fp string) string {
	fp = strings.ToUpper(strings.NewReplacer(":", "", " ", "", "-", "").Replace(fp))
	var sb strings.Builder
	for i := 0; i+1 < len(fp); i += 2 {
		if i > 0 {
			sb.WriteByte(':')
		}
		sb.WriteString(fp[i : i+2])
	}
	return sb.String()
}

// Reason says why a certificate was refused.
type Reason int

const (
	// Untrusted: the chain or the host name did not verify (often a self-signed certificate).
	Untrusted Reason = iota
	// Changed: the world is pinned and the server sent a different certificate.
	Changed
	// NoCertificate: the server sent no certificate.
	NoCertificate
)

// Error is a refused certificate. It carries the fingerprint of the certificate the
// server sent so that the user can decide to pin it.
type Error struct {
	Reason      Reason
	Host        string
	Fingerprint string // of the server's leaf certificate ("" for NoCertificate)
	Pinned      string // the pinned fingerprint (Changed)
	Subject     string // the leaf's subject, for the message
	Err         error  // the verification error (Untrusted)
	Address     string // host:port of a web address (GuardTransport, Probe); "" elsewhere
}

func (e *Error) Error() string {
	if e.Address != "" && e.Reason != NoCertificate {
		what := "the certificate of " + e.Address + " needs accepting"
		if e.Reason == Changed {
			what = "the certificate of " + e.Address + " has CHANGED and needs accepting"
		}
		what += " (SHA-256 " + e.Fingerprint + ")"
		if e.Reason == Untrusted && e.Err != nil {
			what += ": " + e.Err.Error()
		}
		return what
	}
	switch e.Reason {
	case Changed:
		return "certificate changed: the server's certificate is not the pinned one"
	case NoCertificate:
		return "the server sent no certificate"
	}
	if e.Err != nil {
		return "certificate not trusted: " + e.Err.Error()
	}
	return "certificate not trusted"
}

func (e *Error) Unwrap() error { return e.Err }

// AsError returns the *Error in err's chain, if any.
func AsError(err error) (*Error, bool) {
	var ce *Error
	if errors.As(err, &ce) {
		return ce, true
	}
	// crypto/tls wraps a VerifyPeerCertificate error in its own alert error for some
	// paths; the message is kept, the type is not always. Nothing more to find then.
	return nil, false
}

// Check is the policy for one connection.
type Check struct {
	Mode   Mode
	Host   string // the name to verify (Verify), and the one reported
	Pinned string // the pinned fingerprint (Pin); "" means the first certificate is accepted
	// OnFirstUse, if set, receives the fingerprint accepted under Pin (the first certificate
	// when Pinned is "", or the one matching Pinned) so that the caller can store it. It
	// runs during the handshake.
	OnFirstUse func(fp string)
	// Ask refuses the first certificate under Pin, instead of accepting it unseen, so that the
	// person can be shown it and asked.
	Ask bool
	// ElseVerify lets a certificate that is not the pinned one pass when it passes normal verification: the pin is
	// then an exception for a certificate that would not, and a renewed, trusted one is no news.
	ElseVerify bool
	// Roots replaces the system roots (tests).
	Roots *x509.CertPool
}

// Apply returns a copy of base (nil for a new config) that enforces the check. Verification
// is done in VerifyPeerCertificate rather than by crypto/tls so that a refusal can carry the
// fingerprint of the certificate that was refused.
func (c Check) Apply(base *tls.Config) *tls.Config {
	cfg := &tls.Config{}
	if base != nil {
		cfg = base.Clone()
	}
	if cfg.MinVersion == 0 {
		cfg.MinVersion = tls.VersionTLS12
	}
	if cfg.ServerName == "" {
		cfg.ServerName = c.Host
	}
	cfg.InsecureSkipVerify = true //nolint:gosec // replaced by c.verify
	host := c.Host
	if host == "" {
		host = cfg.ServerName
	}
	cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		return c.verify(host, raw)
	}
	return cfg
}

func (c Check) verify(host string, raw [][]byte) error {
	if len(raw) == 0 {
		if c.Mode == ModeInsecure {
			return nil
		}
		return &Error{Reason: NoCertificate, Host: host}
	}
	fp := Fingerprint(raw[0])
	switch c.Mode {
	case ModeInsecure:
		return nil
	case ModePin:
		if c.Pinned == "" {
			if c.Ask {
				return &Error{Reason: Untrusted, Host: host, Fingerprint: fp, Subject: subject(raw[0]),
					Err: errors.New("no certificate has been accepted for this address yet")}
			}
			if c.OnFirstUse != nil {
				c.OnFirstUse(fp)
			}
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(fp), []byte(Normalize(c.Pinned))) == 1 {
			if c.OnFirstUse != nil { // the certificate the user was shown: it becomes the pin
				c.OnFirstUse(fp)
			}
			return nil
		}
		if c.ElseVerify {
			normal := c
			normal.Mode = ModeVerify
			if normal.verify(host, raw) == nil {
				return nil
			}
		}
		return &Error{Reason: Changed, Host: host, Fingerprint: fp, Pinned: Normalize(c.Pinned), Subject: subject(raw[0])}
	}
	certs := make([]*x509.Certificate, 0, len(raw))
	for _, der := range raw {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return &Error{Reason: Untrusted, Host: host, Fingerprint: fp, Err: err}
		}
		certs = append(certs, cert)
	}
	opts := x509.VerifyOptions{DNSName: host, Roots: c.Roots, Intermediates: x509.NewCertPool()}
	for _, ic := range certs[1:] {
		opts.Intermediates.AddCert(ic)
	}
	if _, err := certs[0].Verify(opts); err != nil {
		return &Error{Reason: Untrusted, Host: host, Fingerprint: fp, Subject: certs[0].Subject.String(), Err: err}
	}
	return nil
}

func subject(der []byte) string {
	if c, err := x509.ParseCertificate(der); err == nil {
		return c.Subject.String()
	}
	return ""
}

// Explain is the user-facing account of a refusal, one line per element, without the
// leading "% ". setCmd is how the user changes the setting for this world in the front
// end that prints it (e.g. "/worldset Foo tls=pin").
func Explain(e *Error, world string, pinCmd, insecureCmd string) []string {
	var out []string
	switch e.Reason {
	case Changed:
		out = append(out,
			"WARNING: the TLS certificate of "+world+" has CHANGED since it was pinned.",
			"This can mean someone is intercepting the connection, or that the game renewed its certificate.",
			"Pinned:   SHA-256 "+e.Pinned,
			"Received: SHA-256 "+e.Fingerprint,
			"The connection was refused. If you trust the new certificate, remove the old pin and pin again: "+pinCmd)
		return out
	case NoCertificate:
		return []string{"The TLS server of " + world + " sent no certificate; the connection was refused."}
	}
	why := "it could not be verified"
	if e.Err != nil {
		why = e.Err.Error()
	}
	out = append(out, "The TLS certificate of "+world+" is not trusted: "+why+".")
	if e.Subject != "" {
		out = append(out, "Certificate: "+e.Subject)
	}
	out = append(out,
		"SHA-256 fingerprint: "+e.Fingerprint,
		"Many games use a self-signed certificate. If this fingerprint is the game's (ask the game's staff), trust it and remember it:",
		"  "+pinCmd+"   (pin this certificate; a different one later is refused)",
		"or turn checking off for this world (not recommended):",
		"  "+insecureCmd)
	return out
}
