// SPDX-License-Identifier: GPL-3.0-or-later

package defaultworlds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeedOnce(t *testing.T) {
	dir := t.TempDir()
	did, err := Seed(dir, "")
	if err != nil || !did {
		t.Fatalf("first: %v %v", did, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "worlds.tf"))
	if s := string(b); !strings.Contains(s, "Typhon_Accords") || !strings.Contains(s, "startrekkin.net") || !strings.Contains(s, "1701") {
		t.Fatalf("worlds.tf: %s", s)
	}
	// the user deletes it: it does not come back
	os.Remove(filepath.Join(dir, "worlds.tf"))
	if did, err := Seed(dir, ""); err != nil || did {
		t.Fatalf("second: %v %v", did, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "worlds.tf")); err == nil {
		t.Fatal("a deleted default world came back")
	}
}

func TestSeedLeavesAUsersListAlone(t *testing.T) {
	dir := t.TempDir()
	own := ";;; mine\n/test addworld(\"Mine\", \"\", \"example.org\", 4000)\n"
	os.WriteFile(filepath.Join(dir, "worlds.tf"), []byte(own), 0o600)
	if did, err := Seed(dir, ""); err != nil || did {
		t.Fatalf("seed over a list: %v %v", did, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "worlds.tf")); string(b) != own {
		t.Fatalf("the user's list changed: %s", b)
	}
	// and it never comes back later either
	os.Remove(filepath.Join(dir, "worlds.tf"))
	if did, _ := Seed(dir, ""); did {
		t.Fatal("seeded after the user had a list")
	}
}

func TestSeedSkipsATinyWorldUser(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(home, "tiny.world"), []byte("/test addworld(\"Old\", \"\", \"example.org\", 4000)\n"), 0o600)
	if did, err := Seed(dir, home); err != nil || did {
		t.Fatalf("seeded over a ~/tiny.world: %v %v", did, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "worlds.tf")); err == nil {
		t.Fatal("worlds.tf was made, which would take tiny.world's place")
	}
}
