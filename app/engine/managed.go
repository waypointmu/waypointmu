// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// managed.go: the packages that are part of the build. The engine always manages its built-in Cairn libraries;
// a host adds its own through Options.Managed. The rules themselves (refusing install, update, uninstall and
// version changes, swapping a copy that differs) are mpkg's (managed.go); this file answers "is it managed?"
// for the parts of the engine that do not go through the package manager, and puts the answer on what the
// Package Manager lists.

import (
	"strings"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// managedOf is Options.Managed with the built-in Cairn libraries added: key is mpkg.ManagedKey form.
func (e *Engine) managedOf(key string) (string, bool) {
	key = mpkg.ManagedKey(key)
	if lang, ok := strings.CutPrefix(key, "cairn-"); ok {
		if src, ok := stdlib.Sources[lang]; ok {
			return src.Version, true
		}
	}
	if e.o.Managed != nil {
		return e.o.Managed(key)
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
