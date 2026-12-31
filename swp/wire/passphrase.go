// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

// Pairing a device with the relay passphrase (docs: wpmu docs/RELAY.md, "Through your account").
//
// The same OPAQUE (RFC 9807) exchange as a pairing code (pake.go), with two differences. The relay
// keeps a registration record made when the passphrase was set (never the passphrase), and the
// password is stretched with Argon2id, because that record can be attacked by whoever steals it.
// The exchange is bound to the certificate the client was shown, or to the relay's public name, so
// an impostor cannot pass it on to the real relay. A relay that is an impostor gets one guess each
// time the player types the passphrase to it.

import (
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bytemare/opaque"
	"github.com/coder/websocket"

	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/tlsutil"
)

const withPassphrase = "passphrase"

// PassphraseFile is the verifier's name in the relay's state folder.
const PassphraseFile = "passphrase.json"

// MinPassphrase is the shortest passphrase a relay takes, in characters.
const MinPassphrase = 10

// AccountPairing is what a relay needs to answer a passphrase exchange.
type AccountPairing struct {
	Dir  string // the state folder holding PassphraseFile
	Role string // the role a device paired this way gets
	// BrowserOrigin is the one web origin a browser's exchange is taken from ("" none). A client
	// that is not a browser sends no origin.
	BrowserOrigin string
}

// ErrPassphrase is the answer when the passphrase did not prove out.
var ErrPassphrase = errors.New("the passphrase did not match (or something is between you and the relay)")

type passVerifier struct {
	V            int    `json:"v"`
	PrivateKey   []byte `json:"privateKey"`
	PublicKey    []byte `json:"publicKey"`
	OPRFSeed     []byte `json:"oprfSeed"`
	CredentialID []byte `json:"credentialId"`
	Record       []byte `json:"record"`
	SetAt        int64  `json:"setAt"`
}

func passphraseConfig(context []byte) *opaque.Configuration {
	c := opaque.DefaultConfiguration() // ristretto255-SHA512 with Argon2id
	c.Context = context
	return c
}

// CheckPassphrase says why p is too weak to be a relay's passphrase.
func CheckPassphrase(p string) error {
	seen := map[rune]bool{}
	for _, r := range p {
		if unicode.IsControl(r) {
			return errors.New("a passphrase has no control characters")
		}
		seen[unicode.ToLower(r)] = true
	}
	switch {
	case !utf8.ValidString(p):
		return errors.New("the passphrase is not valid text")
	case utf8.RuneCountInString(p) < MinPassphrase || len(seen) < 4:
		return fmt.Errorf("use at least %d characters, not all alike (several words are best)", MinPassphrase)
	case len(p) > 512:
		return errors.New("the passphrase is too long")
	case strings.TrimSpace(p) != p:
		return errors.New("a passphrase does not start or end with a space")
	}
	return nil
}

// SetPassphrase writes the verifier for p into dir. Devices already paired are not touched.
func SetPassphrase(dir, p string) error {
	if err := CheckPassphrase(p); err != nil {
		return err
	}
	conf := passphraseConfig(nil)
	server, err := conf.Server()
	if err != nil {
		return err
	}
	private, public := conf.KeyGen()
	v := passVerifier{V: 1, PrivateKey: private.Encode(), PublicKey: public.Encode(), OPRFSeed: conf.GenerateOPRFSeed(),
		CredentialID: opaque.RandomBytes(32), SetAt: time.Now().UnixNano()}
	if err := server.SetKeyMaterial(&opaque.ServerKeyMaterial{Identity: pairServerID, PrivateKey: private,
		PublicKeyBytes: v.PublicKey, OPRFGlobalSeed: v.OPRFSeed}); err != nil {
		return err
	}
	reg, err := conf.Client()
	if err != nil {
		return err
	}
	first, err := reg.RegistrationInit([]byte(p))
	if err != nil {
		return err
	}
	answer, err := server.RegistrationResponse(first, v.CredentialID, nil)
	if err != nil {
		return err
	}
	record, _, err := reg.RegistrationFinalize(answer, pairClientID, pairServerID)
	if err != nil {
		return err
	}
	v.Record = record.Serialize()
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".passphrase-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, PassphraseFile)); err != nil {
		return err
	}
	auth.ResetPassphraseGuard(dir)
	return nil
}

