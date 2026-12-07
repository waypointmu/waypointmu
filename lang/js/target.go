// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"os"
	"strings"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Target is a world's JavaScript runtime as the package manager loads into it: a .wpk package
// whose lang is js gets its own realm there, started with start(gnext) (mpkg.Options.JS).
type Target struct{ rt *Runtime }

// PackageTarget is world's JavaScript runtime as a package target (the client's Options.JS).
func (rs *Runtimes) PackageTarget(world string) mpkg.Target { return Target{rt: rs.World(world)} }

// RunsJS implements mpkg.JSRunner: Attach loads this target's JavaScript packages, not the Lua ones.
func (Target) RunsJS() bool { return true }

// Mudlet implements mpkg.Target: a JavaScript runtime never runs Mudlet mode.
func (Target) Mudlet() bool { return false }

// LoadMudlet implements mpkg.Target: Mudlet packages are Lua.
func (Target) LoadMudlet(mpkg.Record, *mpkg.Archive, bool) error {
	return fmt.Errorf("a JavaScript world runtime does not run Mudlet packages")
}

// LoadWPK implements mpkg.Target: the package's realm is loaded with LoadFS from its folder, with
// the installed manifest's <subscribe> list (gnext.subscribe accepts only those), and start(gnext)
// runs once it has loaded. LoadFS reads and starts the package off this call, so a failure is
// reported through the Runtimes' Log (the binding's error path), not returned.
func (t Target) LoadWPK(rec mpkg.Record, _ []byte) error {
	if !strings.EqualFold(rec.Lang, "js") {
		return fmt.Errorf("%s is a %s package, not JavaScript", rec.Name, rec.Lang)
	}
	owner := perm.Principal{Kind: perm.WorldPkg, ID: rec.Name}
	if rec.Kind == mpkg.KindStd {
		owner.Hash = rec.Signer
		if owner.Hash == "" {
			owner.Hash = "sha256:" + rec.SHA256
		}
		// the client-wide context (world "") runs client extensions
		if rec.World == "" && rec.Scope == mpkg.ScopeGlobal {
			owner.Kind = perm.Extension
		}
	}
	t.rt.LoadFS(owner, os.DirFS(rec.Path), rec.Entry, rec.Subscribe, func(_ *Realm, err error) {
		if err != nil {
			t.rt.rs.logf("error", rec.Name, "load: %v", err)
		}
	})
	return nil
}

// Unload implements mpkg.Target: the package's realm is closed (its timers and listeners go with it).
func (t Target) Unload(rec mpkg.Record, _ bool) {
	if r := t.rt.realms[rec.Name]; r != nil {
		r.Close()
	}
}

// Owned implements mpkg.Target: a JavaScript realm's items are its own; the counts are not kept.
func (Target) Owned(string) map[string]int { return nil }
