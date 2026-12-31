// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

// Pairing a device with a short code (docs: wpmu docs/SQUATTER.md, "Pairing").
//
// The code is never sent. Client and relay run OPAQUE (RFC 9807) with the code as the password, and
// the protocol's context binds both sides' confirmation to the connection the client is on, the
// device key being registered and this exchange's challenge. The relay plays both halves of
// OPAQUE's registration itself, from the code it made, with keys of its own for every exchange.
//
// The binding is one of two:
//
//   - "cert": the SHA-256 fingerprint of the certificate the client was shown. The client pins it.
//   - "host": the public host name and port of a relay behind a TLS proxy. Only offered by a client
//     that verified the certificate against its system's roots, and only accepted by a relay that
//     was configured with that public address.

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bytemare/opaque"
	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
)

// Message types of the pairing exchange.
const (
	TPairStart  = "pair.start"
	TPairAnswer = "pair.answer"
	TPairFinish = "pair.finish"
	TPairOK     = "pair.ok"
)

const (
	bindCert = "cert"
	bindHost = "host"
)

var (
	pairServerID = []byte("waypointmu-relay")
	pairClientID = []byte("waypointmu-device")
)

// ErrPairCode is the answer when no code the relay holds proves out: a wrong or expired code, or
// someone between the client and the relay. The two cannot be told apart.
var ErrPairCode = errors.New("the pairing code did not match: it may be mistyped, used or expired (or something is between you and the relay)")

type pairStart struct {
	V          int    `json:"v"`
	T          string `json:"t"`
	PublicKey  string `json:"publicKey"`
	DeviceName string `json:"deviceName"`
	Sig        string `json:"sig"`
	// Host chooses the "host" binding: the client verified the certificate and the relay's challenge
	// said it has a public address.
	Host bool `json:"host,omitempty"`
	// With is "" for a pairing code and "passphrase" for the relay passphrase (passphrase.go).
	With string `json:"with,omitempty"`
	// KE1 holds one first message for each code the relay may answer with.
	KE1 []string `json:"ke1"`
}

type pairAnswer struct {
	T   string   `json:"t"`
	KE2 []string `json:"ke2"`
}

type pairFinish struct {
	T   string `json:"t"`
	I   int    `json:"i"`
	KE3 string `json:"ke3"`
}

type pairOK struct {
	T string `json:"t"`
}

// HostBinding is the name and port a "host" pairing is bound to, from a relay's URL.
func HostBinding(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" {
		return "", fmt.Errorf("wire: %q is not a wss:// address", rawURL)
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port), nil
}

// pairContext is what both sides' confirmations are computed over. Every part is length-prefixed.
func pairContext(bind, value, publicKey, deviceName string, nonce []byte) []byte {
	var parts []byte
	for _, p := range [][]byte{[]byte(bind), []byte(value), []byte(publicKey), []byte(deviceName), nonce} {
		parts = binary.BigEndian.AppendUint32(parts, uint32(len(p)))
		parts = append(parts, p...)
	}
	sum := sha256.Sum256(parts)
	return append([]byte("waypointmu-pair-v1:"), sum[:]...)
}

func pairConfig(context []byte) *opaque.Configuration {
	c := opaque.DefaultConfiguration()
	c.Context = context
	// No password stretching: there is no stored record to attack, and a guess costs one live
	// exchange with the relay, which counts them.
	c.KSF = 0
	return c
}

// pairOffer is the relay's side for one code: the answer to ke1, and what the client's proof must be.
func pairOffer(code string, context, ke1 []byte) (ke2 []byte, verify func(ke3 []byte) error, err error) {
	conf := pairConfig(context)
	server, err := conf.Server()
	if err != nil {
		return nil, nil, err
	}
	private, public := conf.KeyGen()
	if err := server.SetKeyMaterial(&opaque.ServerKeyMaterial{Identity: pairServerID, PrivateKey: private,
		PublicKeyBytes: public.Encode(), OPRFGlobalSeed: conf.GenerateOPRFSeed()}); err != nil {
		return nil, nil, err
	}
	// the registration OPAQUE would have had, both halves here
	reg, err := conf.Client()
	if err != nil {
		return nil, nil, err
	}
	first, err := reg.RegistrationInit([]byte(code))
	if err != nil {
		return nil, nil, err
	}
	credential := opaque.RandomBytes(32)
	answer, err := server.RegistrationResponse(first, credential, nil)
	if err != nil {
		return nil, nil, err
	}
	record, _, err := reg.RegistrationFinalize(answer, pairClientID, pairServerID)
	if err != nil {
		return nil, nil, err
	}
	m1, err := server.Deserialize.KE1(ke1)
	if err != nil {
		return nil, nil, err
	}
	m2, out, err := server.GenerateKE2(m1, &opaque.ClientRecord{CredentialIdentifier: credential,
		ClientIdentity: pairClientID, RegistrationRecord: record})
	if err != nil {
		return nil, nil, err
	}
	return m2.Serialize(), func(ke3 []byte) error {
		m3, err := server.Deserialize.KE3(ke3)
		if err != nil {
			return err
		}
		return server.LoginFinish(m3, out.ClientMAC)
	}, nil
}

