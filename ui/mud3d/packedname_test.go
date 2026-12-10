// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"errors"
	"testing"

	"github.com/waypointmu/gmcpkg/m3b"
)

// A package source names <name>.mud3de; installed, the packer has put <name>.m3b in its place.
func TestAssetFindsAPackedModelByItsSourceName(t *testing.T) {
	packed, err := m3b.Write(m3b.Input{Recipe: []byte(testShip), Alt: "a ship", NoMesh: true})
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore()
	h := s.NewHolder("w")
	h.Files(func(name string) ([]byte, error) {
		if name == "models/ship.m3b" {
			return packed, nil
		}
		return nil, errors.New("no file")
	})
	a, err := s.asset("w", "models/ship.mud3de")
	if err != nil || a.name != "ship" {
		t.Fatalf("%v", err)
	}
	if _, err := s.asset("w", "models/other.mud3de"); err == nil {
		t.Fatal("found a model that is not there")
	}
}
