// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
	"time"
)

// tfvarEvents is the (name, value) pairs of the "tfvar" events the window has been sent.
func tfvarEvents(r *recorder) [][2]string {
	var out [][2]string
	for _, d := range r.named("tfvar") {
		m := d.(map[string]any)
		out = append(out, [2]string{m["name"].(string), m["value"].(string)})
	}
	return out
}

// A change of a variable the window follows is sent to it; the engine's own starting values are
// not changes, and a variable the window does not follow is not sent.
func TestTFVarEventsReachTheWindow(t *testing.T) {
	e, r := newEngine(t)
	time.Sleep(200 * time.Millisecond)
	if got := tfvarEvents(r); len(got) != 0 {
		t.Fatalf("nothing was changed yet, but the window was sent %v", got)
	}
	for _, cmd := range []string{"/set more=on", "/set wrap=off", "/set wrapsize=70", "/set borg=off", "/set wrap=on"} {
		e.Head().SendLine("", cmd)
		time.Sleep(150 * time.Millisecond)
	}
	want := [][2]string{{"more", "on"}, {"wrap", "off"}, {"wrapsize", "70"}, {"wrap", "on"}}
	var got [][2]string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if got = tfvarEvents(r); len(got) >= len(want) {
			break
		}
	}
	if len(got) != len(want) {
		t.Fatalf("tfvar events %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tfvar events %v, want %v", got, want)
		}
	}
	_ = e
}

// A window that attaches later is given the values that were changed before it did.
func TestTFVarSnapshotForALateWindow(t *testing.T) {
	e, _ := newEngine(t)
	e.Head().SendLine("", "/set more=on")
	var msgs int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_ = e.Do(func() { msgs = len(e.tfvarMessages()) })
		if msgs > 0 {
			break
		}
	}
	if msgs != 1 {
		t.Fatalf("the snapshot holds %d tfvar values, want the one that was set", msgs)
	}
}

// A key bound after the window started is announced, once, and the set is pulled for a late window.
func TestTFKeysEventAfterALateBind(t *testing.T) {
	e, r := newEngine(t)
	time.Sleep(500 * time.Millisecond)
	before := len(r.named("tfkeys"))
	e.Head().SendLine("", "/def -b'^[[15~' f5key = /echo hello")
	var got []any
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		if got = r.named("tfkeys"); len(got) > before {
			break
		}
	}
	if len(got) <= before {
		t.Fatalf("no tfkeys event after /def -b (events: %v)", got)
	}
	last := got[len(got)-1].(map[string]any)["seqs"].([]any)
	found := false
	for _, s := range last {
		if s == "\x1b[15~" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the new binding is not in %q", last)
	}
	if k := e.KeyBindings(); len(k) == 0 {
		t.Fatal("KeyBindings (the pull) does not list it")
	}
}

// /clear starts a new page: the window is given nothing from before it.
func TestClearStartsANewPage(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("Welcome to the") })
	if n := len(e.Scrollback(info.ID, 0, 100)); n == 0 {
		t.Fatal("nothing to clear")
	}
	e.Head().SendLine(info.ID, "/dokey clear")
	var left int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if left = len(e.Scrollback(info.ID, 0, 100)); left == 0 {
			break
		}
	}
	if left != 0 {
		t.Fatalf("%d lines are still given to the window after /dokey clear", left)
	}
}

// A world's own Local echo choice decides whether what is typed in it is shown, over %kecho.
func TestWorldLocalEchoOverridesKecho(t *testing.T) {
	check := func(own, kecho string, wantEcho bool) {
		t.Helper()
		g := newFakeGame(t)
		e, r := newEngine(t)
		info, err := e.Connect(WorldSpec{Name: "echo " + own + kecho, Host: "127.0.0.1", Port: g.port(), LocalEcho: own})
		if err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "greeting", func() bool { return r.has("Welcome to the") })
		e.Head().SendLine("", "/set kecho="+kecho)
		time.Sleep(100 * time.Millisecond)
		e.Head().SendLine(info.ID, "look")
		eventually(t, r, "the game answered", func() bool { return r.has("You see a viewscreen.") })
		echoed := false
		for _, l := range e.Scrollback(info.ID, 0, 100) {
			if len(l.Spans) == 1 && l.Spans[0].S == "look" {
				echoed = true
			}
		}
		if echoed != wantEcho {
			t.Fatalf("world echo %q, kecho %q: the typed line echoed=%v, want %v\n%s", own, kecho, echoed, wantEcho, r.dump())
		}
	}
	check("on", "off", true)  // the world turns it on over %kecho=off
	check("off", "on", false) // and off over %kecho=on
	check("", "on", true)     // no choice of its own: %kecho decides
	check("", "off", false)
}
