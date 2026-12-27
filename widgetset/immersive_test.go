// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import "testing"

func TestImmersiveChoiceIsKeptPerWorld(t *testing.T) {
	s, _, _ := newSet(t)
	if err := s.mutate(func(f *file) error {
		f.Widgets = append(f.Widgets, Def{ID: "talk", Package: "ns/talk"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if s.SetImmersive("alpha", "talk", "sideways") == nil {
		t.Fatal("a bad choice was taken")
	}
	if err := s.SetImmersive("alpha", "talk", ImmersiveFloat); err != nil {
		t.Fatal(err)
	}
	if !s.ImmersivePackage("alpha", "ns/talk") || s.ImmersivePackage("beta", "ns/talk") {
		t.Fatal("the choice is the world's own")
	}
	if err := s.SetImmersive("alpha", "talk", ""); err != nil || s.ImmersivePackage("alpha", "ns/talk") {
		t.Fatal("not taken back", err)
	}
}
