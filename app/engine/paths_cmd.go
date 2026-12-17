// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
)

// PathsReport says where the client looks for startup files, its scripts and libraries, layer by
// layer (the administrator's, the distribution's, the user's), and which one is used: the same
// listing wpmu --paths prints (waypointmu/pkg Report).
func (e *Engine) PathsReport() string {
	env := e.rcEnv()
	env.Exe = exePathResolved()
	return pkg.Report(env, newLibs(e.data, e.o.Version), paths.GUI, e.o.Version, libNeeds)
}

func (e *Engine) cmdPaths(string) {
	for _, ln := range strings.Split(strings.TrimRight(e.PathsReport(), "\n"), "\n") {
		e.echo(ln)
	}
}

// cmdOverride is /override <library>/<file>: start your own copy of a library file, found before the
// installed one; with no argument, list yours.
func (e *Engine) cmdOverride(args string) {
	args = strings.TrimSpace(args)
	if args == "" || args == "-l" {
		if len(e.libShadows) == 0 {
			e.echo("% No overrides. /override tf-lib/<file> starts one (a copy of the installed file you then edit).")
		}
		for _, s := range e.libShadows {
			what := "replaces"
			if s.Shadows == "" {
				what = "adds"
			}
			flag := ""
			if s.Changed {
				flag = " (the library's file has changed since it was made for " + s.Base + ")"
			}
			e.echo(fmt.Sprintf("%% %s %s %s%s", s.Override, what, s.File, flag))
		}
		return
	}
	id, rel, ok := strings.Cut(args, "/")
	if !ok || id == "" || rel == "" {
		e.echo("% Usage: /override <library>/<file>   (for example /override tf-lib/bind.tf)")
		return
	}
	l := newLibs(e.data, e.o.Version)
	f, found := l.Find(needFor(id))
	if !found {
		e.echo("% override: the library " + id + " is not installed")
		return
	}
	dst, err := l.Override(id, rel, f)
	switch err {
	case nil:
		e.echo("% Copied " + filepath.Join(f.Dir, rel) + " to " + dst + ".")
		e.echo("% Edit it there; it is loaded instead of the installed file from the next start.")
	case pkg.ErrOverrideExist:
		e.echo("% " + dst + " is already your override.")
	case pkg.ErrNotInLibrary:
		e.echo("% override: " + id + " has no file " + rel)
	default:
		e.echo("% override: " + err.Error())
	}
}

func exePathResolved() string {
	return paths.System().Exe
}
