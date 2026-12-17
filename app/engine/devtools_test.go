// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/devtools"
)

// The Developer Tools: the telnet tap records a real connection while a view is attached, the
// Console evaluates Lua and TF in the world, and TF hooks reach the event log.
func TestDevToolsTapEvalEvents(t *testing.T) {
	e, r := newEngine(t)
	var mu sync.Mutex
	var msgs []devtools.Msg
	detach := e.DevTools().Attach(func(m devtools.Msg) { mu.Lock(); msgs = append(msgs, m); mu.Unlock() })
	defer detach()
	g := newFakeGame(t)
	info, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })
	has := func(f func(devtools.Msg) bool) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range msgs {
			if f(m) {
				return true
			}
		}
		return false
	}
	eventually(t, r, "the greeting in the Network ring", func() bool {
		return has(func(m devtools.Msg) bool {
			return m.Net != nil && m.Net.Dir == "in" && strings.Contains(m.Net.Text, "The hull is breached.")
		})
	})
	eventually(t, r, "the CONNECT hook in the event log", func() bool {
		return has(func(m devtools.Msg) bool {
			return m.Event != nil && m.Event.Name == "CONNECT" && m.Event.Source == "tf"
		})
	})
	res := e.DevTools().Eval("lua", info.ID, "{a = 1, b = {2, 3}}")
	if res.Error != nil || len(res.Values) != 1 || res.Values[0].Type != "table" || len(res.Values[0].Children) != 2 {
		t.Fatalf("lua: %+v", res)
	}
	if res := e.DevTools().Eval("tf", info.ID, "=6*7"); res.Error != nil || res.Values[0].Text != "42" {
		t.Fatalf("tf: %+v", res)
	}
	if res := e.DevTools().Eval("lua", info.ID, "error('boom')"); res.Error == nil || !strings.Contains(res.Error.Message, "boom") {
		t.Fatalf("lua error: %+v", res)
	}
}
