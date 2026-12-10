// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"testing"
)

// Pins are written to the data folder and read back by a new process: a pin survives a restart.
func TestOriginPinsPersist(t *testing.T) {
	dir := t.TempDir()
	p, err := openOriginPins(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Pin("game.example:1791") != "" {
		t.Fatal("a new folder has a pin")
	}
	if err := p.SetPin("game.example:1791", "ed25519:key-a"); err != nil {
		t.Fatal(err)
	}
	again, err := openOriginPins(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Pin("game.example:1791") != "ed25519:key-a" {
		t.Fatalf("the pin did not survive: %q", again.Pin("game.example:1791"))
	}
	if again.Pin("other.example:1791") != "" {
		t.Fatal("a pin leaked to another address")
	}
}

// A damaged pins file is an error, not silently empty: a pin must never be lost quietly.
func TestOriginPinsDamagedFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir+"/origin-pins.json", "{not json"); err != nil {
		t.Fatal(err)
	}
	if _, err := openOriginPins(dir); err == nil {
		t.Fatal("a damaged pins file was read as empty")
	}
}

func writeFileForTest(path, s string) error { return os.WriteFile(path, []byte(s), 0o600) }
