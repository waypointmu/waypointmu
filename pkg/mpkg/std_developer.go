// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Developer mode of the packaging standard (part V, section 4C), for a settings switch or
// /package developer.

import (
	"errors"
	"fmt"

	"github.com/waypointmu/gmcpkg"
)

// DeveloperWarning is what a client says before developer mode goes on.
const DeveloperWarning = "Unsigned package files and folders will be able to run code, without any check of who made them."

// Developer reports whether developer mode is on.
func (m *Manager) Developer() bool {
	g, err := m.Std()
	if err != nil {
		return false
	}
	ov, err := g.Overview()
	return err == nil && ov.Developer
}

// SetDeveloper turns developer mode on or off; only the player may ask for it. Turning it on
// shows the warning (asker nil: the manager's) unless it is on already, and then offers, one
// by one, to run the unsigned package files that were installed while it was off. Turning it
// off stops what only it let run. done runs on the loop, once.
func (m *Manager) SetDeveloper(world string, on bool, asker Asker, done Done) {
	g, err := m.Std()
	if err != nil {
		done.call("", err)
		return
	}
	say := "% Developer mode is " + map[bool]string{true: "on", false: "off"}[on] + "."
	set := func() bool {
		if err := g.SetDeveloper(on); err != nil {
			done.call("", err)
			return false
		}
		m.stdChanged()
		return true
	}
	if !on {
		if set() {
			m.stdRecheck()
			done.call(say, nil)
		}
		return
	}
	offer := func() {
		list, err := g.Unvouched()
		if err != nil {
			done.call(say, err)
			return
		}
		m.offerUnverified(world, list, asker, func(err error) { done.call(say, err) })
	}
	if m.Developer() {
		offer()
		return
	}
	m.askerFor(asker).Confirm(Consent{World: world, Kind: KindStd, Name: "developer", Title: "Turn developer mode on?",
		Warn: DeveloperWarning}, func(yes bool) {
		if !yes {
			done.call("", errors.New("developer mode stays off"))
			return
		}
		if set() {
			offer()
		}
	})
}

// offerUnverified asks about each and starts what the player agrees to.
func (m *Manager) offerUnverified(world string, list []gmcpkg.Installed, asker Asker, done func(error)) {
	var failed []error
	var next func(i int)
	next = func(i int) {
		if i >= len(list) {
			done(errors.Join(failed...))
			return
		}
		r := list[i]
		m.askerFor(asker).Confirm(Consent{World: world, Kind: KindStd, Name: r.ID,
			Title: fmt.Sprintf("Run %q %s (%s) now?", nz(r.Title, r.ID), r.Version, r.ID),
			Lines: []string{"It was installed while developer mode was off, so its code has not run."},
			Warn:  "Developer mode: this package is not signed and is not checked at all."}, func(yes bool) {
			if yes {
				if err := m.runUnverified(r); err != nil {
					failed = append(failed, fmt.Errorf("%s: %w", r.ID, err))
				}
			}
			next(i + 1)
		})
	}
	next(0)
}

func (m *Manager) runUnverified(r gmcpkg.Installed) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	if err := g.RunUnverified(r.World, r.ID); err != nil {
		return err
	}
	m.stdChanged()
	if r.ClientWide {
		m.StartClientWide()
		return nil
	}
	worlds := sortedWorlds(r.Worlds)
	if r.World != "" {
		worlds = []string{r.World}
	}
	var failed []error
	for _, w := range worlds {
		if r.ActiveIn(w) {
			delete(m.stdFailed, stdRunKey(w, r.ID))
			if err := m.stdStart(w, r.ID, nil); err != nil {
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}
