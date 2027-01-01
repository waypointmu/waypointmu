// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Commands of the standard library for a client that could not load it. The engine
// has its built-ins only, so these are the client's own: the simple ones work, the rest say
// that they are not supported yet.

package tfe

import (
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

var (
	// switches set a variable of the same name on or off.
	libSwitches = []string{"wrap", "more", "quiet", "login", "bamf", "borg", "cleardone", "background"}
	libOff      = map[string]string{"noquiet": "quiet", "nologin": "login", "nowrap": "wrap"}
	libLists    = map[string]string{"listdef": "", "listtrig": "-t", "listhook": "-h", "listbind": "-b"}
	// libMissing is what the library defines and there is nothing here for.
	libMissing = []string{"_echo", "_paste", "act", "cat", "clearfull", "escape", "expr", "first", "for",
		"insert", "isize", "last", "listfullhilite", "listgag", "listhilite",
		"listpartial", "lp", "nolog", "not", "nth", "paste", "ptime", "purgebind", "purgedef", "purgedeft",
		"purgegag", "purgehilite", "purgehook", "purgetrig", "quitdone", "rand", "redef", "replace",
		"reply", "rest", "runtime", "savehilite", "sockmload", "split", "sub", "time", "toggle",
		"undeft", "unhook", "untrig", "vercmp", "wrapspace"}
)

// InstallLibraryFallbacks is called once the library has had its chance to load: what it has not
// defined becomes a command of the client's. A library loaded later takes precedence.
func (in *Interp) InstallLibraryFallbacks() {
	ok := func() Value { return Int(1) }
	register := func(name string, f CmdFunc) {
		if _, have := in.e.Definition(name); have {
			return
		}
		if _, have := in.e.Command(name); have {
			return
		}
		in.RegisterCommand(name, f)
	}
	register("isvar", func(in *Interp, args string) Value {
		name := strings.TrimSpace(args)
		return Bool(slices.ContainsFunc(in.e.Globals(), func(v engine.GlobalVar) bool { return v.Name == name }))
	})
	for _, name := range libSwitches {
		register(name, func(in *Interp, args string) Value {
			switch a := strings.TrimSpace(args); {
			case a == "":
				in.Echo("% " + name + " is " + in.Var(name) + ".")
			case a == "on" || a == "off":
				in.SetVar(name, a)
			case name == "wrap":
				if n, err := strconv.Atoi(a); err == nil && n > 0 {
					in.SetVar("wrapsize", a)
					in.SetVar("wrap", "on")
					break
				}
				fallthrough
			default:
				in.Echo("% /" + name + ": expected on or off")
				return Int(0)
			}
			return ok()
		})
	}
	for name, v := range libOff {
		register(name, func(in *Interp, _ string) Value { in.SetVar(v, "off"); return ok() })
	}
	for name, flag := range libLists {
		register(name, func(in *Interp, args string) Value {
			return in.Exec("/@list " + flag + " " + args)
		})
	}
	for _, name := range libMissing {
		register(name, func(in *Interp, _ string) Value {
			in.Echo("% /" + name + " is not supported yet without the standard library.")
			return Int(0)
		})
	}
}

// isMacro is ismacro(), which the library defines as "/list -s -i - <args>" and scripts call while
// it is still loading: the number of a macro the arguments select, or 0.
func (in *Interp) isMacro(_ *engine.Engine, args []Value) (Value, error) {
	what := ""
	if len(args) > 0 {
		what = strings.TrimSpace(args[0].String())
	}
	if !strings.HasPrefix(what, "-") {
		if d, ok := in.e.Definition(what); ok {
			return Int(int64(d.Number)), nil
		}
		return Int(0), nil
	}
	if flag, ok := strings.CutPrefix(what, "-b"); ok {
		key, _ := option(flag)
		for _, k := range in.e.KeyBindings() {
			if k.Key == key || PrintToAscii(k.Key) == PrintToAscii(key) {
				return Int(int64(k.Number)), nil
			}
		}
		return Int(0), nil
	}
	for _, l := range in.lines("/@list -i " + what) {
		n, _, _ := strings.Cut(strings.TrimPrefix(l, "% "), ":")
		if id, err := strconv.Atoi(n); err == nil {
			return Int(int64(id)), nil
		}
	}
	return Int(0), nil
}
