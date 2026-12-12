package paths

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDirForShortAndLong(t *testing.T) {
	e := envOf("linux", "/home/a", nil)
	if got := RunDirFor(e, "remote.sock"); got != "/home/a/.wpmu/run" {
		t.Errorf("short home: %s", got)
	}
	e2 := envOf("linux", "/home/"+strings.Repeat("x", 120), map[string]string{"XDG_RUNTIME_DIR": t.TempDir()})
	got := RunDirFor(e2, "remote.sock")
	if !strings.HasSuffix(got, string(filepath.Separator)+"wpmu") && !strings.Contains(got, "wpmu-") {
		t.Errorf("long home: %s", got)
	}
	if len(got) > 60 {
		t.Errorf("not short: %s", got)
	}
}
