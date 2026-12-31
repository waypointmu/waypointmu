// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package attach

// account.go: pairing with a relay listed in the player's account, with the relay passphrase
// (swp/wire, passphrase.go). The list is read by whoever holds the sign-in (swp/account); nothing
// here sees the account's token.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/swp/account"
	"github.com/waypointmu/waypointmu/swp/wire"

	"github.com/waypointmu/waypointmu/app/config"
)

// AccountRelay is a listed relay to pair with: the listing as the account has it, and what the
// player typed.
type AccountRelay struct {
	Relay       string   `json:"relay"`
	Name        string   `json:"name"`
	Addresses   []string `json:"addresses"`
	Fingerprint string   `json:"fingerprint"`
	Passphrase  string   `json:"passphrase"`
	Replace     string   `json:"replace"` // a paired relay this pairing replaces ("": the one paired from this listing, if any)
}

// PairAccount registers this device with a.Relay using its passphrase, stores it and connects it.
// The addresses are tried in turn, but only past those where the passphrase was never used: each
// answer from a relay to it spends one of the few guesses the relay allows.
func (s *Service) PairAccount(a AccountRelay) (PairResult, error) {
	if a.Relay == "" || len(a.Addresses) == 0 {
		return PairResult{}, errors.New("that relay has no address")
	}
	if a.Passphrase == "" {
		return PairResult{}, errors.New("the relay passphrase is required")
	}
	var old *config.Squatter
	for _, x := range s.o.Config.Squatters() {
		if a.Replace != "" && x.ID == a.Replace || a.Replace == "" && x.AccountRelay == a.Relay {
			o := x
			old = &o
			break
		}
	}
	if a.Replace != "" && old == nil {
		return PairResult{}, fmt.Errorf("no paired relay %s to pair again", a.Replace)
	}
	key, err := s.DeviceKey()
	if err != nil {
		return PairResult{}, err
	}
	var tried []string
	for _, address := range a.Addresses[:min(len(a.Addresses), 8)] {
		u, err := url.Parse(address)
		if err != nil || u.Scheme != "wss" || u.Hostname() == "" {
			continue
		}
		port := 443
		if p := u.Port(); p != "" {
			if port, err = strconv.Atoi(p); err != nil {
				continue
			}
		}
		p, err := wire.PairPassphrase(s.ctx, address, wire.PassphraseOptions{Key: key, Passphrase: a.Passphrase,
			DeviceName: s.o.DeviceName, Fingerprint: a.Fingerprint, RootCAs: s.o.RootCAs})
		var pe *wire.ProtoError
		switch {
		case errors.Is(err, wire.ErrUnreached):
			tried = append(tried, fmt.Sprintf("%s (%v)", net.JoinHostPort(u.Hostname(), strconv.Itoa(port)), err))
			continue
		case errors.As(err, &pe):
			return PairResult{}, fmt.Errorf("pairing failed: %s", account.Clean(pe.Message))
		case err != nil:
			return PairResult{}, fmt.Errorf("pairing failed: %w", err)
		}
		name := strings.TrimSpace(account.Clean(a.Name))
		if name == "" {
			name = u.Hostname()
		}
		q := config.Squatter{ID: "sq" + config.NewID(), Name: name, Host: u.Hostname(), Port: port,
			Path: u.Path, Kind: config.KindWPMU, Fingerprint: p.Fingerprint, AccountRelay: a.Relay}
		if old != nil {
			q.ID = old.ID
		}
		return s.keep(q, old)
	}
	if len(tried) == 0 {
		return PairResult{}, errors.New("that relay has no address this app can use")
	}
	return PairResult{}, fmt.Errorf("cannot reach the relay securely: %s", strings.Join(tried, "; "))
}