// pairAttempt is the client's side for one possible code on the relay. Each needs its own first message.
type pairAttempt struct {
	code []byte
	c    *opaque.Client
	ke1  string
}

func newPairAttempt(code string, context []byte) (*pairAttempt, error) {
	c, err := pairConfig(context).Client()
	if err != nil {
		return nil, err
	}
	m, err := c.GenerateKE1([]byte(code))
	if err != nil {
		return nil, err
	}
	return &pairAttempt{code: []byte(code), c: c, ke1: base64.StdEncoding.EncodeToString(m.Serialize())}, nil
}

// prove is the client's answer to one of the relay's: ke3 when the relay holds the same code and
// sees the same connection, an error otherwise. It must be called once.
func (a *pairAttempt) prove(ke2 []byte) ([]byte, error) {
	m2, err := a.c.Deserialize.KE2(ke2)
	if err != nil {
		return nil, err
	}
	m3, _, _, err := a.c.GenerateKE3(m2, pairClientID, pairServerID)
	if err != nil {
		return nil, err
	}
	return m3.Serialize(), nil
}

// servePair answers a pair.start and, when the client proves it knows a waiting code, registers its
// device key with that code's role.
func (s *Server) servePair(ctx context.Context, ws *wsConn, ip, browserOrigin string, nonce, data []byte, fail func(code, msg string)) {
	var start pairStart
	if json.Unmarshal(data, &start) != nil || start.V != 1 || len(start.KE1) == 0 || len(start.KE1) > auth.MaxPairOffers {
		fail(proto.ErrBadRequest, "malformed pair.start")
		return
	}
	pub, err := base64.StdEncoding.DecodeString(start.PublicKey)
	sig, serr := base64.StdEncoding.DecodeString(start.Sig)
	if err != nil || serr != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, nonce, sig) {
		fail(proto.ErrAuthFailed, "authentication failed")
		return
	}
	bind, value := bindCert, string(s.cfg.TLSBinding)
	if start.Host {
		bind = bindHost
		if value, err = HostBinding(s.cfg.PublicURL); err != nil {
			value = ""
		}
	}
	if value == "" {
		fail(proto.ErrAuthFailed, "this relay cannot pair here: behind a TLS proxy it needs its public wss:// address (/relay address, or squatter_public_url)")
		return
	}
	if start.With == withPassphrase {
		s.servePassphrase(ctx, ws, ip, browserOrigin, start, bind, value, nonce, fail)
		return
	}
	if start.With != "" {
		fail(proto.ErrBadRequest, "malformed pair.start")
		return
	}
	codes, err := s.cfg.Auth.PairStart(ip)
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		fail(proto.ErrRateLimited, "too many failed attempts, try again later")
		return
	case errors.Is(err, auth.ErrNoPairing):
		fail(proto.ErrAuthFailed, "the relay has no pairing code waiting: make one with /relay pair")
		return
	case err != nil:
		s.log.Error("wire: pairing", "err", err)
		fail(proto.ErrInternal, "internal error")
		return
	}
	ex := pairContext(bind, value, start.PublicKey, start.DeviceName, nonce)
	answer := pairAnswer{T: TPairAnswer}
	var verify []func([]byte) error
	for i, p := range codes {
		if i >= len(start.KE1) {
			break
		}
		ke1, err := base64.StdEncoding.DecodeString(start.KE1[i])
		if err != nil {
			fail(proto.ErrBadRequest, "malformed pair.start")
			return
		}
		ke2, v, err := pairOffer(p.Code, ex, ke1)
		if err != nil {
			fail(proto.ErrBadRequest, "malformed pair.start")
			return
		}
		answer.KE2, verify = append(answer.KE2, base64.StdEncoding.EncodeToString(ke2)), append(verify, v)
	}
	if err := s.writeDirect(ctx, ws, answer); err != nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, s.cfg.AuthTimeout)
	_, data, err = ws.Read(rctx)
	cancel()
	if err != nil {
		return
	}
	var finish pairFinish
	if json.Unmarshal(data, &finish) != nil || finish.T != TPairFinish || finish.I < 0 || finish.I >= len(verify) {
		fail(proto.ErrAuthFailed, "authentication failed")
		return
	}
	ke3, err := base64.StdEncoding.DecodeString(finish.KE3)
	if err != nil || verify[finish.I](ke3) != nil {
		s.log.Warn("wire: pairing failed", "ip", ip)
		fail(proto.ErrAuthFailed, "authentication failed")
		return
	}
	dev, err := s.cfg.Auth.PairRedeem(ip, codes[finish.I].Code, start.PublicKey, start.DeviceName)
	if err != nil {
		fail(proto.ErrAuthFailed, "the pairing code has been used or has expired")
		return
	}
	s.log.Info("wire: device paired", "device", dev.Name, "role", dev.Role, "ip", ip)
	if s.writeDirect(ctx, ws, pairOK{T: TPairOK}) == nil {
		_ = ws.Close(websocket.StatusNormalClosure, "paired")
	}
}

