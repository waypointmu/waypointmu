// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// The trust settings page: what packages and connections trust, and forgetting it. Only a window
// the player is at may call AcceptName and the Forget and Remove functions; they are not offered to scripts, agents or
// remote control. Nothing here adds trust.

import (
	"context"
	"time"

	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// TrustSettings is the trust settings page.
type TrustSettings struct {
	mpkg.TrustView
	Certificates []certpin.Pin `json:"certificates"` // TLS certificates the player accepted
}

// TrustSettings reads what is trusted now.
func (e *Engine) TrustSettings() (TrustSettings, error) {
	var out TrustSettings
	var err error
	if derr := e.Do(func() {
		out.TrustView, err = e.pkgManager().Trust()
		out.Certificates = e.pins().Accepted()
	}); derr != nil {
		return out, derr
	}
	return out, err
}

// RefreshTrust fetches the trust list and revocations again and stops what may no longer run.
// The strings are warnings (a repository out of reach, a list refused). It blocks on the network.
func (e *Engine) RefreshTrust() (TrustSettings, []string, error) {
	var m *mpkg.Manager
	if err := e.Do(func() { m = e.pkgManager() }); err != nil {
		return TrustSettings{}, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	warn, err := m.RefreshTrust(ctx)
	if derr := e.Do(m.RecheckTrust); err == nil {
		err = derr
	}
	out, verr := e.TrustSettings()
	if err == nil {
		err = verr
	}
	return out, warn, err
}

func (e *Engine) forgetTrust(f func(*mpkg.Manager) error) error {
	var err error
	if derr := e.Do(func() { err = f(e.pkgManager()) }); derr != nil {
		return derr
	}
	return err
}

// RemoveConfiguredRoot removes a root added in repository.json (TrustRoot.From says which can be).
func (e *Engine) RemoveConfiguredRoot(keyID string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.RemoveConfiguredRoot(keyID) })
}

// ForgetRoot drops what is remembered of a root (TrustSettings.Remembered): its list, names and
// revocations. Ask first: an older list for that root is then no longer refused.
func (e *Engine) ForgetRoot(id string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.ForgetRoot(id) })
}

// AcceptName is the player agreeing that a moved name now belongs to the key shown.
func (e *Engine) AcceptName(namespace, keyID string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.AcceptName(namespace, keyID) })
}

// ForgetRepository removes an added package repository.
func (e *Engine) ForgetRepository(name string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.ForgetRepository(name) })
}

// ForgetGame withdraws trust in a game's address (host:port) and its origin key.
func (e *Engine) ForgetGame(origin string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.ForgetGame(origin) })
}

// ForgetTrustedFile withdraws trust in an author's package files for an id.
func (e *Engine) ForgetTrustedFile(id string) error {
	return e.forgetTrust(func(m *mpkg.Manager) error { return m.ForgetTrustedFile(id) })
}

// ForgetCertificate drops the TLS certificate accepted for an address.
func (e *Engine) ForgetCertificate(host, port string) error {
	var err error
	if derr := e.Do(func() { _, err = e.pins().Forget(host, port) }); derr != nil {
		return derr
	}
	return err
}
