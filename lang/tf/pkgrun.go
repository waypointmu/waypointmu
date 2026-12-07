// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"os"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// PackageRunner runs the TF of packages (mpkg.Options.TF) in the client's interpreter. A TF
// package is not confined: it can do what the player can. What it defines is tagged with the
// package (the interpreter's origins), so unloading removes its macros, triggers, hooks and
// key bindings; a /repeat or /quote it started runs on until it ends.
func PackageRunner(in *gtfparser.Interp) mpkg.TFRunner { return tfPackages{in} }

type tfPackages struct{ in *gtfparser.Interp }

// LoadTF implements mpkg.TFRunner.
func (p tfPackages) LoadTF(owner, file string) (err error) {
	if _, err := os.Stat(file); err != nil {
		return err
	}
	p.in.DoAs(owner, func() { err = p.in.LoadFile(file) })
	return err
}

// UnloadTF implements mpkg.TFRunner.
func (p tfPackages) UnloadTF(owner string) {
	for _, m := range p.in.Macros() {
		if m.Origin() == owner {
			p.in.UndefID(m.ID)
		}
	}
}
