// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Copied from github.com/itsnotyoutoday/squatClientDaemon (same author and license); see docs/SQUATTER.md.

package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	s.SetClock(func() time.Time { return now })
	return s, &now
}

func req(t *testing.T, key ed25519.PrivateKey, nonce []byte) Request {
	t.Helper()
	return Request{PublicKey: PublicKeyB64(key), Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, nonce)), DeviceName: "laptop"}
}

// pair is a finished pairing exchange: the proof itself is swp/wire's.
func pair(s *Store, ip string, key ed25519.PrivateKey, code string) (Device, error) {
	return s.PairRedeem(ip, NormalizeCode(code), PublicKeyB64(key), "laptop")
}

func nonce() []byte { n := make([]byte, 32); _, _ = rand.Read(n); return n }

func TestPairingFlow(t *testing.T) {
	s, _ := newStore(t)
	key, _ := GenerateKey()
	n := nonce()
	if _, err := s.Authenticate("1.1.1.1", req(t, key, n), n); err != ErrAuthFailed {
		t.Fatalf("unpaired: %v", err)
	}
	code, exp, err := s.NewPairing()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$`).MatchString(code) {
		t.Fatalf("code %q", code)
	}
	if exp.Sub(time.Unix(1_700_000_000, 0)) != 5*time.Minute {
		t.Fatal("ttl")
	}
	offers, err := s.PairStart("1.1.1.1")
	if err != nil || len(offers) != 1 || offers[0].Code != NormalizeCode(code) {
		t.Fatalf("offers: %v %+v", err, offers)
	}
	d, err := pair(s, "1.1.1.1", key, code)
	if err != nil || d.DeviceID != DeviceIDOf(key) || len(d.DeviceID) != 16 {
		t.Fatalf("pair: %v %+v", err, d)
	}
	n2 := nonce()
	if _, err := s.Authenticate("1.1.1.1", req(t, key, n2), n2); err != nil {
		t.Fatalf("known device: %v", err)
	}
	// single use
	key2, _ := GenerateKey()
	if _, err := pair(s, "2.2.2.2", key2, code); err != ErrAuthFailed {
		t.Fatalf("reused code: %v", err)
	}
	if _, err := s.PairStart("2.2.2.2"); err != ErrNoPairing {
		t.Fatalf("offered a used code: %v", err)
	}
	// pairing again keeps one record and takes the new code's role
	viewer, _, _ := s.NewPairingRole(0, "viewer")
	if d, err := pair(s, "1.1.1.1", key, viewer); err != nil || d.Role != "viewer" {
		t.Fatalf("again: %v %+v", err, d)
	}
	devs, _ := s.Devices()
	if len(devs) != 1 {
		t.Fatalf("devices %v", devs)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(s.dir, "devices.json"))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode())
		}
	}
	if err := s.Revoke(devs[0].DeviceID[:6]); err != nil {
		t.Fatal(err)
	}
	if err := s.Revoke("zz"); err != ErrNoSuchDev {
		t.Fatal(err)
	}
	if _, err := s.Authenticate("1.1.1.1", req(t, key, n2), n2); err != ErrAuthFailed {
		t.Fatalf("revoked: %v", err)
	}
}

func TestExpiryAndNormalisation(t *testing.T) {
	s, now := newStore(t)
	code, _, _ := s.NewPairing()
	*now = now.Add(PairCodeTTL + time.Second)
	key, _ := GenerateKey()
	if _, err := s.PairStart("1.1.1.1"); err != ErrNoPairing {
		t.Fatalf("expired offered: %v", err)
	}
	if _, err := pair(s, "1.1.1.1", key, code); err != ErrAuthFailed {
		t.Fatalf("expired: %v", err)
	}
	code, _, _ = s.NewPairing()
	lower := strings.ToLower(code[:4] + " " + code[5:])
	if _, err := pair(s, "1.1.1.1", key, lower); err != nil {
		t.Fatalf("normalised: %v", err)
	}
}

func TestCodeBurnsAfterTries(t *testing.T) {
	s, now := newStore(t)
	code, _, _ := s.NewPairing()
	for i := range MaxCodeTries {
		// a fresh address each time: the code's own count is what stops this
		if _, err := s.PairStart(fmt.Sprintf("10.0.0.%d", i)); err != nil {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if _, err := s.PairStart("10.0.1.1"); err != ErrNoPairing {
		t.Fatalf("still offered: %v", err)
	}
	// the last exchange may still finish
	key, _ := GenerateKey()
	if _, err := pair(s, "10.0.0.4", key, code); err != nil {
		t.Fatalf("last try: %v", err)
	}
	_ = now
}

func TestOnlyNewestCodesOffered(t *testing.T) {
	s, now := newStore(t)
	var codes []string
	for range MaxPairOffers + 1 {
		c, _, _ := s.NewPairing()
		codes = append(codes, NormalizeCode(c))
		*now = now.Add(time.Second)
	}
	offers, err := s.PairStart("1.1.1.1")
	if err != nil || len(offers) != MaxPairOffers || offers[0].Code != codes[len(codes)-1] {
		t.Fatalf("offers: %v %+v", err, offers)
	}
}

func TestBadSignatureAndReplayedNonce(t *testing.T) {
	s, _ := newStore(t)
	code, _, _ := s.NewPairing()
	key, _ := GenerateKey()
	n1, n2 := nonce(), nonce()
	if _, err := pair(s, "1.1.1.1", key, code); err != nil {
		t.Fatal(err)
	}
	r := req(t, key, n1)
	if _, err := s.Authenticate("1.1.1.1", r, n2); err != ErrAuthFailed { // signature for another nonce
		t.Fatalf("replayed: %v", err)
	}
	r.Sig = base64.StdEncoding.EncodeToString(make([]byte, 64))
	if _, err := s.Authenticate("1.1.1.1", r, n1); err != ErrAuthFailed {
		t.Fatal(err)
	}
	r.PublicKey = "not base64!"
	if _, err := s.Authenticate("1.1.1.1", r, n1); err != ErrAuthFailed {
		t.Fatal(err)
	}
}

func TestRateLimit(t *testing.T) {
	s, now := newStore(t)
	known, _ := GenerateKey()
	code, _, _ := s.NewPairing()
	if _, err := pair(s, "9.9.9.9", known, code); err != nil {
		t.Fatal(err)
	}
	key, _ := GenerateKey()
	n := nonce()
	for i := range MaxFailures {
		if _, err := s.Authenticate("9.9.9.9", req(t, key, n), n); err != ErrAuthFailed {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := s.Authenticate("9.9.9.9", req(t, key, n), n); err != ErrRateLimited {
		t.Fatalf("locked: %v", err)
	}
	if _, err := s.PairStart("9.9.9.9"); err != ErrRateLimited {
		t.Fatalf("locked pairing: %v", err)
	}
	// a registered device is not shut out by someone else's failures at the same address
	if _, err := s.Authenticate("9.9.9.9", req(t, known, n), n); err != nil {
		t.Fatalf("known device while locked: %v", err)
	}
	if _, err := s.Authenticate("8.8.8.8", req(t, key, n), n); err != ErrAuthFailed { // other IP unaffected
		t.Fatalf("other ip: %v", err)
	}
	*now = now.Add(LockoutPeriod + time.Second)
	if s.Locked("9.9.9.9") {
		t.Fatal("lockout should have expired")
	}
}

func TestKeyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "device.key")
	k1, err := LoadOrCreateKey(p)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := LoadOrCreateKey(p)
	if err != nil || !k1.Equal(k2) {
		t.Fatal("key not stable")
	}
	nb := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	sig, err := SignNonce(k1, nb)
	if err != nil || len(sig) == 0 {
		t.Fatal(err)
	}
	if _, err := SignNonce(k1, "%%%"); err == nil {
		t.Fatal("bad nonce accepted")
	}
	os.WriteFile(p, []byte("junk"), 0o600)
	if _, err := LoadOrCreateKey(p); err == nil {
		t.Fatal("junk accepted")
	}
}
