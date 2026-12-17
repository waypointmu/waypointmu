// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func TestParseFrac(t *testing.T) {
	r, ok := parseFrac("0.9, -0.2, 0.4, 0.5")
	if !ok || r != (wm.Rect{X: 0.6, Y: 0, W: 0.4, H: 0.5}) {
		t.Fatalf("got %+v %v", r, ok)
	}
	if r, ok := parseFrac("0,0,0,2"); !ok || r.W != 0.05 || r.H != 1 {
		t.Fatalf("clamped %+v", r)
	}
	for _, bad := range []string{"", "1,2,3", "a,b,c,d"} {
		if _, ok := parseFrac(bad); ok {
			t.Fatalf("%q parsed", bad)
		}
	}
}

func TestPlacePolicy(t *testing.T) {
	e := &Engine{}
	if p := e.placePolicy("w", "pkg:x"); p != wm.PolicyAllow {
		t.Fatalf("default %q", p)
	}
	e.mud.uiPlace = "deny"
	e.mud.worldModes = map[string]WorldModes{"w": {UIPlace: "ask", UIPlaceAllow: []string{"pkg:ok"}}}
	if p := e.placePolicy("w", "pkg:x"); p != wm.PolicyAsk {
		t.Fatalf("world's own %q", p)
	}
	if p := e.placePolicy("w", "pkg:ok"); p != wm.PolicyAllow {
		t.Fatalf("always for this package %q", p)
	}
	if p := e.placePolicy("other", "pkg:x"); p != wm.PolicyDeny {
		t.Fatalf("global %q", p)
	}
}

func TestHintSettingsInStateJSON(t *testing.T) {
	dir := t.TempDir()
	e := &Engine{data: dir}
	if hs := e.HintSettings(); hs.Mode != "auto" || len(hs.Categories) != 0 {
		t.Fatalf("defaults %+v", hs)
	}
	if err := e.SetHintSettings(HintSettings{Mode: "off", Categories: map[string]bool{"emoji": false}}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetHintSettings(HintSettings{Mode: "loud"}); err == nil {
		t.Fatal("a bad mode was taken")
	}
	hs := e.HintSettings()
	if hs.Mode != "off" || hs.Categories["emoji"] {
		t.Fatalf("read back %+v", hs)
	}
	if v := ledger.Open(dir).String(ledger.GUI, "hints", "mode"); v != "off" {
		t.Fatalf("state.json gui.hints.mode = %q", v)
	}
	if ledger.Open(dir).String(ledger.TUI, "hints", "mode") != "" {
		t.Fatal("wrote wpmu's section")
	}
	// no data folder: nothing written, defaults read
	if err := (&Engine{}).SetHintSettings(HintSettings{Mode: "on"}); err != nil {
		t.Fatal(err)
	}
}

// The window's widget arrangement is part of the world's GUI profile.
func TestWidgetLayoutInProfile(t *testing.T) {
	dir := t.TempDir()
	path := wm.LayoutPath(dir, "w")
	p := wm.LoadProfile(path, wm.DefaultProfile, "gui")
	p.Widgets = []byte(`{"v":1,"input":"full"}`)
	if err := wm.SaveProfile(path, "w", wm.DefaultProfile, "gui", p, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(wm.LoadProfile(path, wm.DefaultProfile, "gui").Widgets, &got); err != nil || got["input"] != "full" {
		t.Fatalf("widgets: %v %v", got, err)
	}
}
