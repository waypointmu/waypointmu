// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/app/engine"
)

// A phone's start says when it is over and what went wrong in it; a safe start runs none of the
// player's startup files.
func TestBootStatusAndSafeMode(t *testing.T) {
	for _, safe := range []bool{false, true} {
		data, user := t.TempDir(), t.TempDir()
		t.Setenv("HOME", user)
		t.Setenv("WPMU_HOME", data)
		t.Chdir(user)
		if err := os.WriteFile(filepath.Join(user, ".wpmurc"), []byte("/echo rc-ran\n/no_such_command\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := &heard{}
		b, err := StartWith(Options{DataDir: data, UserDir: user, Version: "1.0.0", Platform: "ios", Device: "phone", SafeMode: safe},
			&keychain{m: map[string]string{}}, h)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		eventually(t, "boot-ready", func() bool { return h.has("boot-ready", `"done":true`) })
		var st engine.BootStatus
		if err := json.Unmarshal(call(t, b, "bootStatus", nil), &st); err != nil {
			t.Fatal(err)
		}
		if !st.Done || st.SafeMode != safe {
			t.Errorf("safe %v: %+v", safe, st)
		}
		if safe {
			if st.Mode != "safe" || st.Problems != 0 || h.has("lines", "rc-ran") {
				t.Errorf("a safe start ran the startup file: %+v", st)
			}
		} else {
			if st.Mode != "normal" || st.Problems == 0 {
				t.Errorf("the failing command was not counted: %+v", st)
			}
			eventually(t, "the startup file's output", func() bool { return h.has("lines", "rc-ran") })
		}
	}
}
