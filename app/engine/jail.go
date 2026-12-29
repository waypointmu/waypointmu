// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// jail.go: what a program's own startup file (Options.SystemLoader) may take away. TF cannot remove
// a builtin, and a macro that shadows one can be /undef'd, so /wpmu_jail replaces the builtin itself:
// nothing typed or scripted brings it back.

import (
	"path"
	"strings"

	"github.com/waypointmu/gtfparser"
)

// installJail defines /wpmu_jail <command> [why], obeyed only while the system loader runs.
func (e *Engine) installJail() {
	e.in.RegisterCommand("wpmu_jail", func(_ *gtfparser.Interp, args string) gtfparser.Value {
		name, why, _ := strings.Cut(strings.TrimSpace(args), " ")
		name = strings.ToLower(strings.TrimPrefix(name, "/"))
		if !e.loadingSystem || name == "" || name == "wpmu_jail" {
			e.echo("% /wpmu_jail is for the program's own startup file.")
			return gtfparser.Int(0)
		}
		refusal := "% /" + name + " is not available on this device."
		if why = strings.TrimSpace(why); why != "" {
			refusal += " " + why
		}
		e.in.RegisterCommand(name, func(_ *gtfparser.Interp, _ string) gtfparser.Value {
			e.echo(refusal)
			return gtfparser.Int(0)
		})
		return gtfparser.Int(1)
	})
}

// installLogDir makes /log put a bare file name in Options.LogDir rather than the working folder.
func (e *Engine) installLogDir() {
	plain, ok := e.in.Command("log")
	if !ok {
		return
	}
	e.in.RegisterCommand("log", func(in *gtfparser.Interp, args string) gtfparser.Value {
		return plain(in, logArgs(args, e.o.LogDir))
	})
}

// logArgs is /log's argument with a bare file name (no folder, not on or off) put under dir.
func logArgs(args, dir string) string {
	rest := strings.TrimSpace(args)
	var opts []string
	for strings.HasPrefix(rest, "-") {
		o, r, _ := strings.Cut(rest, " ")
		opts, rest = append(opts, o), strings.TrimSpace(r)
		if o == "-" || o == "--" {
			break
		}
	}
	if rest == "" || strings.EqualFold(rest, "on") || strings.EqualFold(rest, "off") || strings.ContainsAny(rest, "/~%$") {
		return args
	}
	return strings.Join(append(opts, path.Join(dir, rest)), " ")
}
