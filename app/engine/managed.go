// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// managed.go: the packages that are part of the build, when a host says so through Options.Managed (a seam: nothing
// is managed by default). The rules themselves (refusing install, update, uninstall and
// version changes, swapping a copy that differs) are mpkg's (managed.go); this file answers "is it managed?"
// for the parts of the engine that do not go through the package manager, and puts the answer on what the
// Package Manager lists.

import (
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// managedOf is Options.Managed: nothing is managed unless the host declared it. The desktop client declares nothing,
// so for it every path here is as it was; only a host that sets the seam (the web client, through the package manager
// it builds itself) gets the locks.
func (e *Engine) managedOf(key string) (string, bool) {
	if e.o.Managed != nil {
		return e.o.Managed(mpkg.ManagedKey(key))
	}
	return "", false
}

// IsManaged says whether id is part of this build: it cannot be changed by the user.
func (e *Engine) IsManaged(id string) bool {
	_, ok := e.managedOf(id)
	return ok
}

// managedErr is the refusal for id when it is managed, else nil.
func (e *Engine) managedErr(id, op string) error {
	if e.IsManaged(id) {
		return &mpkg.ManagedError{ID: id, Op: op}
	}
	return nil
}

// managedHook is what the package manager is given: nil, the unused seam, unless the host declared a set.
func (e *Engine) managedHook() func(string) (string, bool) {
	if e.o.Managed == nil {
		return nil
	}
	return e.managedOf
}
