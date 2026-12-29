// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// History replayed by an attached wpmu (restored from its buffer, or after /restart) reaches the
// window in full colour with working links: the SWP span's whole link (lk) becomes the window's
// send, prompt or URL link, not just a string.
func TestReplayedHistoryKeepsColourAndLinks(t *testing.T) {
	w := &window{}
	s := New(Options{Config: &memConfig{}, Secrets: newMemory(), Emit: w.emit})
	c := &conn{s: s, pre: prefixer("sq1"), sess: map[string]*rsess{}}
	c.gh = gui.NewHead(gui.Options{Emit: gui.EmitFunc(c.emitGUI)})
	c.sessionState(proto.SessionInfo{ID: "gx-1", Name: "live", State: proto.StateConnected})
	orange := proto.RGB(0xff, 0x64, 0x00)
	wireLine := proto.Line{V: 1, T: proto.TLine, Session: "gx-1", Seq: 1, Kind: proto.KindGame, Spans: []proto.Span{
		{S: "ORANGE", Fg: &orange, Ov: true},
		{S: "door", U: true, Link: "look door", Lk: &proto.LinkRef{Kind: "send", Hrefs: []string{"look door", "open door"}, Hints: []string{"Look", "Open"}, Hint: "Look", Source: "mxp"}},
		{S: "fill", Link: "say ", Lk: &proto.LinkRef{Kind: "prompt", Hrefs: []string{"say "}}},
		{S: "site", Link: "https://example.com/", Lk: &proto.LinkRef{Kind: "url", URL: "https://example.com/"}},
	}}
	_ = c.Deliver([]head.Message{{Class: head.Entry, Session: "gx-1", Seq: 1, Payload: remote.LineOf(wireLine)}})
	c.mu.Lock()
	lines := c.sess["gx-1"].lines
	c.mu.Unlock()
	if len(lines) != 1 {
		t.Fatalf("lines %+v", lines)
	}
	sp := lines[0].Spans
	if len(sp) != 4 || sp[0].Fg != "#ff6400" {
		t.Fatalf("colour: %+v", sp)
	}
	if sp[1].Link != "look door" || sp[1].LinkKind != "send" || sp[1].Hint != "Look" {
		t.Fatalf("send link: %+v", sp[1])
	}
	if sp[2].Link != "say " || sp[2].LinkKind != "prompt" {
		t.Fatalf("prompt link: %+v", sp[2])
	}
	if sp[3].Link != "https://example.com/" || sp[3].LinkKind != "url" {
		t.Fatalf("url link: %+v", sp[3])
	}
}
