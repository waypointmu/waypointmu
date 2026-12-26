// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
)

// A release the player declined is not asked for again from the same game, but a newer version of it is.
func TestDeclinedGameReleaseIsRememberedPerVersion(t *testing.T) {
	ix := &worldIndex{}
	v1 := gmcpkg.Offer{ID: "mu/typhon/core", Version: "0.1.4"}
	rememberStdDeclines(ix, "localhost:24401", []gmcpkg.Offer{v1})
	if !stdDeclined(ix, "localhost:24401", v1) {
		t.Fatal("a declined release is not remembered")
	}
	if stdDeclined(ix, "localhost:24401", gmcpkg.Offer{ID: "mu/typhon/core", Version: "0.1.5"}) {
		t.Fatal("a newer version of a declined release is treated as declined")
	}
	if stdDeclined(ix, "other.example:1791", v1) {
		t.Fatal("a decline from one game counts for another")
	}
	rememberStdDeclines(ix, "localhost:24401", []gmcpkg.Offer{v1})
	if len(ix.Declined) != 1 {
		t.Fatalf("a decline is recorded twice: %v", ix.Declined)
	}
}

// The game re-offers older versions of what the player has; only a strictly newer offer is an update.
func TestOlderOfferIsNotAnUpdate(t *testing.T) {
	if gmcpkg.Newer("0.1.4", "0.1.5") {
		t.Fatal("0.1.4 counted as newer than 0.1.5")
	}
	if !gmcpkg.Newer("0.1.5", "0.1.4") {
		t.Fatal("0.1.5 not newer than 0.1.4")
	}
}
