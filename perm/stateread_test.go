// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "testing"

// state:read is a client-level, official-only capability with path targets, as ui:slot has slots.
func TestStateReadIsClientLevelOfficialOnlyWithTargets(t *testing.T) {
	for _, c := range []Capability{StateRead, StateReadCap("worlds"), StateReadCap("worlds/trek/widgets")} {
		if c.Reach() != ReachClient || !OfficialOnly(c) || !CrossWorld(c) || !IsStateRead(c) {
			t.Errorf("%s: reach %v", c, c.Reach())
		}
	}
	if StateReadCap("") != StateRead || StateReadCap("/worlds/") != "state:read:worlds" || IsStateRead("state:readx") {
		t.Fatal("constructors")
	}
	for _, tc := range []struct {
		granted, want Capability
		covers        bool
	}{
		{StateRead, StateReadCap("worlds"), true},
		{StateReadCap("worlds"), StateReadCap("worlds/trek/widgets"), true},
		{StateReadCap("worlds"), StateReadCap("worlds"), true},
		{StateReadCap("worlds"), StateReadCap("permissions"), false},
		{StateReadCap("worlds"), StateReadCap("worldsx"), false},
		{StateReadCap("worlds/trek"), StateReadCap("worlds"), false},
		{StateReadCap("worlds"), StateRead, false},
	} {
		if got := Covers(tc.granted, tc.want); got != tc.covers {
			t.Errorf("Covers(%s, %s) = %v", tc.granted, tc.want, got)
		}
	}
	m := NewManager(Options{Asker: askerFunc(func(Question, func(Answer)) { t.Fatal("asked") })})
	ours := Principal{Kind: Extension, ID: "c/waypointmu/inspector", Hash: "ed25519:k", Official: true}
	theirs := Principal{Kind: Extension, ID: "dev/someone/ext", Hash: "ed25519:j"}
	world := Principal{Kind: WorldPkg, ID: "dev/someone/pkg", World: "w"}
	m.SetManifest(ours, []Capability{StateReadCap("worlds")})
	m.SetManifest(theirs, []Capability{StateRead})
	if m.Check(ours, StateReadCap("worlds/trek")) != Allow || m.Check(ours, StateReadCap("permissions")) == Allow {
		t.Fatal("an official extension holds what its manifest declares, below the path")
	}
	if m.Check(theirs, StateRead) != Deny || m.Check(world, StateRead) != Deny {
		t.Fatal("a user-installed extension or a world package read the state")
	}
	if err := CheckManifest(WorldPkg, []Capability{StateReadCap("worlds")}); err == nil {
		t.Fatal("a world package declared state:read")
	}
	if m.Check(Principal{Kind: User}, StateRead) != Allow {
		t.Fatal("the player's own console holds everything")
	}
}
