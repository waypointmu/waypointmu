// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui"
)

// primaryLink is an AttachedLink of a display that is NOT the session's primary one: Typed counts
// like front/remote Local.Typed, Send drops outside it, SendTyped always goes out.
type primaryLink struct {
	attLink
	typed int
}

func (l *primaryLink) Typed(world string, fn func()) { l.typed++; defer func() { l.typed-- }(); fn() }
func (l *primaryLink) Auto(string) bool              { return false }
func (l *primaryLink) Send(world, text string) error {
	if l.typed == 0 {
		return nil // automatic send from a non-primary display: dropped
	}
	return l.SendTyped(world, text)
}
func (l *primaryLink) got(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.sent {
		if x == s {
			return true
		}
	}
	return false
}

// A widget's submit or click is the player's own act: its handler's sends go out from a display
// that is not the session's primary one. A timer's, a later turn's and the game output's do not.
func TestWidgetEventSendsAreTheUsersOnASecondaryDisplay(t *testing.T) {
	e, _ := newEngine(t)
	const win, key = "@relay/s1", "game.example:4000 @relay"
	link := &primaryLink{}
	run := e.AttachedRunner("relay", func(rid string) string { return "@relay/" + rid })
	run.SetLink(link)
	var tree string
	var later func()
	_ = e.Do(func() {
		run.Session(key, proto.SessionInfo{ID: "s1", Name: "game", Host: "game.example", Port: 4000, State: proto.StateConnected})
		sc := e.scr()
		aw := e.attached(key)
		if aw == nil {
			t.Fatal("not attached")
		}
		// the package's callback: sends inside the handler, and leaves one for a later turn
		sc.trees.Handle("tst:", func(_ ui.Owner, ev ui.Event) {
			e.attSend(aw, "say "+ev.Callback, false)
			later = func() { e.attSend(aw, "late "+ev.Callback, false) }
		})
		root := &ui.Node{ID: "root", Widget: "col", Children: []*ui.Node{
			{ID: "say", Widget: "input", On: map[string]ui.Action{"submit": {Callback: "tst:submit"}}},
			{ID: "go", Widget: "button", Props: map[string]ui.Value{"text": "Go"}, On: map[string]ui.Action{"click": {Callback: "tst:click"}}},
		}}
		id, err := sc.trees.Mount("pkg:tst", key, ui.Surface{Kind: "float"}, root)
		if err != nil {
			t.Fatal(err)
		}
		tree = id
	})

	// a submit and a click from the window: the user's
	e.Head().Activate(win, gui.Activation{Tree: tree, Node: "say", Event: "submit", Value: "hello"})
	e.Head().Activate(win, gui.Activation{Tree: tree, Node: "go", Event: "click"})
	var sent1, sent2, stuck bool
	_ = e.Do(func() {
		sent1, sent2 = link.got("say tst:submit"), link.got("say tst:click")
		later() // the handler's continuation, after it returned: automatic
		stuck = link.got("late tst:click")
		_ = e.attSend(e.attached(key), "from a timer", false) // a timer or trigger: automatic
		_ = e.attSend(e.attached(key), "from game output", false)
	})
	if !sent1 || !sent2 {
		t.Fatalf("widget submit/click sends were dropped: %v", link.sent)
	}
	if stuck || link.got("from a timer") || link.got("from game output") || link.got("late tst:submit") {
		t.Fatalf("an automatic send went out from a secondary display: %v", link.sent)
	}
}
