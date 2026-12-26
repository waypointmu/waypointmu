package wm

import (
	"errors"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestAPackageWindowNeverCoversTheText(t *testing.T) {
	m, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "w", KeepTextClear: true})
	if err != nil {
		t.Fatal(err)
	}
	const pkg = ui.Owner("pkg:a/b")
	for _, s := range []Surface{Float, Overlay} {
		w, err := m.OpenWindow(pkg, WindowSpec{ID: "p-" + string(s), Surface: s, At: &Point{X: "0px", Y: "0px"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if w.Spec.Surface != Dock || w.Spec.Dock != "left" {
			t.Errorf("%s opened as %s %s", s, w.Spec.Surface, w.Spec.Dock)
		}
		if err := m.Op(pkg, w.Spec.ID, "float", nil); !errors.Is(err, ErrCoversText) {
			t.Errorf("float op: %v", err)
		}
		if err := m.Op(pkg, w.Spec.ID, "surface", Overlay); !errors.Is(err, ErrCoversText) {
			t.Errorf("surface op: %v", err)
		}
	}
	for _, role := range []string{RoleMenu, RolePopup} {
		w, err := m.OpenWindow(pkg, WindowSpec{ID: role, Surface: Float, Role: role}, nil)
		if err != nil || w.Spec.Surface != Float {
			t.Errorf("%s: %v %v", role, w, err)
		}
	}
	if w, err := m.OpenWindow(UserScripts, WindowSpec{ID: "mine", Surface: Float}, nil); err != nil || w.Spec.Surface != Float {
		t.Errorf("the player's own: %v %v", w, err)
	}
}

func TestWhatThePlayerJustOpenedMayFloat(t *testing.T) {
	m, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "w", KeepTextClear: true, PlayerGestures: true})
	if err != nil {
		t.Fatal(err)
	}
	const pkg = ui.Owner("pkg:a/b")
	if w, err := m.OpenWindow(pkg, WindowSpec{ID: "by-itself", Surface: Float}, nil); err != nil || w.Spec.Surface != Dock {
		t.Errorf("by itself: %v %v", w, err)
	}
	m.PlayerActed()
	if w, err := m.OpenWindow(pkg, WindowSpec{ID: "clicked", Surface: Float, Chrome: "none"}, nil); err != nil || w.Spec.Surface != Float {
		t.Errorf("after a click: %v %v", w, err)
	}
}
