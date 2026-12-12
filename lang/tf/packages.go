// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// /package, /mudletrepo and /extensions are not TinyFugue commands; both WaypointMU clients add
// them here when their Client has the managers (pkg/mpkg). They act on the current world: the one
// whose text or event is being processed, else the foreground one, else the interpreter's.

// Packager is a Client with a package manager.
type Packager interface {
	Packages() *mpkg.Commands
}

// RepoBrowser is a Client with a window for Mudlet's package repository (the GUI): /mudletrepo typed with
// nothing after it opens that window (it shows the world in front, if any), and with a subcommand it works as text, as in wpmu.
// OpenMudletRepo reports whether it opened one.
type RepoBrowser interface {
	OpenMudletRepo(world string) bool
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
			if mpkg.NeedsPlayer(args) && !PlayerTyped(h.c, args, "package", "pkg") {
				in.Echo(mpkg.NotTyped)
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
			if mpkg.NeedsPlayerRepo(args) && !PlayerTyped(h.c, args, "mudletrepo") {
				in.Echo(mpkg.NotTyped)
				return gtfparser.Int(0)
			}
			world := h.commandWorld()
			if b, ok := h.c.(RepoBrowser); ok && strings.TrimSpace(args) == "" && b.OpenMudletRepo(world) {
				return gtfparser.Int(1)
			}
			c.MudletRepo(world, args)
			return gtfparser.Int(1)
		})
	}
	if e, ok := h.c.(Extensioner); ok {
		in.RegisterCommand("extensions", func(in *gtfparser.Interp, args string) gtfparser.Value {
			if mpkg.NeedsPlayerExtensions(args) && !PlayerTyped(h.c, args, "extensions") {
				in.Echo(mpkg.NotTyped)
				return gtfparser.Int(0)
			}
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

// Keyboard is a client that knows the line the player is submitting at the keyboard now: "" for
// everything else (macros, triggers, hooks, timers, scripts, /dokey newline run by a script).
type Keyboard interface{ KeyboardLine() string }

// keyboardOnce is a Keyboard whose typed line counts for one command only.
type keyboardOnce interface{ UsedKeyboardLine() }

// PlayerTyped reports whether the command /<name> args running now is what the player typed. A
// client that cannot tell never says yes. One typed line is one such command: a macro or hook
// that runs it again, to answer the next question too, is not the player.
func PlayerTyped(client any, args string, names ...string) bool {
	k, ok := client.(Keyboard)
	if !ok || !mpkg.TypedLine(k.KeyboardLine(), args, names...) {
		return false
	}
	if u, ok := client.(keyboardOnce); ok {
		u.UsedKeyboardLine()
	}
	return true
}
