package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
)

func TestGUISystemRCRunsFirstAndUserOverlays(t *testing.T) {
	home, sys, data := t.TempDir(), t.TempDir(), t.TempDir()
	os.Chmod(sys, 0o755)
	put := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, []byte(body), 0o644)
	}
	put(filepath.Join(sys, "common.rc"), "/set who=system\n/set order=s1\n")
	put(filepath.Join(sys, "gui.rc"), "/eval /set order=%{order}s2\n")
	put(filepath.Join(home, ".wpmurc"), "/set who=user\n/eval /set order=%{order}u1\n")
	put(filepath.Join(data, "gui.rc"), "/eval /set order=%{order}u2\n")
	put(filepath.Join(home, ".tfrc"), "/set from_tfrc=yes\n")

	e, err := New(Options{Emit: gui.EmitFunc(func(string, any) {}), Version: "test", Home: home, DataDir: data,
		SystemDir: sys, SystemOwner: os.Getuid()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	e.loadSystemRC()
	e.loadRC()
	if got := e.in.Var("order"); got != "s1s2u1u2" {
		t.Fatalf("order = %q", got)
	}
	if e.in.Var("who") != "user" {
		t.Fatal("the user overlays the system")
	}
	if e.in.Var("from_tfrc") != "" {
		t.Fatal("the client never reads TinyFugue's ~/.tfrc")
	}
}
