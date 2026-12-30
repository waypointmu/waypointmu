// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worldcmds.go: the windows TF opens by name. cairn-gtf's cairn-worlds.tf makes /addworld typed with
// no arguments open the World manager on a new world, and /listworlds typed with no arguments or
// with -g open it on the list; from scripts, and with TF's arguments, both stay TinyFugue's
// (/@addworld, /@listworlds). The client gives TF the pieces: wpmu_dialog(name) (and /wpmu_dialog
// name), which opens one of the window's dialogs, %wpmu_dialogs, the names it knows, and
// wpmu_typed(), whether the macro asking was run by a line the player typed (gtfparser's Typed).
// wpmu has the same (internal/client/worlddlg.go). /addworld and /listworlds are client-level
// commands (front/remote route.go): typed in a tab attached from a relay they run here, as typed
// lines (App.Input, ExecTyped: api.go), and open this window's manager.

import (
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/tfe"
)

// Dialog names the "dialog" event carries for the World manager (frontend App.tsx).
const (
	DialogWorlds    = "worlds"
	DialogWorldsAdd = "worlds-add"
	// DialogPackageSettings takes a package id as its args.
	DialogPackageSettings = "package-settings"
)

// dialogs are the windows wpmu_dialog opens, by name.
// The GUI client knows the names of the dialogs its window opens (ui-common dialogEvent.ts), among them
// "package-settings <package id>", which pops up that package's settings form (forms.go). The TUI client
// (wpmu) knows worlds and worlds-add only.
var dialogs = map[string]bool{DialogWorlds: true, DialogWorldsAdd: true, "quick": true, "settings": true, "help": true,
	"history": true, "about": true, "libraries": true, "gplus": true, "packages": true, "mudletrepo": true,
	"diagnostics": true, "bugreport": true, "scriptlog": true, "widget-manager": true, "files": true,
	DialogPackageSettings: true}

// dialogNames is %wpmu_dialogs: the names, sorted, separated by spaces.
func dialogNames() string {
	out := make([]string, 0, len(dialogs))
	for n := range dialogs {
		out = append(out, n)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// installWorldCommands installs the pieces
// cairn-worlds.tf uses (/addworld is the engine's own).
func (e *Engine) installWorldCommands() {
	e.in.RegisterCommand("wpmu_dialog", func(_ *tfe.Interp, args string) tfe.Value {
		name, rest, _ := strings.Cut(strings.TrimSpace(args), " ")
		return e.openDialog(name, strings.TrimSpace(rest))
	})
	e.in.RegisterFunction("wpmu_dialog", func(_ *tfe.Interp, a []tfe.Value) (tfe.Value, error) {
		name, rest := "", ""
		if len(a) > 0 {
			name = a[0].String()
		}
		if len(a) > 1 {
			rest = a[1].String()
		}
		return e.openDialog(name, rest), nil
	})
	e.in.RegisterFunction("wpmu_typed", func(in *tfe.Interp, _ []tfe.Value) (tfe.Value, error) {
		if in.Typed() {
			return tfe.Int(1), nil
		}
		return tfe.Int(0), nil
	})
	e.in.SetVar("wpmu_dialogs", dialogNames())
}

// openDialog asks the window to open the dialog name (args, when given, go with it); 1 when it
// was asked, 0 for a name the window does not know.
func (e *Engine) openDialog(name, args string) tfe.Value {
	if !dialogs[name] {
		if name == "" {
			e.echo("% Usage: /wpmu_dialog <name> [args]  (names: " + dialogNames() + ")")
		} else {
			e.echo("% /wpmu_dialog: no window named " + name + " (names: " + dialogNames() + ")")
		}
		return tfe.Int(0)
	}
	if name == DialogPackageSettings {
		if args == "" {
			e.echo("% /wpmu_dialog package-settings: a package id expected (/wpmu_dialog package-settings <package id>)")
			return tfe.Int(0)
		}
		if err := e.OpenPackageSettings(args); err != nil {
			e.echo("% /wpmu_dialog package-settings: " + err.Error())
			return tfe.Int(0)
		}
		return tfe.Int(1)
	}
	data := map[string]any{"name": name}
	if args != "" {
		data["args"] = args
	}
	e.emitOnce("", "dialog", data)
	return tfe.Int(1)
}

// WorldFile is the file TinyFugue's /saveworld writes with no argument (the WORLDFILE macro, "~"
// expanded; "" when none is defined), and whether the interpreter's restriction forbids writing
// files (TF's /restrict file).
func (e *Engine) WorldFile() (path string, restricted bool) {
	_ = e.Do(func() {
		path, _ = e.in.WorldFile()
		restricted = e.in.Restriction() >= tfe.RestrictFile
	})
	return path, restricted
}
