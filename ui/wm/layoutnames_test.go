// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

func layoutWM(t *testing.T) *WM {
	t.Helper()
	m, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "s"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
	return m
}

func TestNamedLayoutRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	m := layoutWM(t)
	m.Profile("gui").DockTo("pkg:a/map", "left", Depth{})
	if err := SaveNamedLayout(m, path, "w", "one", "gui", "gui", now); err != nil {
		t.Fatal(err)
	}
	m.Profile("gui").DockTo("pkg:a/map", "top", Depth{})
	if err := SaveNamedLayout(m, path, "w", "two", "gui", "gui", now); err != nil {
		t.Fatal(err)
	}
	if got := LayoutNames(path); strings.Join(got, ",") != "one,two" {
		t.Fatalf("names %v", got)
	}
	if err := LoadNamedLayout(m, path, "w", "one", "gui", "gui", now); err != nil {
		t.Fatal(err)
	}
	if m.Profile("gui").Edges["left"] == nil || m.Profile("gui").Edges["top"] != nil {
		t.Fatalf("one not applied: %+v", m.Profile("gui").Edges)
	}
	if def := LoadProfile(path, DefaultProfile, "gui"); def.Edges["left"] == nil {
		t.Fatal("the loaded layout is not the world's automatic one")
	}
	// other front untouched, nothing saved for a missing one
	if err := LoadNamedLayout(m, path, "w", "one", "gui", "tui", now); err == nil {
		t.Fatal("a layout without a list for this front loaded")
	}
	if err := LoadNamedLayout(m, path, "w", "none", "gui", "gui", now); err == nil {
		t.Fatal("a missing layout loaded")
	}
	if err := DeleteProfile(path, "w", "one"); err != nil {
		t.Fatal(err)
	}
	if got := LayoutNames(path); strings.Join(got, ",") != "two" {
		t.Fatalf("names %v", got)
	}
}

func TestNamedLayoutLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Now()
	for i := 0; i < MaxLayouts; i++ {
		if err := SaveNamedLayout(nil, path, "w", "n"+string(rune('A'+i%26))+string(rune('a'+i/26)), "", "gui", now); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveNamedLayout(nil, path, "w", "one-more", "", "gui", now); err == nil {
		t.Fatal("more than the limit")
	}
	if err := SaveNamedLayout(nil, path, "w", "nAa", "", "gui", now); err != nil {
		t.Fatalf("replacing at the limit: %v", err)
	}
	for _, bad := range []string{"", "default", "a/b", `a\b`, "a..b", " x", "x\n", strings.Repeat("x", 65)} {
		if CheckLayoutName(bad) == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
}

// A front's widget arrangement rides in its profile: a named layout saves and loads it.
func TestNamedLayoutKeepsWidgets(t *testing.T) {
	path := LayoutPath(t.TempDir(), "w")
	now := time.Now()
	mine := &Profile{Widgets: json.RawMessage(`{"v":1,"mode":"free"}`)}
	if err := SaveProfile(path, "w", DefaultProfile, "gui", mine, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := SaveNamedLayout(nil, path, "w", "combat", "", "gui", now); err != nil {
		t.Fatal(err)
	}
	if err := SaveProfile(path, "w", DefaultProfile, "gui", &Profile{Widgets: json.RawMessage(`{"v":1}`)}, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := LoadNamedLayout(nil, path, "w", "combat", "", "gui", now); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(LoadProfile(path, DefaultProfile, "gui").Clone().Widgets, &got); err != nil || got["mode"] != "free" {
		t.Fatalf("widgets after load: %v %v", got, err)
	}
}
