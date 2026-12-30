// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package mpkg

import (
	"errors"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
)

// A plan of the package manager that brings in a withheld library, itself or as a dependency, is
// refused.
func TestWithheldPlanIsRefused(t *testing.T) {
	m := &Manager{o: Options{Withheld: []string{"tf-lib"}}}
	with := []gmcpkg.Change{{ID: "c/someone/thing"}, {ID: "c/waypointmu/tf-lib", Dependency: true}}
	if err := m.withheld(with); !errors.Is(err, pkg.ErrWithheld) {
		t.Fatalf("%v", err)
	}
	if err := m.withheld(with[:1]); err != nil {
		t.Fatalf("%v", err)
	}
}
