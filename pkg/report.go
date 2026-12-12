// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/paths"
)

// Report says where everything is looked for and what was found, layer by layer: the one listing
// both clients show (wpmu --paths, the client's Help menu), so a person can see which file won
// and why. front is paths.TUI or paths.GUI; version is the running program's.
func Report(e paths.Env, l *Libs, front, version string, needs []Need) string {
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }

	w("data folder     %s", paths.DataDirFor(e))
	w("")
	w("startup files, in the order they run (later ones change what earlier ones set):")
	for _, rc := range paths.RCFilesFor(e, front) {
		w("  %-6s %s", rc.Layer, rc.Name)
		for _, p := range rc.Paths {
			state := "absent"
			if e.Exists(p) {
				state = "present"
				if rc.System() {
					if err := paths.SafeSystemFile(p); err != nil {
						state = "SKIPPED: " + err.Error()
					}
				}
				if !rc.All && state == "present" {
					state = "present (the first that exists is the one that runs)"
				}
			}
			w("           %-60s %s", p, state)
		}
	}
	w("")
	w("the program's own scripts (one copy, matching version %s):", version)
	won, all := e.ProgramLib(version)
	for _, c := range all {
		mark := "  "
		if won != nil && c.Dir == won.Dir {
			mark = "* "
		}
		note := c.Why
		if c.Valid && c.Why == "" {
			note = "ok"
		}
		w("  %s%-8s %-58s %s (%s)", mark, c.Layer, c.Dir, note, c.Candidate.Why)
	}
	if won == nil {
		w("  none found: the program runs without its own scripts")
	}
	w("")
	w("packages (the newest version that fits wins; * is in use):")
	homes := []string{}
	for _, h := range e.PkgHomes() {
		homes = append(homes, fmt.Sprintf("%s %s", h.Layer, paths.PkgsDir(h.Dir)))
	}
	for _, h := range homes {
		w("  looked in  %s", h)
	}
	for _, n := range needs {
		use, ok := l.Find(n)
		vers := l.Versions(n.ID)
		if len(vers) == 0 {
			w("  %-10s %s: not installed", n.ID, n.Range)
			continue
		}
		for _, v := range vers {
			mark := "  "
			if ok && v.Dir == use.Dir {
				mark = "* "
			}
			w("  %s%-10s %-8s %-7s %s", mark, n.ID, v.Version, v.Layer, v.Dir)
		}
		if len(vers) > 1 && ok {
			var others []string
			for _, v := range vers {
				if v.Dir != use.Dir {
					others = append(others, fmt.Sprintf("%s (%s)", v.Version, v.Layer))
				}
			}
			w("    %s %s (%s) is in use; also installed: %s", n.ID, use.Version, use.Layer, strings.Join(others, ", "))
		}
		if ok {
			for _, s := range l.Shadowed(n.ID, use) {
				what := "replaces"
				if s.Shadows == "" {
					what = "adds"
				}
				flag := ""
				if s.Changed {
					flag = "  (the library's file changed since it was made for " + s.Base + ")"
				}
				w("    override %-6s %s %s %s%s", s.Layer, s.Override, what, s.File, flag)
			}
		}
	}
	return b.String()
}
