// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func redSpan(text string) []proto.Span {
	c := proto.Palette(1)
	return []proto.Span{{S: text, Fg: &c}}
}

func attLine(sid string, seq uint64, text string) line.Line {
	return line.Line{Seq: seq, Session: sid, Origin: line.Game, Spans: remote.SpansOf(redSpan(text))}
}

// shown records what an attached tab is shown, as the attach service's Show (client text) and
// ShowGame (the game's output style) are given it.
type shown struct {
	mu   sync.Mutex
	sys  []string
	game [][]gui.Span
}

func (s *shown) showSys(win string, spans []gui.Span) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sys = append(s.sys, win+"|"+spansText(spans))
}

func (s *shown) showGame(win string, spans []gui.Span) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.game = append(s.game, spans)
}

func (s *shown) gameText() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, g := range s.game {
		out = append(out, spansText(g))
	}
	return out
}

func attachedHistoryEngine(t *testing.T) (*Engine, *recorder, *AttachedRunner, *shown) {
	t.Helper()
	e, r := newEngine(t)
	sh := &shown{}
	e.SetAttachedShow(sh.showSys)
	e.SetAttachedShowGame(sh.showGame)
	run := e.AttachedRunner("home", func(rid string) string { return "@home/" + rid })
	run.SetLink(&attLink{})
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	return e, r, run, sh
}

// /recall in a relay-attached world's tab brings back that world's lines only (not the client's own
// output, not another world's), with the colours they were shown in, as game output.
func TestRecallInAttachedWorld(t *testing.T) {
	e, r, run, sh := attachedHistoryEngine(t)
	_ = e.Do(func() {
		e.in.RecordLocalLine("% Loading commands from x")
		run.Line(attKeyT, attLine("s1", 1, "first room line"), true)
		run.Line(attKeyT, attLine("s1", 2, "second room line"), true)
		e.in.RecordWorldLine("some other world", "not this world")
	})
	if !e.AttachedTyped(attTab, "/recall -q 10") {
		t.Fatal("the tab's line did not run here")
	}
	eventually(t, r, "recalled lines", func() bool { return len(sh.gameText()) == 2 })
	if got := strings.Join(sh.gameText(), "|"); got != "first room line|second room line" {
		t.Fatalf("recalled %q", got)
	}
	if sp := sh.game[0]; len(sp) != 1 || sp[0].Fg == nil {
		t.Fatalf("the recalled line lost its colour: %+v", sp)
	}
	if len(sh.sys) != 0 {
		t.Fatalf("a quiet recall wrote client text: %q", sh.sys)
	}
	// without -q the header and footer are client messages, the lines still game output
	e.AttachedTyped(attTab, "/recall 1")
	eventually(t, r, "header", func() bool {
		sh.mu.Lock()
		defer sh.mu.Unlock()
		return len(sh.sys) == 2
	})
	if sh.sys[0] != "@home/s1|================ Recall start ================" {
		t.Fatalf("header %q", sh.sys)
	}
}

// What the relay replays at an attach is part of the world's history, once: after the kept lines
// restored from this computer (SeedAttachedHistory), without repeating the ones the relay replays.
func TestAttachedHistorySeedAndReplay(t *testing.T) {
	e, r, run, sh := attachedHistoryEngine(t)
	kept := []gui.Line{
		{Kind: gui.KindGame, Spans: []gui.Span{{S: "earlier session"}}},
		{Kind: gui.KindGame, Seq: 1, Spans: []gui.Span{{S: "one"}}},
		{Kind: gui.KindGame, Seq: 2, Spans: []gui.Span{{S: "two"}}},
		{Kind: "history-gap", Spans: []gui.Span{{S: "ignored"}}},
	}
	e.SeedAttachedHistory(attTab, "s1", kept[:3])
	_ = e.Do(func() {
		// the relay replays 1..3 (1 and 2 are held already) and then sends 4 live
		run.Line(attKeyT, attLine("s1", 1, "one"), false)
		run.Line(attKeyT, attLine("s1", 2, "two"), false)
		run.Line(attKeyT, attLine("s1", 3, "three"), false)
		run.Line(attKeyT, attLine("s1", 4, "four"), true)
	})
	e.AttachedTyped(attTab, "/recall -q 10")
	eventually(t, r, "recalled", func() bool { return len(sh.gameText()) >= 5 })
	if got := strings.Join(sh.gameText(), "|"); got != "earlier session|one|two|three|four" {
		t.Fatalf("recalled %q", got)
	}
}

// The client's own messages are recorded once in the local and global histories.
func TestClientMessagesRecordedOnce(t *testing.T) {
	e, _ := newEngine(t)
	_ = e.Do(func() {
		e.in.Exec("/def foo=/echo a")
		e.in.Exec("/def foo=/echo b") // % Redefined macro foo
		n := 0
		for _, l := range e.in.HistoryLines("global", "") {
			if strings.HasSuffix(l, "Redefined macro foo") { // "% DEF: Redefined macro foo" now
				n++
			}
		}
		if n != 1 {
			t.Fatalf("recorded %d times: %q", n, e.in.HistoryLines("global", ""))
		}
	})
}

// /recall in a direct world's tab brings back that world's lines, in the game's style and colours
// (a bold red span stays one), and not the client's own messages.
func TestRecallInDirectWorld(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })
	e.Head().SendLine("test_game", "/recall -q 10")
	eventually(t, r, "recalled", func() bool { return strings.Count(r.dump(), "test_game|game|Welcome to the test game.") == 2 })
	if strings.Contains(r.dump(), "test_game|system|Welcome") {
		t.Fatalf("a recalled line came back as client text:\n%s", r.dump())
	}
	found := 0
	for _, b := range r.named("lines") {
		for _, l := range b.([]any) {
			for _, s := range l.(map[string]any)["spans"].([]any) {
				m := s.(map[string]any)
				if m["s"] == "test" && m["b"] == true && m["fg"] == float64(1) {
					found++
				}
			}
		}
	}
	if found != 2 {
		t.Fatalf("the colour of the recalled line: %d bold red spans, want 2", found)
	}
}
