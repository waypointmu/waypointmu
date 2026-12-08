// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "strings"

// player.go: what only the player may do. /package, /mudletrepo and /extensions are TinyFugue
// commands, so a macro, a trigger or a script can run them. A line that raises what code may do
// (install, enable, link, grant, trust, developer mode, an answer to a question) is refused unless
// it is the very line the player submitted at the keyboard (lang/tf Keyboard). A script may look,
// and may lower: list, disable, suspend, revoke, uninstall.

// NotTyped is said when a script tries such a line.
const NotTyped = "% Refused: only a line you type yourself can do that, not a macro, trigger, timer, script, link or " +
	"button, nor text one of them put on the input line. Clear the input line and type the command yourself."

// scriptSubs are the /package subcommands a script may run.
var scriptSubs = map[string]bool{"list": true, "info": true, "help": true, "grants": true, "disable": true,
	"suspend": true, "revoke": true, "uninstall": true, "reload": true, "order": true, "pin": true, "settings": true}

// NeedsPlayer reports whether "/package args" is the player's alone.
func NeedsPlayer(args string) bool {
	t := tokens(args)
	if len(t) == 0 {
		return false
	}
	second := ""
	if len(t) > 1 {
		second = strings.ToLower(t[1])
	}
	switch strings.ToLower(t[0]) { // stdSubcommand's
	case "search", "migrate":
		return false
	case "developer":
		return !(len(t) == 2 && second == "off")
	case "source", "sources":
		return !(second == "" || second == "list" || second == "untrust" || second == "remove")
	}
	a, err := parsePackageArgs(args)
	if err != nil {
		return false // it does nothing
	}
	if a.enable != "" || a.incl != "" {
		return true
	}
	return a.sub != "" && !scriptSubs[a.sub]
}

// NeedsPlayerRepo is NeedsPlayer for "/mudletrepo args".
func NeedsPlayerRepo(args string) bool {
	sub, _ := splitName(args)
	return strings.EqualFold(sub, "install")
}

// NeedsPlayerExtensions is NeedsPlayer for "/extensions args": switching on, back to the default,
// and developer folders.
func NeedsPlayerExtensions(args string) bool {
	t := strings.Fields(strings.ToLower(args))
	if len(t) == 0 {
		return false
	}
	switch t[0] {
	case "on", "default", "enable":
		return true
	case "dev":
		return t[len(t)-1] != "off"
	}
	return false
}

// TypedLine reports whether line, as the player submitted it, is itself the command /<name> args
// for one of names.
func TypedLine(line, args string, names ...string) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return false
	}
	cmd, ok := strings.CutPrefix(f[0], "/")
	if !ok {
		return false
	}
	cmd = strings.TrimPrefix(cmd, "@")
	for _, n := range names {
		if cmd == n {
			return strings.Join(f[1:], " ") == strings.Join(strings.Fields(args), " ")
		}
	}
	return false
}
