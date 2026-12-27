// SPDX-License-Identifier: GPL-3.0-or-later

package keys

import (
	"errors"
	"strings"
	"testing"
)

// loop runs posted actions at once, standing in for the engine loop.
func loop(fn func()) { fn() }

func TestCanonical(t *testing.T) {
	cases := map[string]string{
		"Ctrl+Shift+F5":        "Ctrl+Shift+F5",
		"control+shift+f5":     "Ctrl+Shift+F5",
		"Shift+Ctrl+f5":        "Ctrl+Shift+F5",
		"Cmd+A":                "Meta+a",
		"Option+Command+Enter": "Alt+Meta+Enter",
		"Alt+PageDown":         "Alt+PageDown",
		"x":                    "x",
		"Ctrl+Shift+A":         "Ctrl+Shift+a",
	}
	for in, want := range cases {
		got, err := Canonical(in)
		if err != nil || got != want {
			t.Errorf("Canonical(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "Ctrl+", "Hyper+a", "Ctrl+Shift", "F25", "Ctrl+ab", "+a", "f05"} {
		if _, err := Canonical(bad); err == nil {
			t.Errorf("Canonical(%q) accepted a bad chord", bad)
		}
	}
}

func TestBindingFiresOnceAndStopsWhenDisabled(t *testing.T) {
	r := NewRegistry(loop)
	fired := 0
	id, err := r.Bind("pkg", "Ctrl+Shift+F5", func() { fired++ })
	if err != nil {
		t.Fatal(err)
	}
	if !r.Dispatch("control+shift+f5") {
		t.Fatal("a bound chord was not taken")
	}
	if fired != 1 {
		t.Fatalf("fired %d times on one press, want 1", fired)
	}
	if err := r.Enable("pkg", id, false); err != nil {
		t.Fatal(err)
	}
	if r.Dispatch("Ctrl+Shift+F5") {
		t.Fatal("a disabled binding took the key")
	}
	if fired != 1 {
		t.Fatalf("a disabled binding fired (%d)", fired)
	}
	if err := r.Enable("pkg", id, true); err != nil {
		t.Fatal(err)
	}
	if !r.Dispatch("Ctrl+Shift+F5") || fired != 2 {
		t.Fatalf("re-enabled binding: fired %d", fired)
	}
}

func TestUnbindRemovesAndChecksOwner(t *testing.T) {
	r := NewRegistry(loop)
	fired := 0
	id, _ := r.Bind("pkg", "F5", func() { fired++ })
	if err := r.Unbind("other", id); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("another package unbound it: %v", err)
	}
	if err := r.Unbind("pkg", id); err != nil {
		t.Fatal(err)
	}
	if r.Dispatch("F5") || fired != 0 {
		t.Fatal("an unbound chord still fired")
	}
	if err := r.Unbind("pkg", id); !errors.Is(err, ErrNoSuchBinding) {
		t.Fatalf("second unbind: %v", err)
	}
	if err := r.Enable("pkg", id, true); !errors.Is(err, ErrNoSuchBinding) {
		t.Fatalf("enable after unbind: %v", err)
	}
}

func TestMostRecentEnabledBindingWins(t *testing.T) {
	r := NewRegistry(loop)
	var got string
	a, _ := r.Bind("a", "F1", func() { got = "a" })
	_, _ = r.Bind("b", "F1", func() { got = "b" })
	if !r.Dispatch("F1") || got != "b" {
		t.Fatalf("got %q, want the later binding", got)
	}
	_ = r.Enable("a", a, true)
	r.RemoveOwner("b")
	if !r.Dispatch("F1") || got != "a" {
		t.Fatalf("after the later owner left: got %q", got)
	}
}

func TestDispatchPostsToLoopAndUnknownKeysPass(t *testing.T) {
	var posted []func()
	r := NewRegistry(func(f func()) { posted = append(posted, f) })
	fired := 0
	_, _ = r.Bind("p", "Ctrl+k", func() { fired++ })
	if !r.Dispatch("Ctrl+K") {
		t.Fatal("not taken")
	}
	if fired != 0 || len(posted) != 1 {
		t.Fatalf("the action ran inside Dispatch (fired %d, posted %d)", fired, len(posted))
	}
	posted[0]()
	if fired != 1 {
		t.Fatal("posted action did not run")
	}
	if r.Dispatch("Ctrl+j") || r.Dispatch("not a chord") {
		t.Fatal("an unbound or bad chord was taken")
	}
}

func TestRemoveOwnerAndLimit(t *testing.T) {
	r := NewRegistry(loop)
	for i := 0; i < MaxBindings; i++ {
		if _, err := r.Bind("p", "F1", func() {}); err != nil {
			t.Fatalf("binding %d: %v", i, err)
		}
	}
	if _, err := r.Bind("p", "F2", func() {}); !errors.Is(err, ErrTooMany) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := r.Bind("q", "F2", func() {}); err != nil {
		t.Fatalf("another owner was limited too: %v", err)
	}
	r.RemoveOwner("p")
	if n := len(r.Owned("p")); n != 0 {
		t.Fatalf("%d bindings survived RemoveOwner", n)
	}
	_, _ = r.Bind("lua\x00w\x00x", "F3", func() {})
	r.RemoveIf(func(o string) bool { return strings.HasSuffix(o, "\x00x") })
	if n := len(r.Owned("lua\x00w\x00x")); n != 0 {
		t.Fatalf("RemoveIf kept %d matching bindings", n)
	}
	if n := len(r.Owned("q")); n != 1 {
		t.Fatalf("RemoveOwner dropped another owner's binding (%d left)", n)
	}
	if !strings.Contains(ErrTooMany.Error(), "256") {
		t.Fatal("the limit is not in the message")
	}
}

// A key that types a character is not bindable by itself.
func TestTypingKeysAreNotBindable(t *testing.T) {
	r := NewRegistry(func(f func()) { f() })
	for _, chord := range []string{"a", "Shift+a", "7", "Space", "Shift+Space"} {
		if _, err := r.Bind("x", chord, func() {}); err == nil {
			t.Error("bound", chord)
		}
	}
	for _, chord := range []string{"Ctrl+a", "Alt+7", "F5", "Up"} {
		if _, err := r.Bind("x", chord, func() {}); err != nil {
			t.Error(chord, err)
		}
	}
}
