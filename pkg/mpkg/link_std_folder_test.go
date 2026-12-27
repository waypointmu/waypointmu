// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// "Link a folder" in the Package Manager window goes through LinkStdFolder: a folder with the standard's
// manifest is a developer's package (as /package link does it); any other folder is left to the Mudlet link.
func TestLinkStdFolder(t *testing.T) {
	m, _, _, _ := stdSetup(t)

	plain := t.TempDir()
	if err := os.WriteFile(filepath.Join(plain, "config.lua"), []byte("mpackage = 'x'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	if m.LinkStdFolder("W", plain, func(string, error) { called = true }) {
		t.Fatal("a Mudlet folder (no mudpackage.json) was taken as a standard package")
	}
	if called {
		t.Fatal("done was called for a folder it did not handle")
	}

	dev := t.TempDir()
	if err := os.WriteFile(filepath.Join(dev, "mudpackage.json"), []byte(`{"format":1,"id":"c/waypointmu/editor","kind":"extension","version":"0.0.1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	finished := make(chan struct{}, 1)
	if !m.LinkStdFolder("W", dev, func(_ string, e error) { err = e; finished <- struct{}{} }) {
		t.Fatal("a folder with mudpackage.json was not handled")
	}
	<-finished
	// developer mode is off in this test: the standard says no, and the message says how to turn it on
	if err == nil || !strings.Contains(err.Error(), "developer mode") {
		t.Fatalf("expected a refusal that names developer mode, got %v", err)
	}
}
