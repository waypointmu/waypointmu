// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// A game's packages are installed into its world alone: the library, /package -l and the commands
// that name no world's record must still find them, by their short names.
func TestGamePackagesListedAndSwitched(t *testing.T) {
	b := newSignedBench(t, time.Time{})
	core := b.release("core", "1.0.0", "")
	look := b.release("look", "1.0.0", `,"requires":[{"id":"mu/typhon/core","version":"^1.0"}]`)
	b.offer(signedOrigin, false, core, look)

	found := map[string]LibraryItem{}
	for _, it := range b.m.LibraryItems() {
		found[it.ID] = it
	}
	for _, id := range []string{"mu/typhon/core", "mu/typhon/look"} {
		it, ok := found[id]
		if !ok {
			t.Fatalf("%s is not listed: %v", id, found)
		}
		v := it.Newest()
		if it.Trust != TrustGame || !slices.Equal(it.ActiveIn, []string{"W"}) || it.State != LibActive || v.Version != "1.0.0" || !slices.Equal(v.OriginWorlds, []string{"W"}) {
			t.Errorf("%s: trust %q active %v state %q origin %v", id, it.Trust, it.ActiveIn, it.State, v.OriginWorlds)
		}
	}

	c := b.m.Commands()
	say := func(args string) string {
		b.lines = nil
		c.Package("W", args)
		return strings.Join(b.lines, "\n")
	}
	has := func(args string, want ...string) {
		t.Helper()
		got := say(args)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("/package %s lacks %q:\n%s", args, w, got)
			}
		}
	}
	has("-l", " look ", " core ", "game")
	if got := say("-l"); strings.Contains(got, "mu/typhon/") {
		t.Errorf("whole ids in the list:\n%s", got)
	}
	has("", " look ", " core ")
	has("info look", "mu/typhon/look", "1.0.0")
	has("-d look", "switched off in W")
	has("-e look", "active")
	has("suspend look", "suspended")
	has("resume look", "resumed")
	has("pin look", "pinned to 1.0.0")
}

func TestShortNames(t *testing.T) {
	got := ShortNames([]string{"mu/a/core", "mu/b/Core", "c/x/help", "plain"})
	want := map[string]string{"mu/a/core": "mu/a/core", "mu/b/Core": "mu/b/Core", "c/x/help": "help", "plain": "plain"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
}

func TestAmbiguousShortName(t *testing.T) {
	b := newSignedBench(t, time.Time{})
	b.offer(signedOrigin, false, b.release("vitals", "1.0.0", ""))
	b.repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	b.a.yes = true
	c := b.m.Commands()
	c.Package("W", "install c/waypointmu/vitals")
	b.lines = nil
	c.Package("W", "-d vitals")
	got := strings.Join(b.lines, "\n")
	for _, w := range []string{"more than one", "c/waypointmu/vitals", "mu/typhon/vitals"} {
		if !strings.Contains(got, w) {
			t.Fatalf("lacks %q:\n%s", w, got)
		}
	}
	for _, r := range b.m.stdList("W") {
		if !r.Enabled {
			t.Errorf("%s was switched off", r.Name)
		}
	}
	if n := len(b.m.stdList("W")); n != 2 {
		t.Errorf("%d packages", n)
	}
}

func TestFitTable(t *testing.T) {
	cols := []column{{min: 8}, {drop: 2}, {drop: 1, min: 6}}
	rows := [][]string{
		{"layout-core", "1.2.3", "client-wide (not somewhere.example,4201)"},
		{"help", "0.1.0", "-"},
	}
	for _, w := range []int{120, 80, 40, 28, 20, 12, 5} {
		for _, line := range fitTable(w, "%   ", cols, rows) {
			if n := utf8.RuneCountInString(line); n > w {
				t.Errorf("width %d: %d characters: %q", w, n, line)
			}
		}
	}
	if got := fitTable(120, "%   ", cols, rows)[0]; got != "%   layout-core 1.2.3 client-wide (not somewhere.example,4201)" {
		t.Errorf("wide: %q", got)
	}
	if got := fitTable(40, "%   ", cols, rows)[0]; !strings.HasPrefix(got, "%   layout-core 1.2.3 client-wide") || !strings.HasSuffix(got, "…") {
		t.Errorf("shortened: %q", got)
	}
}
