// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package auth

// Pairing with the relay passphrase (swp/wire, passphrase.go): the limit on guessing and the
// registration of a device that proved it knows the passphrase.
//
// Every exchange the relay answers lets the caller test one guess, so each counts when it starts
// and is given back only when it succeeds. There is a limit for each address and one for all
// addresses together, kept on disk so that a restart does not reset it.

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Limits on passphrase exchanges that did not succeed.
const (
	PassphrasePerAddress  = 5 // in PassphraseAddressSpan
	PassphraseAddressSpan = 15 * time.Minute
	PassphrasePerHour     = 20 // all addresses together
	PassphrasePerDay      = 60
)

const passphraseGuardFile = "passphrase-guard.json"

type passTry struct {
	Addr string `json:"addr"`
	At   int64  `json:"at"` // unix ms
}

// guardAddr is what an address counts as: an IPv6 host is one of its /64.
func guardAddr(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

func (s *Store) loadTries(now time.Time) ([]passTry, error) {
	var t []passTry
	if err := readJSON(filepath.Join(s.dir, passphraseGuardFile), &t); err != nil {
		return nil, fmt.Errorf("auth: read %s: %w", passphraseGuardFile, err)
	}
	old := now.Add(-24 * time.Hour).UnixMilli()
	return slices.DeleteFunc(t, func(x passTry) bool { return x.At <= old }), nil
}

// PassphraseStart counts one exchange from ip, or refuses it with ErrRateLimited.
func (s *Store) PassphraseStart(ip string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	tries, err := s.loadTries(now)
	if err != nil {
		return err
	}
	addr := guardAddr(ip)
	here, hour := 0, 0
	for _, t := range tries {
		age := now.Sub(time.UnixMilli(t.At))
		if t.Addr == addr && age < PassphraseAddressSpan {
			here++
		}
		if age < time.Hour {
			hour++
		}
	}
	if here >= PassphrasePerAddress || hour >= PassphrasePerHour || len(tries) >= PassphrasePerDay {
		return ErrRateLimited
	}
	return atomicWrite(filepath.Join(s.dir, passphraseGuardFile), append(tries, passTry{Addr: addr, At: now.UnixMilli()}))
}

// PassphraseRedeem registers the device that proved it knows the passphrase, with role, and gives
// back the exchange PassphraseStart counted. The caller has verified the proof.
func (s *Store) PassphraseRedeem(ip, publicKey, deviceName, role string) (Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return Device{}, ErrAuthFailed
	}
	devs, err := s.loadDevices()
	if err != nil {
		return Device{}, err
	}
	id := DeviceID(pub)
	at := slices.IndexFunc(devs, func(d Device) bool { return d.PublicKey == publicKey })
	if at < 0 {
		if len(devs) >= maxDevices {
			return Device{}, errors.New("auth: too many registered devices")
		}
		name := deviceName
		if len(name) > maxNameLen {
			name = name[:maxNameLen]
		}
		if name == "" {
			name = "device-" + id[:4]
		}
		devs = append(devs, Device{DeviceID: id, Name: strings.ToValidUTF8(name, "?"), PublicKey: publicKey, CreatedAt: now.UnixMilli()})
		at = len(devs) - 1
	}
	devs[at].Role, devs[at].LastSeen, devs[at].Via = role, now.UnixMilli(), "account"
	if err := atomicWrite(s.devicesPath(), devs); err != nil {
		return Device{}, err
	}
	if tries, err := s.loadTries(now); err == nil {
		addr := guardAddr(ip)
		for i := len(tries) - 1; i >= 0; i-- {
			if tries[i].Addr == addr {
				_ = atomicWrite(filepath.Join(s.dir, passphraseGuardFile), slices.Delete(tries, i, i+1))
				break
			}
		}
	}
	return devs[at], nil
}

// ResetPassphraseGuard forgets the counted exchanges of dir: a new passphrase starts afresh.
func ResetPassphraseGuard(dir string) {
	_ = os.Remove(filepath.Join(dir, passphraseGuardFile))
}