// RemovePassphrase deletes dir's verifier.
func RemovePassphrase(dir string) error {
	err := os.Remove(filepath.Join(dir, PassphraseFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func loadVerifier(dir string) (passVerifier, error) {
	var v passVerifier
	b, err := os.ReadFile(filepath.Join(dir, PassphraseFile))
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(b, &v); err != nil || v.V != 1 || len(v.Record) == 0 {
		return v, errors.New("wire: the passphrase file cannot be read")
	}
	return v, nil
}

// HasPassphrase reports whether dir holds a passphrase verifier.
func HasPassphrase(dir string) bool {
	_, err := loadVerifier(dir)
	return err == nil
}

// passphraseContext is what both sides' confirmations are computed over (see pairContext).
func passphraseContext(bind, value, publicKey, deviceName string, nonce []byte) []byte {
	var parts []byte
	for _, p := range [][]byte{[]byte(bind), []byte(value), []byte(publicKey), []byte(deviceName), nonce} {
		parts = binary.BigEndian.AppendUint32(parts, uint32(len(p)))
		parts = append(parts, p...)
	}
	sum := sha256.Sum256(parts)
	return append([]byte("waypointmu-passphrase-v1:"), sum[:]...)
}

// offer is the relay's side of one exchange.
func (v passVerifier) offer(context, ke1 []byte) (ke2 []byte, verify func(ke3 []byte) error, err error) {
	conf := passphraseConfig(context)
	server, err := conf.Server()
	if err != nil {
		return nil, nil, err
	}
	d, err := conf.Deserializer()
	if err != nil {
		return nil, nil, err
	}
	private, err := d.DecodePrivateKey(v.PrivateKey)
	if err != nil {
		return nil, nil, err
	}
	if err := server.SetKeyMaterial(&opaque.ServerKeyMaterial{Identity: pairServerID, PrivateKey: private,
		PublicKeyBytes: v.PublicKey, OPRFGlobalSeed: v.OPRFSeed}); err != nil {
		return nil, nil, err
	}
	record, err := server.Deserialize.RegistrationRecord(v.Record)
	if err != nil {
		return nil, nil, err
	}
	m1, err := server.Deserialize.KE1(ke1)
	if err != nil {
		return nil, nil, err
	}
	m2, out, err := server.GenerateKE2(m1, &opaque.ClientRecord{CredentialIdentifier: v.CredentialID,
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

const passphraseOff = "account pairing is off on this relay"

// servePassphrase answers a pair.start made with the passphrase; servePair has checked the
// device key's signature.
func (s *Server) servePassphrase(ctx context.Context, ws *wsConn, ip, browserOrigin string, start pairStart, bind, value string, nonce []byte, fail func(code, msg string)) {
	allowed := func() (AccountPairing, passVerifier, bool) {
		if s.cfg.AccountPairing == nil {
			return AccountPairing{}, passVerifier{}, false
		}
		a, ok := s.cfg.AccountPairing()
		if !ok {
			return a, passVerifier{}, false
		}
		v, err := loadVerifier(a.Dir)
		return a, v, err == nil
	}
	a, v, ok := allowed()
	// a web page elsewhere must not use a player's browser to guess at a relay it can reach
	if !ok || browserOrigin != "" && !strings.EqualFold(browserOrigin, a.BrowserOrigin) {
		fail(proto.ErrAuthFailed, passphraseOff)
		return
	}
	ke1, err := base64.StdEncoding.DecodeString(start.KE1[0])
	if err != nil {
		fail(proto.ErrBadRequest, "malformed pair.start")
		return
	}
	switch err := s.cfg.Auth.PassphraseStart(ip); {
	case errors.Is(err, auth.ErrRateLimited):
		fail(proto.ErrRateLimited, "too many failed attempts, try again later")
		return
	case err != nil:
		s.log.Error("wire: passphrase pairing", "err", err)
		fail(proto.ErrInternal, "internal error")
		return
	}
	ke2, verify, err := v.offer(passphraseContext(bind, value, start.PublicKey, start.DeviceName, nonce), ke1)
	if err != nil {
		fail(proto.ErrBadRequest, "malformed pair.start")
		return
	}
	if err := s.writeDirect(ctx, ws, pairAnswer{T: TPairAnswer, KE2: []string{base64.StdEncoding.EncodeToString(ke2)}}); err != nil {
		return
	}
	// the client stretches the passphrase before it can answer, which takes a slow device a while
	rctx, cancel := context.WithTimeout(ctx, max(s.cfg.AuthTimeout, time.Minute))
	_, data, err := ws.Read(rctx)
	cancel()
	if err != nil {
		return
	}
	var finish pairFinish
	ok = json.Unmarshal(data, &finish) == nil && finish.T == TPairFinish
	if ok {
		ke3, err := base64.StdEncoding.DecodeString(finish.KE3)
		ok = err == nil && verify(ke3) == nil
	}
	if !ok {
		s.log.Warn("wire: passphrase pairing failed", "ip", ip)
		fail(proto.ErrAuthFailed, "authentication failed")
		return
	}
	// switched off, or a new passphrase, while this one was being proved
	a, cur, ok := allowed()
	if !ok || cur.SetAt != v.SetAt {
		fail(proto.ErrAuthFailed, passphraseOff)
		return
	}
	dev, err := s.cfg.Auth.PassphraseRedeem(ip, start.PublicKey, start.DeviceName, a.Role)
	if err != nil {
		fail(proto.ErrAuthFailed, "the device could not be registered")
		return
	}
	s.log.Info("wire: device paired with the passphrase", "device", dev.Name, "role", dev.Role, "ip", ip)
	if s.writeDirect(ctx, ws, pairOK{T: TPairOK}) == nil {
		_ = ws.Close(websocket.StatusNormalClosure, "paired")
	}
}

// PassphraseOptions says how to pair with a relay of the player's account.
type PassphraseOptions struct {
	Key ed25519.PrivateKey // the device key being registered
	// Signer is used instead of Key when the private half cannot be read, as with a key a
	// browser holds. Its public key must be an ed25519.PublicKey; it signs the message as given.
	Signer     crypto.Signer
	Passphrase string
	DeviceName string
	// Fingerprint is the certificate the account's listing names ("" none). The certificate seen
	// must be that one, or be valid for the address's name. A browser checks it itself.
	Fingerprint string
	Timeout     time.Duration
	RootCAs     *x509.CertPool // replaces the system's roots (tests; a browser has its own)
}

// ErrUnreached marks a PairPassphrase failure in which nothing of the passphrase was sent: another
// address of the same relay may be tried without spending a guess.
var ErrUnreached = errors.New("wire: nothing was sent")

type unreached struct{ err error }

func (u unreached) Error() string   { return u.err.Error() }
func (u unreached) Unwrap() []error { return []error{u.err, ErrUnreached} }

// reachTimeout bounds connecting to one address.
const reachTimeout = 10 * time.Second

// deviceSigner gives what signs with a device key and its public half: signer when set, else key.
// All three results are zero when neither was given.
func deviceSigner(key ed25519.PrivateKey, signer crypto.Signer) (crypto.Signer, ed25519.PublicKey, error) {
	if signer == nil {
		if len(key) != ed25519.PrivateKeySize {
			return nil, nil, nil
		}
		signer = key
	}
	public, isEd := signer.Public().(ed25519.PublicKey)
	if !isEd || len(public) != ed25519.PublicKeySize {
		return nil, nil, errors.New("wire: the device key is not ed25519")
	}
	return signer, public, nil
}

// PairPassphrase registers opts.Key with the relay at rawURL (wss://host:port/tfsp) using the
// relay passphrase. The passphrase never leaves this function. Paired.Fingerprint is the
// certificate to pin, or "" when the pairing is bound to the relay's name.
func PairPassphrase(ctx context.Context, rawURL string, opts PassphraseOptions) (Paired, error) {
	var out Paired
	signer, public, err := deviceSigner(opts.Key, opts.Signer)
	if err != nil {
		return out, err
	}
	if signer == nil {
		return out, errors.New("wire: PassphraseOptions.Key or Signer is required")
	}
	if opts.Passphrase == "" {
		return out, ErrPassphrase
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "wss" {
		return out, fmt.Errorf("wire: pairing needs a wss:// address, not %q", rawURL)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/tfsp"
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	reach, done := context.WithTimeout(ctx, reachTimeout)
	defer done()
	ws, seen, err := dialPassphrase(reach, u, opts.RootCAs)
	if err != nil {
		return out, unreached{fmt.Errorf("wire: dial: %w", err)}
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
	if err := readJSON(reach, ws, &ch); err != nil {
		return out, unreached{fmt.Errorf("wire: reading challenge: %w", err)}
	}
	nonce, err := base64.StdEncoding.DecodeString(ch.Nonce)
	if ch.T != TChallenge || err != nil || len(nonce) == 0 {
		return out, unreached{errors.New("wire: not a relay")}
	}
	fingerprint, verified := seen()
	listed := fingerprint != "" && tlsutil.Normalize(opts.Fingerprint) == tlsutil.Normalize(fingerprint)
	byName := verified && ch.PairHost
	if !byName && !listed {
		return out, unreached{errors.New("wire: the relay's certificate is not the one in your account and is not valid for this address: nothing was sent")}
	}
	sig, err := signer.Sign(rand.Reader, nonce, crypto.Hash(0))
	if err != nil {
		return out, fmt.Errorf("wire: signing with the device key: %w", err)
	}
	start := pairStart{V: 1, T: TPairStart, PublicKey: base64.StdEncoding.EncodeToString(public), DeviceName: opts.DeviceName,
		Sig: base64.StdEncoding.EncodeToString(sig), Host: byName, With: withPassphrase}
	bind, value := bindCert, fingerprint
	if byName {
		bind = bindHost
		if value, err = HostBinding(u.String()); err != nil {
			return out, err
		}
	}
	client, err := passphraseConfig(passphraseContext(bind, value, start.PublicKey, start.DeviceName, nonce)).Client()
	if err != nil {
		return out, err
	}
	ke1, err := client.GenerateKE1([]byte(opts.Passphrase))
	if err != nil {
		return out, err
	}
	start.KE1 = []string{base64.StdEncoding.EncodeToString(ke1.Serialize())}
	if err := send(start); err != nil {
		return out, err
	}
	var answer pairAnswer
	if err := readJSON(ctx, ws, &answer); err != nil {
		var pe *ProtoError
		if errors.As(err, &pe) {
			return out, pe
		}
		return out, fmt.Errorf("wire: pairing: %w", err)
	}
	if answer.T != TPairAnswer || len(answer.KE2) != 1 {
		return out, errors.New("wire: this relay cannot pair with a passphrase: update it")
	}
	ke2, err := base64.StdEncoding.DecodeString(answer.KE2[0])
	if err != nil {
		return out, ErrPassphrase
	}
	m2, err := client.Deserialize.KE2(ke2)
	if err != nil {
		return out, ErrPassphrase
	}
	ke3, _, _, err := client.GenerateKE3(m2, pairClientID, pairServerID)
	if err != nil {
		return out, ErrPassphrase // nothing more is sent: the other side learns nothing further
	}
	if err := send(pairFinish{T: TPairFinish, KE3: base64.StdEncoding.EncodeToString(ke3.Serialize())}); err != nil {
		return out, err
	}
	var ok pairOK
	if err := readJSON(ctx, ws, &ok); err != nil {
		return out, err
	}
	if ok.T != TPairOK {
		return out, ErrPassphrase
	}
	out.Server = ch.Server
	if !byName {
		out.Fingerprint = fingerprint
	}
	return out, nil
}
