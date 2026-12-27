// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "testing"

func TestScreenCapCovers(t *testing.T) {
	for _, c := range []struct {
		have, want Capability
		ok         bool
	}{
		{UISlot, SlotCap("input.above"), true},
		{SlotCap("input.above"), SlotCap("input.above"), true},
		{SlotCap("input.above"), SlotCap("status.left"), false},
		{SlotCap("input.above"), UISlot, false},
		{UIBar, BarCap("input.above"), true},
		{UIOverlayOther, OverlayOtherCap("dev/a/b/c", "feed"), true},
		{OverlayOtherCap("dev/a/b/c", ""), OverlayOtherCap("dev/a/b/c", "feed"), true},
		{OverlayOtherCap("dev/a/b/c", "feed"), OverlayOtherCap("dev/a/b/c", ""), false},
		{OverlayOtherCap("dev/a/b/c", "feed"), OverlayOtherCap("dev/a/b/c", "top"), false},
		{OverlayOtherCap("dev/a/b/c", ""), OverlayOtherCap("dev/a/b/cd", ""), false},
		{UIOverlay, UIOverlayCover, false},
		{UISlot, UIOverlayOther, false},
	} {
		if got := Covers(c.have, c.want); got != c.ok {
			t.Errorf("Covers(%s, %s) = %v", c.have, c.want, got)
		}
	}
}

func TestOfficialExemptOnlyForSlots(t *testing.T) {
	m := NewManager(Options{})
	off := Principal{Kind: WorldPkg, ID: "c/waypointmu/x", World: "w", Official: true}
	for c, want := range map[Capability]Decision{
		UISlot: Allow, UIBar: Allow, SlotCap("status.left"): Allow, BarCap("input.above"): Allow,
		UIOverlayCover: Ask, UIOverlayOther: Ask, OverlayOtherCap("dev/a/b/c", ""): Ask, UIOverlay: Ask,
	} {
		if got := m.Check(off, c); got != want {
			t.Errorf("official %s: %v, want %v", c, got, want)
		}
	}
	third := Principal{Kind: WorldPkg, ID: "mu/typhon/x", World: "w"}
	if m.Check(third, UISlot) != Ask {
		t.Error("a third party is asked for ui:slot")
	}
}
