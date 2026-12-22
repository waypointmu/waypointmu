// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/lang/tf"
)

// /abi: the TinyFugue binder of the language-neutral table (abi/). TF is string-based, so there is
// no per-call binding: one command calls any offered entry through abi.Invoke, the same handler JS
// and Lua reach, with the player's own authority (TF is the player's, as /js and /lua are).
//
//	/abi [-p] [-i id] [-c macro] <path> [args...]   call an entry
//	/abi -l                                          list the entries offered
//	/abi -h <path>                                   describe one
//
// The result goes to the TF variable abi_result (abi_result_<id> with -i, for calls that overlap),
// an error to abi_error (abi_error_<id>), both emptied first; -p prints the result; -c runs
// "/<macro> <result>" afterwards (the callback form of an async entry: every entry here answers at
// once, so the callback runs before /abi returns). TF variables are the space the engines share:
// a Lua script reads them through wpmu.on("var", ...) and /lua, a JS one through wpmu.tf.eval.
// /js and /lua stay the escape hatch for anything /abi does not offer.

type tfCtx struct{ e *Engine }

func (c tfCtx) Check(string) error      { return nil } // the player's own command: every capability
func (c tfCtx) World() string           { return c.e.scriptWorld() }
func (c tfCtx) ClientLevel() bool       { return false }
func (c tfCtx) ScriptsOff(string) bool  { return false }
func (c tfCtx) Front() string           { return tf.FrontGUI }
func (c tfCtx) Version() string         { return "" }
func (c tfCtx) Live() bool              { return true }
func (c tfCtx) Language() string        { return "tf" }
func (c tfCtx) Log(level, text string)  { c.e.echo("% [" + level + "] " + text) }
func (c tfCtx) ExecAllowed(string) bool { return false }
func (c tfCtx) Hosts() abi.Hosts {
	return abi.Hosts{Widgets: jsWidgets{c.e}, Display: func(string) display.Caps { return c.e.caps }}
}

// cmdABI is /abi.
func (e *Engine) cmdABI(args string) {
	args = strings.TrimSpace(args)
	var print bool
	var id, macro string
	for strings.HasPrefix(args, "-") {
		f, rest, _ := strings.Cut(args, " ")
		rest = strings.TrimSpace(rest)
		switch f {
		case "-p":
			print = true
		case "-l":
			e.echo(strings.TrimRight(abi.HelpText(), "\n"))
			return
		case "-h":
			ent, ok := abi.Lookup(rest)
			if !ok {
				e.echo("% /abi: no such entry " + rest)
				return
			}
			e.echo(fmt.Sprintf("%s(%s) [%s, tier %s]: %s Permission: %s.", ent.Path, strings.Join(ent.ParamNames(), ", "), ent.Kind, ent.TierOf(), ent.Doc, ent.PermDoc))
			return
		case "-i", "-c":
			v, r2, _ := strings.Cut(rest, " ")
			if f == "-i" {
				id = v
			} else {
				macro = v
			}
			rest = strings.TrimSpace(r2)
		default:
			e.echo("% /abi: unknown option " + f)
			return
		}
		args = rest
	}
	path, argText, _ := strings.Cut(args, " ")
	if path == "" {
		e.echo("% usage: /abi [-p] [-i id] [-c macro] <path> [args...]   (/abi -l lists the entries)")
		return
	}
	sfx := ""
	if id != "" {
		sfx = "_" + id
	}
	e.in.SetVar("abi_result"+sfx, "")
	e.in.SetVar("abi_error"+sfx, "")
	out, err := abi.CallText(tfCtx{e}, path, strings.TrimSpace(argText))
	if err != nil {
		e.in.SetVar("abi_error"+sfx, err.Error())
		e.echo("% /abi " + path + ": " + err.Error())
		return
	}
	e.in.SetVar("abi_result"+sfx, out)
	if print {
		e.echo(out)
	}
	if macro != "" {
		e.in.Exec("/" + macro + " " + out)
	}
}
