// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The engine's library, carried by the program, is what loads, on a desktop and a phone. A tf-lib
// and a cairn-tf left from before are never used, so nothing of theirs stands over it.
func TestOldLibrariesAreNotLoaded(t *testing.T) {
	old := t.TempDir()
	for file, text := range map[string]string{
		"tf-lib/stdlib.tf":            "/set from_tflib=yes\n",
		"cairn-tf/stdlib.wpmu.tf":     "",
		"cairn-tf/stdlib.wpmu-gui.tf": "/set from_cairntf=yes\n",
	} {
		p := filepath.Join(old, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TFLIBDIR", filepath.Join(old, "tf-lib"))
	t.Setenv("WPMU_SCRIPTLIBS", old)
	for _, variant := range []string{"mobile", ""} {
		home := t.TempDir()
		data := filepath.Join(home, ".wpmu")
		r := &recorder{}
		e, err := New(Options{Emit: r, Version: "test", Variant: variant, Home: home, DataDir: data, NoRC: true})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		eventually(t, r, "boot-done", func() bool { return len(r.named("boot-done")) == 1 })
		var tflib, cairn, libdir, std, needs string
		_ = e.Do(func() {
			tflib, cairn, needs = e.in.Var("from_tflib"), e.in.Var("from_cairntf"), needIDs(e.needs())
			libdir, std = e.in.Var("TFLIBDIR"), e.in.Var("tf_stdlib_id")
		})
		if tflib != "" || cairn != "" || needs != "cairn-gtf mudlet-lua help" {
			t.Errorf("%q: tf-lib %q, cairn-tf %q, needs %q", variant, tflib, cairn, needs)
		}
		if _, err := os.Stat(filepath.Join(data, "shipped", "gtflib", "stdlib.tf")); err != nil || libdir == "" || !strings.HasPrefix(std, "gtflib") {
			t.Errorf("%q: the engine's library is not in use: %%TFLIBDIR %q, id %q, %v", variant, libdir, std, err)
		}
		e.Close()
	}
}
