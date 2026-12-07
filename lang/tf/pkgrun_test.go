// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"os"
	"path/filepath"
	"testing"
)

// A package's TF definitions go when it is unloaded; the player's own stay.
func TestPackageRunnerUnload(t *testing.T) {
	in := newInterp(t)
	in.Exec("/def mine = /echo mine")
	f := filepath.Join(t.TempDir(), "p.tf")
	if err := os.WriteFile(f, []byte("/def theirs = /echo theirs\n/def -t\"hp *\" trig = /echo low\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	names := func() map[string]bool {
		out := map[string]bool{}
		for _, m := range in.Macros() {
			out[m.Name] = true
		}
		return out
	}
	r := PackageRunner(in)
	if err := r.LoadTF("pkg:me/tf", f); err != nil {
		t.Fatal(err)
	}
	if n := names(); !n["mine"] || !n["theirs"] || !n["trig"] {
		t.Fatalf("loaded: %v", n)
	}
	r.UnloadTF("pkg:me/tf")
	if n := names(); !n["mine"] || n["theirs"] || n["trig"] {
		t.Fatalf("unloaded: %v", n)
	}
	if err := r.LoadTF("pkg:me/tf", f+".missing"); err == nil {
		t.Fatal("a missing file loaded")
	}
}
