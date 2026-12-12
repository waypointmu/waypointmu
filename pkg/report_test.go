package pkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/paths"
)

func TestReportShowsLayersWinnersAndOverrides(t *testing.T) {
	home, share := t.TempDir(), t.TempDir()
	e := paths.Env{GOOS: "linux", Home: home, Getenv: func(string) string { return "" }}
	l := &Libs{Home: filepath.Join(home, ".wpmu"), Layers: []paths.Place{{Layer: paths.LayerSystem, Dir: share}}}
	writeLib(t, share, "tf-lib", "5.0.8")
	writeLib(t, l.Home, "tf-lib", "5.0.9")
	put(t, filepath.Join(l.Home, "pkgs", "tf-lib", "5.0.9", "bind.tf"), "x")
	put(t, filepath.Join(l.Home, "lib", "tf-lib", "bind.tf"), "mine")
	os.MkdirAll(filepath.Join(home, ".wpmu"), 0o755)

	out := Report(e, l, paths.TUI, "0.3.0", []Need{{ID: "tf-lib", Range: "^5.0.8"}, {ID: "help", Range: ">=0.2.2"}})
	for _, want := range []string{
		"/etc/wpmu/common.rc", "/etc/wpmu/tui.rc", ".wpmu/common.rc", // the overlay, in order
		"* tf-lib     5.0.9",             // the newest is in use
		"also installed: 5.0.8 (system)", // and the other is shown
		"override user",                  // the shadow
		"help       >=0.2.2: not installed",
		"none found: the program runs without its own scripts",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "/etc/wpmu/common.rc") > strings.Index(out, ".wpmu/common.rc") {
		t.Error("the system file must be listed before the user's")
	}
}
