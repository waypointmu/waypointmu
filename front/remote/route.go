// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// route.go: where a line typed in a world held by a relay goes (docs/design/05-forwarding.md,
// "What a typed line acts on"). A relay is another engine this client is attached to; the world's
// scripts and its game connection live there, so game input and world or script commands (/send,
// /def, /set, /trigger, /lua, /js...) go there with the world's other input. Commands about this
// computer and this client (/connect opens a world here, or on a relay with -r; /quit, /devtools,
// /help...) never do: they run in the engine of the display they are typed on. The WaypointMU Client
// routes its attached tabs' input with this table; wpmu runs every typed command itself, as
// TinyFugue does, so the rule holds there without it.

import (
	"slices"
	"strings"
)

// Route is where a typed line goes.
type Route int

const (
	// ToRelay: the engine that holds the world (game input, world and script commands).
	ToRelay Route = iota
	// Here: this display's own engine (a client-level command).
	Here
)

// localCommands are the client-level commands: they act on this computer or this client's window,
// never on the relay a world is attached from. Everything else that starts with "/" is a world or
// script command and goes to the relay with the world's other input. /package, /mudletrepo and
// /extensions act on this computer's library for the attached world too (docs/design/25 5.3: an
// attached world's packages run in the rendering client; a relay's own packages are managed on
// the relay).
var localCommands = map[string]bool{
	// connections this computer opens (on itself, or on a relay with /connect -r), its world list
	"connect": true, "addworld": true, "unworld": true, "listworlds": true, "saveworld": true,
	"renameworld": true, "worldset": true, "addtiny": true,
	// the program
	"quit": true, "exit": true, "restart": true, "suspend": true, "version": true, "features": true,
	"sh": true, "lcd": true,
	// the window and its tools
	"devtools": true, "winnav": true, "hints": true, "emoji": true, "help": true, "shortcuts": true,
	"copy": true, "speech": true, "bugreport": true, "diaglog": true,
	// libraries, boot questions and the client's state
	"lib": true, "fetch_libs": true, "wpstate": true, "wpask": true, "wpmu_boot": true,
	// packages: this computer's library, attached worlds included (25 5.3)
	"package": true, "pkg": true, "mudletrepo": true, "extensions": true,
	// relays (wpmu's /attach)
	"attach": true, "detach": true,
}

// LocalCommands lists the client-level commands (without the slash), sorted.
func LocalCommands() []string {
	out := make([]string, 0, len(localCommands))
	for c := range localCommands {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}

// IsLocalCommand reports whether name (with or without its slash) is a client-level command.
func IsLocalCommand(name string) bool {
	return localCommands[strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(name, "/"), "@"))]
}

// CommandName is the command a typed line runs, lower case and without its slash ("" for a line
// that is not a command). TinyFugue's /@name (the built-in, not a macro of that name) names the
// same command.
func CommandName(text string) string {
	t := strings.TrimLeft(text, " \t")
	if !strings.HasPrefix(t, "/") {
		return ""
	}
	name, _, _ := strings.Cut(strings.TrimPrefix(t[1:], "@"), " ")
	return strings.ToLower(name)
}

// RouteTyped says where a line typed in a world held by a relay goes.
func RouteTyped(text string) Route {
	if n := CommandName(text); n != "" && localCommands[n] {
		return Here
	}
	return ToRelay
}
