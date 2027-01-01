// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package gtflib

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The copy carried is the gtflib of the engine this module is built with.
func TestCopyMatchesEngine(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/waypointmu/gtfparser2/v2").Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || dir == "" {
		t.Skip("the engine's source folder is not known:", err)
	}
	theirs, _ := filepath.Glob(filepath.Join(dir, "gtflib", "*.tf"))
	ours, _ := fs.Glob(Files(), "*.tf")
	if len(theirs) == 0 || len(theirs) != len(ours) {
		t.Fatalf("%d files carried, the engine has %d: run update.sh", len(ours), len(theirs))
	}
	for _, p := range theirs {
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := fs.ReadFile(Files(), filepath.Base(p)); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s differs from the engine's: run update.sh", filepath.Base(p))
		}
	}
}

func TestInstall(t *testing.T) {
	data := t.TempDir()
	dir, err := Install(data)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(dir, "local.tf")
	std := filepath.Join(dir, Entry)
	want, err := os.ReadFile(std)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("; mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(std, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(data); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(std); !bytes.Equal(got, want) {
		t.Error("a changed library file was not restored")
	}
	if _, err := os.Stat(local); err != nil {
		t.Error("local.tf was removed")
	}
}
