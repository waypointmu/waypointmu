package perm

import "testing"

// A publisher is a package id's first two parts: the kind alone names nobody.
func TestPublisherIsKindAndOwner(t *testing.T) {
	for id, want := range map[string]string{
		"dev/alice/tool":    "dev/alice",
		"dev/bob/tool":      "dev/bob",
		"c/waypointmu/chat": "c/waypointmu",
		"mu/typhon/hud":     "mu/typhon",
	} {
		if got := Namespace(id); got != want {
			t.Errorf("Namespace(%q) = %q, want %q", id, got, want)
		}
	}
}
