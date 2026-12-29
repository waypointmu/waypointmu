// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
)

// With "Verbose startup" saved on, the start names each file it loads and says how it ended; off, it says neither.
func TestVerboseStartup(t *testing.T) {
	for _, on := range []bool{false, true} {
		data, user, tree := t.TempDir(), t.TempDir(), t.TempDir()
		t.Setenv("HOME", user)
		t.Setenv("WPMU_HOME", data)
		t.Setenv("WPMU_SHIPPED", "")
		t.Chdir(user)
		cfg, err := config.Open(data)
		if err != nil {
			t.Fatal(err)
		}
		st := cfg.Settings()
		st.VerboseStartup = on
		if err := cfg.SaveSettings(st); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(tree, "etc", "wpmu"), 0o700); err != nil {
			t.Fatal(err)
		}
		loader := "/def -i -E\"wpmu_verbose_start\" -hLOAD ~wpmu_verbose = /echo %% Loading %{*}\n"
		if err := os.WriteFile(filepath.Join(tree, "etc", "wpmu", "mobile.rc"), []byte(loader), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(user, "mine.tf"), []byte("/echo mine-ran\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(user, ".mobile.wpmurc"), []byte("/load -q ~/mine.tf\n/echo rc-done\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := &heard{}
		b, err := StartWith(Options{DataDir: data, UserDir: user, SystemTree: tree, Version: "1.0.0", Platform: "ios", Device: "phone"},
			&keychain{m: map[string]string{}}, h)
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, "the player's file", func() bool { return h.has("lines", "rc-done") })
		if on {
			eventually(t, "the closing line", func() bool { return h.has("lines", "Start-up finished") })
		}
		for _, want := range []string{"mobile.rc", ".mobile.wpmurc", "mine.tf", "Start-up finished"} {
			if h.has("lines", want) != on {
				h.mu.Lock()
				t.Errorf("verbose %v: %q %v", on, want, h.events)
				h.mu.Unlock()
			}
		}
		b.Close()
	}
}
