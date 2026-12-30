// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"fmt"
	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
	"strings"
)

// Managed packages. A host can say that some packages are part of the app itself: they are baked into
// the binary (or its libs folder), the build's copy is the one that runs, and the user cannot change
// them. They update when the app does; only the packages the user installed are the user's to update.
//
// The host declares the set once, in Options.Managed, naming each package and the version its build
// carries. The manager then:
//
//   - refuses, with a typed error (ErrManaged, *ManagedError), to install, update, uninstall, pin, roll back,
//     switch the version of, link or accept from a game a managed package, from every caller (the Package
//     Manager's buttons, /package, the wpmu.pkg JavaScript API, GMCP+ offers). Turning a package on or off
//     in a world, its settings, its data and its permissions stay the user's;
//   - reports it as managed (LibraryItem.Managed, ManagedVersion) so a display shows no Update, Uninstall or
//     version control and lists it nowhere as an update;
//   - replaces a copy that differs from the build's (an older one a user installed or an earlier visit
//     left behind, or a newer one) with the build's, keeping the package's own data and choices:
//     ReconcileManaged, run at start.
//
// A package has one id however it is named: "c/waypointmu/help", "help" and "HELP" are the same package here.

// ErrManaged is what errors.Is matches for a refusal because the package is managed by the app.
var ErrManaged = errors.New("managed by the app")

// ManagedError is the refusal: Op says what was asked ("updated", "uninstalled", ...).
type ManagedError struct {
	ID, Op string
}

func (e *ManagedError) Error() string {
	return fmt.Sprintf("%s is managed by the app and cannot be %s here: it is part of the app and is updated when the app is updated.", e.ID, e.Op)
}

// Is makes errors.Is(err, ErrManaged) true.
func (e *ManagedError) Is(target error) bool { return target == ErrManaged }

// ManagedKey is the one name a package id is compared by: lower case, without the "c/waypointmu/" namespace of
// the first-party packages.
func ManagedKey(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	return strings.TrimPrefix(id, reservedNamespace)
}

// ManagedSet makes an Options.Managed from a map of package id (any spelling ManagedKey accepts) to the
// version the build carries.
func ManagedSet(versions map[string]string) func(id string) (string, bool) {
	by := make(map[string]string, len(versions))
	for id, v := range versions {
		by[ManagedKey(id)] = v
	}
	return func(id string) (string, bool) {
		v, ok := by[ManagedKey(id)]
		return v, ok
	}
}

// IsManaged says whether the host declared id managed.
func (m *Manager) IsManaged(id string) bool {
	_, ok := m.ManagedVersion(id)
	return ok
}

// ManagedVersion is the version of id the build carries ("" when it does not say), and whether id is managed.
func (m *Manager) ManagedVersion(id string) (string, bool) {
	if m.o.Managed == nil || strings.TrimSpace(id) == "" {
		return "", false
	}
	return m.o.Managed(ManagedKey(id))
}

// managedErr is the refusal for id when it is managed, else nil.
func (m *Manager) managedErr(id, op string) error {
	if m.IsManaged(id) {
		return &ManagedError{ID: id, Op: op}
	}
	return nil
}

// managedPlan refuses a plan that installs, updates or removes a managed package, naming it.
func (m *Manager) managedPlan(p stdPlan, op string) error {
	if p.p == nil {
		return nil
	}
	if err := m.withheld(p.p.Plan.Changes); err != nil {
		return err
	}
	for _, c := range p.p.Plan.Changes {
		// a package that needs a managed library and finds no installed record of it (a browser runs the app's own
		// copy from the page) plans it as a new dependency: that is not a change to the managed package, the app's
		// copy is what the dependent uses (stdCommit drops a record of another version the plan brings)
		if c.Dependency && c.Action == gmcpkg.ActionNew && m.IsManaged(c.ID) {
			continue
		}
		if err := m.managedErr(c.ID, op); err != nil {
			return err
		}
	}
	return nil
}

