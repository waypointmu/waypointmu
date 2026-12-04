// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/media"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// headsWithDisplays waits until n remote heads have sent their display records, and returns their
// ids by front end.
func headsWithDisplays(t *testing.T, r *rig, n int) map[display.Frontend]head.ID {
	t.Helper()
	out := map[display.Frontend]head.ID{}
	eventually(t, "display records", func() bool {
		got := map[display.Frontend]head.ID{}
		r.e.on(func() {
			for _, in := range r.e.hub.List() {
				if in.Display.Frontend != "" {
					got[in.Display.Frontend] = in.ID
				}
			}
		})
		out = got
		return len(got) == n
	})
	return out
}

func cues(rec *recorder) []media.Cue {
	var out []media.Cue
	for _, m := range rec.all() {
		if c, ok := m.Payload.(media.Cue); ok {
			out = append(out, c)
		}
	}
	return out
}

// Test (6): a sound cue reaches the display that plays sound and no other.
func TestMediaCueOnlyToSoundHeads(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	guiRec, tuiRec := &recorder{}, &recorder{}
	gcaps := display.GUICaps(160, 50, false)
	tcaps := display.Caps{Frontend: display.TUI, Cols: 80, Rows: 24, Depth: display.Depth256, UTF8: true}
	lg := r.link(t, guiRec, "operator", func(c *LinkConfig) { c.Display = &gcaps })
	lt := r.link(t, tuiRec, "operator", func(c *LinkConfig) { c.Display = &tcaps })
	for _, l := range []*Link{lg, lt} {
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
	}
	headsWithDisplays(t, r, 2)
	r.e.on(func() {
		r.e.hub.Post(head.Message{Class: head.Cue, Session: "w", At: time.Now(),
			Payload: media.Cue{Session: "w", Op: media.OpPlay, Event: "hull_hit", Volume: 0.5}})
	})
	eventually(t, "the GUI's cue", func() bool { return len(cues(guiRec)) == 1 })
	c := cues(guiRec)[0]
	if c.Event != "hull_hit" || c.Op != media.OpPlay || c.Session != "w" || c.Volume != 0.5 || c.At.IsZero() {
		t.Fatalf("cue %+v", c)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(cues(tuiRec)); n != 0 {
		t.Fatalf("the terminal (no sound) got %d cues", n)
	}
	// the terminal turns sound on: from now on it gets them too
	tcaps.Sound = true
	lt.Input(head.Input{Kind: head.Caps, Caps: &tcaps})
	eventually(t, "the terminal's new record", func() bool {
		ok := false
		r.e.on(func() {
			for _, in := range r.e.hub.List() {
				ok = ok || in.Display.Frontend == display.TUI && in.Display.Sound
			}
		})
		return ok
	})
	r.e.on(func() {
		r.e.hub.Post(head.Message{Class: head.Cue, Session: "w", At: time.Now(), Payload: media.Cue{Session: "w", Op: media.OpStop, Event: "hull_hit"}})
	})
	eventually(t, "both get the stop", func() bool { return len(cues(tuiRec)) == 1 && len(cues(guiRec)) == 2 })
}

// The wm feature: a display's moves, focus and /winnav steps reach the engine as its own window
// input; the engine's panel list for that head reaches it; a viewer arranges its own display but
// cannot accept a package's panels.
func TestWindowManagementOverTheLink(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	rec := &recorder{}
	gcaps := display.GUICaps(160, 50, false)
	l := r.link(t, rec, "viewer", func(c *LinkConfig) { c.Display = &gcaps })
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	id := headsWithDisplays(t, r, 1)[display.GUI]
	l.Input(head.Input{Session: "w", Kind: head.Window, Data: head.WindowOp{Kind: wm.OpPlace, Window: "map", Op: "dock", Arg: "left"}})
	l.Input(head.Input{Session: "w", Kind: head.Window, Data: head.WindowOp{Kind: wm.OpFocus, Window: "map"}})
	l.Input(head.Input{Session: "w", Kind: head.Window, Data: head.WindowOp{Kind: wm.OpNav, Op: "goto", Arg: "2"}})
	l.Input(head.Input{Session: "w", Kind: head.Window, Data: head.WindowOp{Kind: wm.OpPlace, Window: "pkg:fs", Op: "accept"}}) // refused: viewer
	eventually(t, "three window inputs", func() bool { return len(r.e.inputsCopy()) >= 3 })
	time.Sleep(50 * time.Millisecond)
	var ops []head.WindowOp
	for _, in := range r.e.inputsCopy() {
		if in.Kind != head.Window {
			continue
		}
		if in.Head != id || in.Session != "w" {
			t.Fatalf("window input from %s for %q", in.Head, in.Session)
		}
		ops = append(ops, in.Data.(head.WindowOp))
	}
	want := []head.WindowOp{{Kind: "place", Window: "map", Op: "dock", Arg: "left"}, {Kind: "focus", Window: "map"}, {Kind: "nav", Op: "goto", Arg: "2"}}
	if len(ops) != len(want) {
		t.Fatalf("window inputs %+v", ops)
	}
	for i := range want {
		if ops[i] != want[i] {
			t.Fatalf("input %d: %+v, want %+v", i, ops[i], want[i])
		}
	}
	// the engine's panel list for this head reaches it
	r.e.on(func() {
		r.e.hub.PostTo(id, head.Message{Class: head.State, Session: "w", Key: "panels", Payload: Panels{Session: "w", Focus: "map",
			Panels: []wm.PanelView{{Window: "map", Key: "pkg:fs/map", Owner: "pkg:fs", Title: "Map", Number: 2, State: "shown", Attention: "request"}}}})
	})
	eventually(t, "the panel list", func() bool {
		for _, m := range rec.all() {
			if p, ok := m.Payload.(Panels); ok && p.Focus == "map" && len(p.Panels) == 1 && p.Panels[0].Attention == "request" && p.Panels[0].Number == 2 {
				return true
			}
		}
		return false
	})
}
