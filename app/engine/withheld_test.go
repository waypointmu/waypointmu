// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// A phone never fetches or loads TinyFugue's library (GPL), whatever asks: a copy on the device is
// not loaded, and it is not offered or installed by name. A desktop does both.
func TestPhoneDoesNotTakeTFLib(t *testing.T) {
	tf := t.TempDir()
	if err := os.WriteFile(filepath.Join(tf, "stdlib.tf"), []byte("/set from_tflib=yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TFLIBDIR", tf)
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	for _, variant := range []string{"mobile", ""} {
		home := t.TempDir()
		r := &recorder{}
		e, err := New(Options{Emit: r, Version: "test", Variant: variant, Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
		var loaded, needs string
		_ = e.Do(func() { loaded, needs = e.in.Var("from_tflib"), needIDs(e.needs()) })
		if variant == "" {
			if loaded != "yes" {
				t.Errorf("desktop: tf-lib was not loaded")
			}
			e.Close()
			continue
		}
		if loaded != "" || needs != "cairn-tf mudlet-lua help" {
			t.Errorf("phone: loaded %q, needs %q", loaded, needs)
		}
		for _, cmd := range []string{"/lib install tf-lib", "/lib update tf-lib"} {
			_ = e.Do(func() { e.in.Exec(cmd) })
		}
		eventually(t, r, "the refusal", func() bool { return r.has("not a library this client uses: tf-lib") })
		if _, err := os.Stat(filepath.Join(home, ".wpmu", "pkgs", "tf-lib")); !os.IsNotExist(err) {
			t.Errorf("phone: something of tf-lib was put there (%v)", err)
		}
		e.Close()
	}
}