// withheld refuses a plan that brings in something this program never installs.
func (m *Manager) withheld(changes []gmcpkg.Change) error {
	for _, c := range changes {
		if pkg.IsWithheld(m.o.Withheld, c.ID) {
			return fmt.Errorf("%s: %w", c.ID, pkg.ErrWithheld)
		}
	}
	return nil
}

// dropManagedDeps removes the record of a managed package a commit put in only as a dependency when it is not
// the version the app carries: the app's copy runs, as ReconcileManaged would have it at the next start.
func (m *Manager) dropManagedDeps(g *gmcpkg.Manager, main string, installed []gmcpkg.Installed) []gmcpkg.Installed {
	var keep []gmcpkg.Installed
	for _, r := range installed {
		keep = append(keep, r)
		v, ok := m.ManagedVersion(r.ID)
		if !ok || strings.EqualFold(r.ID, main) || r.World != "" || v == "" || r.Version == v {
			continue
		}
		running := m.stdStopAll(r.ID, false)
		if _, err := g.Uninstall("", r.ID, gmcpkg.RemoveOptions{KeepData: true}); err != nil {
			for _, w := range running {
				_ = m.stdStart(w, r.ID, nil)
			}
			continue
		}
		if stdOption[bool](r, pkg.LibOption) {
			_, _ = m.libs().Retire(strings.TrimPrefix(r.ID, pkg.LibNamespace))
		}
		keep = keep[:len(keep)-1]
	}
	return keep
}

// ReconcileManaged makes what is installed of the managed packages the build's own, at start. archives are
// the signed copies the host carries (InstallShippedSet installs them, replacing a copy that differs, older or
// newer). A managed package the host carries no archive of (the web client runs its copy from the page) that has
// an installed record of another version, or one linked from a folder, has that record removed: the host's copy
// runs and the stale one is not shown, offered an update or run. The package's data and the player's choices
// are kept. each hears every message and failure; done is called once, last, with the ids that failed. Call it on
// the loop.
func (m *Manager) ReconcileManaged(archives [][]byte, each func(id, msg string, err error), done func(failed []string)) {
	if m.o.Managed == nil { // the seam is unused: exactly what it was
		m.InstallShippedSet(archives, each, done)
		return
	}
	have := map[string]bool{}
	for _, b := range archives {
		if p, err := gmcpkg.Open(b); err == nil {
			have[ManagedKey(p.Manifest.ID)] = true
		}
	}
	var stale []gmcpkg.Installed
	var all []gmcpkg.Installed
	if g, err := m.Std(); err == nil {
		all, _ = g.List() // the libraries too: the list the Package Manager shows leaves them to packages.json
	}
	for _, r := range all {
		if r.World != "" || have[ManagedKey(r.ID)] {
			continue
		}
		if v, ok := m.ManagedVersion(r.ID); ok && (r.Linked != "" || (v != "" && r.Version != v)) {
			stale = append(stale, r)
		}
	}
	var failed []string
	if len(stale) > 0 {
		if g, err := m.Std(); err == nil {
			for _, r := range stale {
				running := m.stdStopAll(r.ID, false)
				if _, err := g.Uninstall("", r.ID, gmcpkg.RemoveOptions{KeepData: true}); err != nil {
					for _, w := range running {
						_ = m.stdStart(w, r.ID, nil)
					}
					failed = append(failed, r.ID)
					if each != nil {
						each(r.ID, "", fmt.Errorf("%s %s could not be replaced by the copy in the app: %w", r.ID, r.Version, err))
					}
					continue
				}
				if stdOption[bool](r, pkg.LibOption) {
					_, _ = m.libs().Retire(strings.TrimPrefix(r.ID, pkg.LibNamespace))
				}
				m.logf("", "%% managed package %s: %s replaced by the version that is part of the app.", r.ID, r.Version)
			}
			m.stdChanged()
			m.libraryChanged()
		}
	}
	if len(archives) == 0 {
		if done != nil {
			done(failed)
		}
		return
	}
	m.InstallShippedSet(archives, each, func(f []string) {
		if done != nil {
			done(append(failed, f...))
		}
	})
}
