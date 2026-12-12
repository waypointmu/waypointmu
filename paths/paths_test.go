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
	tui := paths(RCFilesFor(unix, TUI))
	wantTUI := [][]string{
		{"/etc/wpmu/common.rc", "/etc/wpmurc"},
		{"/etc/wpmu/tui.rc"},
		{"/home/a/.tfrc", "/home/a/tfrc", "./.tfrc", "./tfrc"},
		{"/home/a/.wpmurc", "/home/a/.wpmu/common.rc"},
		{"/home/a/.wpmu/tui.rc"},
	}
	if !reflect.DeepEqual(tui, wantTUI) {
		t.Errorf("unix tui\n got %v\nwant %v", tui, wantTUI)
	}
	gui := paths(RCFilesFor(unix, GUI))
	wantGUI := [][]string{
		{"/etc/wpmu/common.rc", "/etc/wpmurc"},
		{"/etc/wpmu/gui.rc"},
		{"/home/a/.wpmurc", "/home/a/.wpmu/common.rc"},
		{"/home/a/.wpmu/gui.rc", "/home/a/.wpmu/clientrc"},
	}
	if !reflect.DeepEqual(gui, wantGUI) {
		t.Errorf("unix gui\n got %v\nwant %v", gui, wantGUI)
	}
	win := envOf("windows", `C:\Users\a`, map[string]string{"APPDATA": `C:\Users\a\AppData\Roaming`, "USERPROFILE": `C:\Users\a`, "ProgramData": `C:\ProgramData`})
	wantWin := [][]string{
		{`C:\ProgramData\WaypointMU\common.tf`},
		{`C:\ProgramData\WaypointMU\tui.tf`},
		{`C:\Users\a\.tfrc`, `C:\Users\a\tfrc`, "./.tfrc", "./tfrc"},
		{`C:\Users\a\AppData\Roaming\WaypointMU\wpmurc.tf`, `C:\Users\a\AppData\Roaming\WaypointMU\common.tf`},
		{`C:\Users\a\AppData\Roaming\WaypointMU\tui.tf`},
	}
	if got := paths(RCFilesFor(win, TUI)); !reflect.DeepEqual(got, wantWin) {
		t.Errorf("windows tui\n got %v\nwant %v", got, wantWin)
	}
	g := RCFilesFor(win, GUI)
	if g[len(g)-1].Paths[0] != `C:\Users\a\AppData\Roaming\WaypointMU\gui.tf` || g[len(g)-1].Paths[1] != `C:\Users\a\AppData\Roaming\WaypointMU\clientrc.tf` {
		t.Errorf("windows gui %v", paths(g))
	}
	// the user's shared file and the client's own get a starter; nothing else does
	starters := map[string]string{}
	for _, r := range RCFilesFor(unix, GUI) {
		if r.Starter != "" {
			starters[r.Name] = r.Starter
		}
	}
	if !reflect.DeepEqual(starters, map[string]string{"common": "shared", "gui": "client"}) {
		t.Errorf("starters %v", starters)
	}
	// system slots are the administrator's and run before any user file
	for _, e := range []Env{unix, win} {
		for _, front := range []string{TUI, GUI} {
			rcs := RCFilesFor(e, front)
			if !rcs[0].System() || !rcs[1].System() || rcs[2].System() {
				t.Errorf("%s %s: system slots must come first: %+v", e.GOOS, front, rcs)
			}
		}
	}
	// the GUI never reads TinyFugue's own file
	for _, e := range []Env{unix, win} {
		for _, r := range RCFilesFor(e, GUI) {
			if r.Name == "tfrc" {
				t.Errorf("gui reads tfrc")
			}
		}
	}
	// with no home folder only the system files and ./.tfrc remain
	none := paths(RCFilesFor(envOf("linux", "", nil), TUI))
	if got := none[2]; !reflect.DeepEqual(got, []string{"./.tfrc", "./tfrc"}) {
		t.Errorf("no home: %v", got)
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
