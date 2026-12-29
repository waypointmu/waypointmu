// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"slices"
	"testing"
)

func TestCommandSuggest(t *testing.T) {
	e, _ := newEngine(t)
	_ = e.Do(func() { e.in.Exec("/def echothis = /echo this") })
	got := e.CommandSuggest("/ech")
	if len(got) < 2 || got[0] != "/echo" || !slices.Contains(got, "/echothis") {
		t.Fatalf("suggestions: %v", got)
	}
	if n := len(e.CommandSuggest("/")); n != mostSuggestions {
		t.Fatalf("a bare slash: %d", n)
	}
	for _, text := range []string{"ech", "/echo hello", "", "/no-such-thing"} {
		if got := e.CommandSuggest(text); len(got) != 0 {
			t.Fatalf("%q: %v", text, got)
		}
	}
}
