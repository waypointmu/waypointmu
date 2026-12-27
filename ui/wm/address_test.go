// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestParseAddress(t *testing.T) {
	for in, want := range map[string]string{
		"shell:input.above":                           "shell:input.above",
		"client/shell:status.right":                   "client/shell:status.right",
		"window:textport":                             "window:textport",
		"window:console":                              "window:textport",
		"window:main#bottom":                          "window:textport#bottom",
		"window:pkg:c/waypointmu/waypoint-room/room":  "window:pkg:c/waypointmu/waypoint-room/room",
		"window:user/side#top":                        "window:user/side#top",
		"window:game/frame.side":                      "window:game/frame.side",
		"window:map":                                  "window:map",
		"world:My Game/window:textport":               "world:My Game/window:textport",
		"world[My Game].window[textport]":             "world:My Game/window:textport",
		"world[7].window[pkg:dev/a/b/c].region[feed]": "world:7/window:pkg:dev/a/b/c#feed",
		"window[console].region[bottom]":              "window:textport#bottom",
		"shell[status.left]":                          "shell:status.left",
		"client.shell[input.above]":                   "client/shell:input.above",
		"world[w].shell[header.right]":                "world:w/shell:header.right",
	} {
		a, err := ParseAddress(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got := a.String(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"":                    "empty",
		"textport":            "expected shell",
		"shell:Input":         "not a shell slot",
		"window:":             "missing",
		"window:a/B C":        "window key",
		"window:textport#":    "region",
		"window:textport#A":   "region",
		"world:w":             "followed by a target",
		"world[]":             "world name",
		"window[x].window[y]": "one window",
		"region[x]":           "expected",
		"world[a].window[b]x": "unexpected",
		"world[a]":            "no window",
		"window[x].world[a]":  "world[..] comes first",
	} {
		if _, err := ParseAddress(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}

func TestResolveWindowAndNames(t *testing.T) {
	m, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "s"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	for _, id := range []string{"textport", "main", "console"} {
		if _, err := m.OpenWindow("pkg:alpha", WindowSpec{ID: id}, nil); err == nil {
			t.Errorf("a package opened %q", id)
		}
	}
	if _, err := m.OpenWindow("ext:alpha", WindowSpec{ID: "main"}, nil); !errors.Is(err, ErrReservedName) {
		t.Errorf("an extension opened main: %v", err)
	}
	if _, err := m.OpenWindow("pkg:alpha", WindowSpec{ID: "room", Regions: []string{"feed"}}, nil); err != nil {
		t.Fatal(err)
	}
	refs := m.WindowRefs()
	if refs[0].Key != TextWindow {
		t.Fatalf("the text area is first and named textport: %+v", refs)
	}
	a, _ := ParseAddress("window:room#feed")
	ra, w, err := ResolveWindow(refs, a, "pkg:alpha")
	if err != nil || ra.Window != "pkg:alpha/room" || ra.String() != "window:pkg:alpha/room#feed" || w.Name != "room" {
		t.Fatalf("%+v %v", ra, err)
	}
	// stable: reopening the window by the same id gives the same key
	_, _ = m.OpenWindow("pkg:alpha", WindowSpec{ID: "room"}, nil)
	if got := m.WindowRefs(); got[1].Key != "pkg:alpha/room" {
		t.Fatalf("%+v", got)
	}
	for in, want := range map[string]string{
		"window:room#nope":        "no such region",
		"window:other":            "no such window",
		"window:pkg:beta/room":    "no such window",
		"window:textport#nowhere": "no such region",
	} {
		a, err := ParseAddress(in)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := ResolveWindow(refs, a, "pkg:alpha"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
	if _, _, err := ResolveWindow(refs, Address{Kind: KindWindow, Short: "room"}, "pkg:beta"); err == nil {
		t.Error("a bare id reached another package's window")
	}
}

func TestTargetsOfFronts(t *testing.T) {
	if c := TargetsOf("gui"); !c.Shell["input.above"].OK() || !c.Modes["over"].OK() || !c.Content["canvas"].OK() {
		t.Fatalf("%+v", c)
	}
	for _, f := range []string{"tui", "mobile", "head:phone"} {
		c := TargetsOf(f)
		if c.Shell["input.above"].Status != NotYet || c.Modes["over"].Status != Never {
			t.Errorf("%s: %+v", f, c)
		}
		if err := c.Shell["input.above"].Need("the slot"); !errors.Is(err, ErrNotAvailable) || !strings.Contains(err.Error(), "yet") {
			t.Errorf("%s: %v", f, err)
		}
	}
}
