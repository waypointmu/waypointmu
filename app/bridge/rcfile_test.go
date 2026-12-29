package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhoneStartupFileIsItsOwn(t *testing.T) {
	d := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("HOME", d)
	t.Setenv("WPMU_HOME", d)
	t.Chdir(t.TempDir())
	user := filepath.Join(d, "user")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, ".wpmurc"), []byte("; mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := StartWith(Options{DataDir: filepath.Join(d, "system"), UserDir: user, Version: "1.0.0"},
		&keychain{m: map[string]string{}}, &heard{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	call(t, b, "library", map[string]any{})
	got, err := os.ReadFile(filepath.Join(user, ".mobile.wpmurc"))
	if err != nil || !strings.Contains(string(got), "; mine") {
		t.Fatalf("the earlier file did not come along: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(user, ".wpmurc")); err == nil {
		t.Fatal("the shared startup file was made again")
	}
}
