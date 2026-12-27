// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// fakeRecords are the saved worlds of an app.
type fakeRecords struct {
	mu  sync.Mutex
	ext map[string]map[string]any
}

func (f *fakeRecords) WorldRefs() []js.WorldRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []js.WorldRef
	for n := range f.ext {
		out = append(out, js.WorldRef{Name: n, ID: "id-" + n})
	}
	return out
}
func (f *fakeRecords) WorldExt(w, k string) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ext[w][k], nil
}
func (f *fakeRecords) SetWorldExt(w, k string, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ext[w][k] = v
	return nil
}

// The demo global extension (testdata/hooks-demo) uses the hooks through the real engine: a world
// field in the dialog's list, world.connected, wpmu.ui.arrangement and a Quick access item; the
// saved field value decides which arrangement it sets when the world connects.
func TestWorldArrangementAndQuickHooksThroughTheEngine(t *testing.T) {
	_, port := startLoginGame(t)
	s := newScreenEngine(t, true)
	rec := &fakeRecords{ext: map[string]map[string]any{"mush": {}, "other": {"c/waypointmu/hooks-demo.choice": "night"}}}
	s.e.SetWorldRecords(rec)
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	s.link("mush", "testdata/hooks-demo")
	s.e.PlayerSend("mush", "/package -g -e c/waypointmu/hooks-demo")
	answerAll := func() {
		for _, q := range s.e.PendingPermissions() {
			_ = s.e.AnswerPermission(q.ID, "once")
		}
	}
	eventually(t, s.r, "the field", func() bool { answerAll(); return len(s.e.WorldFields()) == 1 })
	f := s.e.WorldFields()[0]
	if f.Key != "c/waypointmu/hooks-demo.choice" || f.Type != "select" || len(f.Options) < 1 {
		t.Fatalf("field %+v", f)
	}
	var mu sync.Mutex
	var heard []string
	_ = s.e.Do(func() {
		s.e.sc.bus.Subscribe("", "arrangement.changed", func(a ...any) {
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, a[0].(map[string]any)["world"].(string))
		})
	})
	if _, err := s.e.Connect(WorldSpec{Name: "other", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "arranged on connect", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(heard, ",") == "other"
	})
	if p := wm.LoadProfile(s.e.layoutsPath("other"), wm.DefaultProfile, "gui"); p.Edges["left"] == nil {
		t.Fatalf("not applied: %+v", p)
	}
	eventually(t, s.r, "the window is told to read the arrangement again", func() bool { return len(s.r.named("widget-layout")) > 0 })
	id := 0
	for _, e := range s.e.MenuModel().App {
		for _, c := range e.Children {
			if c.Command != nil && c.Command.Name == "Apply night" {
				id = c.Command.ID
			}
		}
	}
	if id == 0 {
		t.Fatalf("no menu item: %+v\n%s", s.e.MenuModel().App, s.r.dump())
	}
	var clicked []string
	_ = s.e.Do(func() {
		s.e.sc.bus.Subscribe("", "demo.clicked", func(a ...any) { clicked = append(clicked, a[0].(string)) })
	})
	if err := s.e.RunMenuItem("", id); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "the item's callback", func() bool {
		var n int
		_ = s.e.Do(func() { n = len(clicked) })
		return n == 1
	})
}
