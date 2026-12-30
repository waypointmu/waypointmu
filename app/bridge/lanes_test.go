// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"os"
	"path/filepath"
	"testing"
)

// The program's startup file makes lane rules on the system lane: the player's file cannot lift them,
// declare lanes after the seal, or take over what the program protected, and it still runs.
func TestSystemLoaderLanes(t *testing.T) {
	data, user, tree := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("WPMU_HOME", data)
	t.Setenv("WPMU_SHIPPED", "")
	t.Chdir(user)
	if err := os.MkdirAll(filepath.Join(tree, "etc", "wpmu"), 0o700); err != nil {
		t.Fatal(err)
	}
	loader := "/def -i kept = /echo kept\n/protect -l lock kept\n/deny user process client.control\n/lane -seal\n"
	rc := "/sh true\n/test tfopen(\"id\", \"p\")\n/allow user process\n/lane -r90 me\n/undef kept\n/kept\n/echo rc-done\n"
	if err := os.WriteFile(filepath.Join(tree, "etc", "wpmu", "mobile.rc"), []byte(loader), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, ".mobile.wpmurc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &heard{}
	b, err := StartWith(Options{DataDir: data, UserDir: user, SystemTree: tree, Version: "1.0.0", Platform: "ios", Device: "phone"},
		&keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	eventually(t, "the player's file to finish", func() bool { return h.has("lines", "rc-done") })
	for _, want := range []string{`needs the \"process\" permission`, "may not allow", "declarations are sealed", "is protected by system", `"kept"`} {
		if !h.has("lines", want) {
			h.mu.Lock()
			t.Errorf("no %q in %v", want, h.events)
			h.mu.Unlock()
		}
	}
}
