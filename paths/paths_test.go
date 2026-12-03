// SPDX-License-Identifier: GPL-3.0-or-later

package paths

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func envOf(goos, home string, vars map[string]string) Env {
	return Env{GOOS: goos, Home: home, Getenv: func(k string) string { return vars[k] }}
}

func TestDataDir(t *testing.T) {
	cases := []struct {
		e    Env
		want string
	}{
		{envOf("darwin", "/Users/a", nil), filepath.Join("/Users/a", ".wpmu")},
		{envOf("linux", "/home/a", nil), filepath.Join("/home/a", ".wpmu")},
		{envOf("windows", `C:\Users\a`, map[string]string{"APPDATA": `C:\Users\a\AppData\Roaming`}), `C:\Users\a\AppData\Roaming\WaypointMU`},
		{envOf("windows", `C:\Users\a`, nil), `C:\Users\a\AppData\Roaming\WaypointMU`},
		{envOf("linux", "/home/a", map[string]string{"WPMU_HOME": "/tmp/w"}), "/tmp/w"},
		{envOf("windows", `C:\Users\a`, map[string]string{"WPMU_HOME": `D:\wpmu`, "APPDATA": `C:\x`}), `D:\wpmu`},
	}
	for _, c := range cases {
		if got := DataDirFor(c.e); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.e.GOOS, c.e.Home, got, c.want)
		}
	}
}

func paths(rcs []RC) [][]string {
	var out [][]string
	for _, r := range rcs {
		out = append(out, r.Paths)
	}
	return out
}

func TestRCFiles(t *testing.T) {
	unix := envOf("linux", "/home/a", nil)
	if got, want := paths(RCFilesFor(unix, TUI)), [][]string{{"/home/a/.tfrc", "/home/a/tfrc"}, {"/home/a/.wpmurc"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("unix tui %v", got)
	}
	if got, want := paths(RCFilesFor(unix, GUI)), [][]string{{"/home/a/.wpmurc"}, {"/home/a/.wpmu/clientrc"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("unix gui %v", got)
	}
	win := envOf("windows", `C:\Users\a`, map[string]string{"APPDATA": `C:\Users\a\AppData\Roaming`, "USERPROFILE": `C:\Users\a`})
	if got, want := paths(RCFilesFor(win, TUI)), [][]string{{`C:\Users\a\.tfrc`, `C:\Users\a\tfrc`}, {`C:\Users\a\AppData\Roaming\WaypointMU\wpmurc.tf`}}; !reflect.DeepEqual(got, want) {
		t.Errorf("windows tui %v", got)
	}
	gui := RCFilesFor(win, GUI)
	if got, want := paths(gui), [][]string{{`C:\Users\a\AppData\Roaming\WaypointMU\wpmurc.tf`}, {`C:\Users\a\AppData\Roaming\WaypointMU\clientrc.tf`}}; !reflect.DeepEqual(got, want) {
		t.Errorf("windows gui %v", got)
	}
	if gui[0].Starter != "shared" || gui[1].Starter != "client" || RCFilesFor(win, TUI)[0].Starter != "" {
		t.Errorf("starters %+v", gui)
	}
	// the GUI never reads TinyFugue's own file
	for _, e := range []Env{unix, win} {
		for _, r := range RCFilesFor(e, GUI) {
			for _, p := range r.Paths {
				if strings.Contains(p, "tfrc") && !strings.Contains(p, "wpmurc") {
					t.Errorf("gui reads %s", p)
				}
			}
		}
	}
}

// The starters are comments only (a new file changes nothing) and carry the examples.
func TestStarters(t *testing.T) {
	for _, k := range []string{"shared", "client"} {
		s := Starter(k)
		for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
			if !strings.HasPrefix(l, ";") {
				t.Errorf("%s: not a comment: %q", k, l)
			}
		}
		for _, want := range []string{`wpmu_front =~ "gui"`, `wpmu_front =~ "tui"`, "/echo", "/load", "/addworld"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s starter lacks %s", k, want)
			}
		}
	}
}
