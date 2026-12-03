// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain doubles as the crashing child of TestRealCrashIsImported.
func TestMain(m *testing.M) {
	if dir := os.Getenv("DIAGLOG_CRASH_CHILD"); dir != "" {
		l := Open(Config{Dir: dir, Front: "tui", Level: Normal})
		if err := l.CatchCrashes(); err != nil {
			os.Exit(3)
		}
		go func() { panic("child crash with connect bob sekrit77") }()
		select {}
	}
	os.Exit(m.Run())
}

func TestRealCrashIsImported(t *testing.T) {
	dir := Dir(t.TempDir())
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "DIAGLOG_CRASH_CHILD="+dir)
	if err := cmd.Run(); err == nil {
		t.Fatal("the child did not crash")
	}
	crashes, _ := filepath.Glob(filepath.Join(dir, "tui-*.crash"))
	if len(crashes) != 1 {
		t.Fatalf("crash files %v", crashes)
	}
	l, _ := newLog(t, func(c *Config) { c.Dir = dir })
	if n := l.ImportCrashes(); n != 1 {
		t.Fatalf("imported %d", n)
	}
	s := read(t, l.Path())
	if !strings.Contains(s, "CRASH crash   an earlier run (#") || !strings.Contains(s, "crashed: panic: child crash with connect bob "+Hidden) ||
		!strings.Contains(s, "    goroutine ") || strings.Contains(s, "sekrit77") {
		t.Fatalf("log:\n%s", s)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.crash")); len(left) != 0 {
		t.Fatalf("crash files left: %v", left)
	}
}

func TestOwnCrashFileStaysAndCleanExitRemovesIt(t *testing.T) {
	l, _ := newLog(t, nil)
	if err := l.CatchCrashes(); err != nil {
		t.Fatal(err)
	}
	if n := l.ImportCrashes(); n != 0 {
		t.Fatalf("imported its own file: %d", n)
	}
	own := l.crashFile()
	if _, err := os.Stat(own); err != nil {
		t.Fatal(err)
	}
	l.ReleaseCrashes()
	if _, err := os.Stat(own); err == nil {
		t.Fatal("empty crash file kept after a clean exit")
	}
}
