// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

// The package manager, under the UI's EngineAPI names. registryPackages, packageInstall and
// libraryOp wait for the network or for the player's consent: a shell must not run them where it
// would hold up the answer (answerPackageConsent).
func (b *Bridge) library() map[string]func(json.RawMessage) (any, error) {
	e := b.svc.Engine()
	worlds := func() []string {
		out := []string{}
		for _, w := range b.svc.Config().Worlds() {
			out = append(out, config.TFWorldName(w.Name))
		}
		return out
	}
	return map[string]func(json.RawMessage) (any, error){
		"library": take(func(none) (any, error) { return e.Library(worlds()), nil }),
		"libraryOp": take(func(o engine.LibOp) (any, error) {
			if o.World != "" {
				o.World = b.packageWorld(o.World)
			}
			return e.LibraryOp(o)
		}),
		"registryPackages": take(func(none) (any, error) { return e.RegistryPackages() }),
		"packageInstall": take(func(a struct {
			World  string `json:"world"`
			Arg    string `json:"arg"`
			Origin string `json:"origin"`
		}) (any, error) {
			if a.World != "" {
				a.World = b.packageWorld(a.World)
			}
			return e.PackageInstall(a.World, a.Arg, a.Origin)
		}),
	}
}
