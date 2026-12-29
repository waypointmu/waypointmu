// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"context"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/media"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// The window as a display of an attached engine (ext.head wm and media): its panel moves and
// focus go to the engine as this window's own layout, the engine's panel list for this window
// arrives as model.panels, and a game sound arrives as a sound to play.
func TestWindowLayoutFocusAndSoundOverTheLink(t *testing.T) {
	r := newRig(t)
	r.e.addSession("live")
	r.e.line("live", "Welcome", proto.KindGame)
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "home", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	sq := cfg.Squatters()[0]
	id := Join(sq.ID, "live")
	eventually(t, "attached", func() bool { in, ok := w.session(id); return ok && in.Link == "attached" })

	// the engine knows this window as a GUI display that plays sound
	var hid head.ID
	eventually(t, "the display record", func() bool {
		ok := false
		_ = r.e.loop.Do(context.Background(), func() {
			for _, in := range r.e.hub.List() {
				if in.Display.Frontend == "gui" && in.Display.Sound {
					hid, ok = in.ID, true
				}
			}
		})
		return ok
	})

	if err := s.PanelPlace(id, "map", "dock", "left"); err != nil {
		t.Fatal(err)
	}
	if err := s.Activate(id, gui.Activation{Event: "focus", Window: "map"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "two window inputs", func() bool {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		n := 0
		for _, in := range r.e.inputs {
			if in.Kind == head.Window && in.Session == "live" && in.Head == hid {
				n++
			}
		}
		return n == 2
	})
	r.e.mu.Lock()
	var ops []head.WindowOp
	for _, in := range r.e.inputs {
		if in.Kind == head.Window {
			ops = append(ops, in.Data.(head.WindowOp))
		}
	}
	r.e.mu.Unlock()
	if ops[0] != (head.WindowOp{Kind: wm.OpPlace, Window: "map", Op: "dock", Arg: "left"}) || ops[1] != (head.WindowOp{Kind: wm.OpFocus, Window: "map"}) {
		t.Fatalf("window inputs %+v", ops)
	}

	// the engine's panel list for this window, and a sound
	_ = r.e.loop.Do(context.Background(), func() {
		r.e.hub.PostTo(hid, head.Message{Class: head.State, Session: "live", Key: "panels", Payload: remote.Panels{Session: "live", Focus: "map",
			Panels: []wm.PanelView{{Window: "map", Key: "user/map", Owner: "user", Title: "Map", Number: 2, State: "shown", Attention: "urgent"}}}})
		r.e.hub.Post(head.Message{Class: head.Cue, Session: "live", At: time.Now(), Payload: media.Cue{Session: "live", Op: media.OpPlay, Event: "red_alert"}})
	})
	eventually(t, "model.panels", func() bool {
		for _, d := range w.all("model.panels") {
			m := d.(map[string]any)
			if ps, ok := m["panels"].([]wm.PanelView); ok && m["session"] == id && len(ps) == 1 && ps[0].Attention == "urgent" {
				return true
			}
		}
		return false
	})
	eventually(t, "the sound", func() bool {
		for _, d := range w.all("sound") {
			if m := d.(map[string]any); m["session"] == id && m["sound"] == "red_alert" {
				return true
			}
		}
		return false
	})
}