// PairOptions says how to pair with a relay.
type PairOptions struct {
	Key        ed25519.PrivateKey // the device key being registered
	Code       string             // as the player typed it
	DeviceName string
	// RootCAs replaces the system's roots (tests).
	RootCAs *x509.CertPool
	// InsecureLoopback allows ws:// to this machine, for a relay reached through a local tunnel. Such a
	// connection has no certificate to bind to, so only a relay test rig pairs this way.
	InsecureLoopback bool
	Timeout          time.Duration
}

// Paired is what a successful pairing leaves to remember.
type Paired struct {
	// Fingerprint is the certificate to pin, or "" when the certificate verified and the pairing is
	// bound to the relay's name: connect with system verification from then on.
	Fingerprint string
	Server      string
}

// Pair registers opts.Key with the relay at rawURL (wss://host:port/tfsp) using a pairing code. The
// code never leaves this function in any form an observer or an impostor could test guesses against.
func Pair(ctx context.Context, rawURL string, opts PairOptions) (Paired, error) {
	var out Paired
	code := auth.NormalizeCode(opts.Code)
	if code == "" {
		return out, ErrPairCode
	}
	if len(opts.Key) != ed25519.PrivateKeySize {
		return out, errors.New("wire: PairOptions.Key is required")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "wss" {
		return out, fmt.Errorf("wire: pairing needs a wss:// address, not %q", rawURL)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Accept any certificate, and note whether it is one the system would have accepted: the
	// exchange below is what proves who is at the other end.
	var fingerprint string
	verified := false
	cfg := &tls.Config{MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: true, // #nosec G402 -- verified below, or authenticated by the pairing code
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("wire: server presented no certificate")
			}
			fingerprint = tlsutil.Fingerprint(cs.PeerCertificates[0].Raw)
			roots := x509.NewCertPool()
			for _, c := range cs.PeerCertificates[1:] {
				roots.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: opts.RootCAs, DNSName: u.Hostname(), Intermediates: roots})
			verified = err == nil
			return nil
		},
	}
	ws, _, err := websocket.Dial(ctx, u.String(), dialOptions(&http.Client{Transport: &http.Transport{TLSClientConfig: cfg,
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}}))
	if err != nil {
		return out, fmt.Errorf("wire: dial: %w", err)
	}
	defer ws.CloseNow()
	ws.SetReadLimit(MaxPreAuthBytes)
	send := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return ws.Write(ctx, websocket.MessageText, b)
	}

	var ch Challenge
	if err := readJSON(ctx, ws, &ch); err != nil {
		return out, fmt.Errorf("wire: reading challenge: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(ch.Nonce)
	if ch.T != TChallenge || err != nil || len(nonce) == 0 {
		return out, errors.New("wire: not a relay")
	}
	sig, err := auth.SignNonce(opts.Key, ch.Nonce)
	if err != nil {
		return out, err
	}
	start := pairStart{V: 1, T: TPairStart, PublicKey: auth.PublicKeyB64(opts.Key), DeviceName: opts.DeviceName,
		Sig: sig, Host: verified && ch.PairHost}
	bind, value := bindCert, fingerprint
	if start.Host {
		bind = bindHost
		if value, err = HostBinding(rawURL); err != nil {
			return out, err
		}
	}
	ex := pairContext(bind, value, start.PublicKey, start.DeviceName, nonce)
	var tries []*pairAttempt
	for range auth.MaxPairOffers {
		a, err := newPairAttempt(code, ex)
		if err != nil {
			return out, err
		}
		tries, start.KE1 = append(tries, a), append(start.KE1, a.ke1)
	}
	if err := send(start); err != nil {
		return out, err
	}
	var answer pairAnswer
	if err := readJSON(ctx, ws, &answer); err != nil {
		var pe *ProtoError
		if errors.As(err, &pe) {
			return out, pe
		}
		return out, fmt.Errorf("wire: pairing: %w (a relay older than this app cannot pair: update it)", err)
	}
	if answer.T != TPairAnswer {
		return out, errors.New("wire: this relay needs updating before it can pair")
	}
	for i, m := range answer.KE2 {
		if i >= len(tries) {
			break
		}
		ke2, err := base64.StdEncoding.DecodeString(m)
		if err != nil {
			continue
		}
		ke3, err := tries[i].prove(ke2)
		if err != nil {
			continue
		}
		if err := send(pairFinish{T: TPairFinish, I: i, KE3: base64.StdEncoding.EncodeToString(ke3)}); err != nil {
			return out, err
		}
		var ok pairOK
		if err := readJSON(ctx, ws, &ok); err != nil {
			return out, err
		}
		if ok.T != TPairOK {
			return out, ErrPairCode
		}
		out.Server = ch.Server
		if !start.Host {
			out.Fingerprint = fingerprint
		}
		return out, nil
	}
	return out, ErrPairCode
}
