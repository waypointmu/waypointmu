// SPDX-License-Identifier: GPL-3.0-or-later

package certpin

import (
	"path/filepath"
	"testing"
)

func TestRenamePin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pins.json")
	s, _ := Open(path)
	if err := s.Set("Old", Pin{Fingerprint: "AA:BB"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("old", "New"); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(path)
	if _, ok := s2.Get("new"); !ok {
		t.Fatal("pin did not move")
	}
	if _, ok := s2.Get("old"); ok {
		t.Fatal("old name kept the pin")
	}
}
