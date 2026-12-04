// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// /package, /mudletrepo and /extensions are not TinyFugue commands; both WaypointMU clients add
// them here when their Client has the managers (pkg/mpkg). They act on the current world: the one
// whose text or event is being processed, else the foreground one, else the interpreter's.

// Packager is a Client with a package manager.
type Packager interface {
	Packages() *mpkg.Commands
}

// Extensioner is a Client that can list and switch its extensions (/extensions).
type Extensioner interface {
	ExtensionsCommand(world, args string)
}

func (h *Host) attachPackages(in *gtfparser.Interp) {
	if p, ok := h.c.(Packager); ok {
		pkgCmd := func(in *gtfparser.Interp, args string) gtfparser.Value {
			c := p.Packages()
			if c == nil {
				in.Echo("% /package: packages are not available in this client")
				return gtfparser.Int(0)
			}
			c.Package(h.commandWorld(), args)
			return gtfparser.Int(1)
		}
		in.RegisterCommand("package", pkgCmd)
		in.RegisterCommand("pkg", pkgCmd) // 06's spelling (docs/design/25 6.1)
		in.RegisterCommand("mudletrepo", func(in *gtfparser.Interp, args string) gtfparser.Value {
			c := p.Packages()
			if c == nil {
				in.Echo("% /mudletrepo: packages are not available in this client")
				return gtfparser.Int(0)
			}
			c.MudletRepo(h.commandWorld(), args)
			return gtfparser.Int(1)
		})
	}
	if e, ok := h.c.(Extensioner); ok {
		in.RegisterCommand("extensions", func(in *gtfparser.Interp, args string) gtfparser.Value {
			e.ExtensionsCommand(h.commandWorld(), strings.TrimSpace(args))
			return gtfparser.Int(1)
		})
	}
}

// commandWorld is the world a client command acts on ("" none).
func (h *Host) commandWorld() string {
	if w := h.CurrentWorld(); w != "" {
		return w
	}
	if h.in != nil {
		return h.in.CurrentWorld()
	}
	return ""
}
