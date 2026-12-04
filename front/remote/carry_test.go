// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"reflect"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/front/gui"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// A remote head carried across a restart of the engine (the connection survives, the hub is new)
// is adopted with its features, display record and view, and gets the new engine's whole model
// at once: before this, a carried GUI was served as plain SWP and its screens froze.
func TestAdoptedHeadGetsTheNewModel(t *testing.T) {
	r := newRig(t, true, nil)
	gh := gui.NewHead(gui.Options{ID: "remote-gui", Emit: gui.EmitFunc(func(string, any) {})})
	caps := display.GUICaps(132, 43, false)
	l := r.link(t, gh, "operator", func(c *LinkConfig) { c.Display = &caps })
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	var p wire.Peer
	eventually(t, "the display record", func() bool {
		r.e.srv.mu.Lock()
		defer r.e.srv.mu.Unlock()
		for _, h := range r.e.srv.peers {
			h.mu.Lock()
			ok := len(h.display) > 0
			h.mu.Unlock()
			if ok {
				p = h.p
				return true
			}
		}
		return false
	})
	l.Input(head.Input{Kind: head.Focus, Session: "world"})
	data, ok := r.e.srv.Export(p)
	if !ok {
		t.Fatal("no head state for an ext.head peer")
	}

	// the "new process": another loop, hub and server; the same connection
	e2 := newEngine(t)
	trees := ui.NewTrees(ui.Options{})
	var treeID string
	e2.on(func() {
		treeID, _ = trees.Mount("cmcp-0.2", "world", ui.Surface{Kind: "screen"}, &ui.Node{ID: "root", Widget: "text"})
		e2.mu.Lock()
		e2.snap = trees.Snapshot("")
		e2.mu.Unlock()
	})
	if err := e2.srv.Adopt(p, data); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new model drawn by the carried head", func() bool {
		s, _ := gh.Model()
		_, ok := s.Tree(treeID)
		return ok
	})
	var infos []head.Info
	e2.on(func() { infos = e2.hub.List() })
	if len(infos) != 1 || !infos[0].Remote || infos[0].Display.Cols != 132 || infos[0].Role != head.Operator {
		t.Fatalf("heads on the new hub: %+v", infos)
	}
	got := e2.inputsCopy()
	if len(got) == 0 || got[0].Kind != head.Caps || got[0].Caps.Cols != 132 {
		t.Fatalf("the display record was not applied: %+v", got)
	}
	if !e2.srv.Head(p).Has(FeatModel) {
		t.Fatal("features lost")
	}
}

// Spans survive the trip to SWP and back exactly: 24-bit colour, every attribute, whole links
// (kind, every command, hints, expire, source) and tags.
func TestProtoSpansRoundTrip(t *testing.T) {
	in := []line.Span{
		{Text: "orange", Fg: line.RGBColor(0xff6400), Bg: line.IndexColor(17), Attr: line.Bold | line.Overline | line.Hidden | line.Strike},
		{Text: "menu", Attr: line.Underline, Link: &line.Link{Kind: line.LinkSend, Action: "look", Hrefs: []string{"look", "get"},
			Hints: []string{"Look", "Get"}, Hint: "tip", Expire: "room", Source: "mxp"}, Tags: []string{"mxp:h1", "tf:hilite"}},
		{Text: "site", Link: &line.Link{Kind: line.LinkURL, URL: "https://example.com/", Source: "osc8"}},
		{Text: "fill", Link: &line.Link{Kind: line.LinkPrompt, Action: "say ", Hrefs: []string{"say "}, Source: "pueblo"}},
	}
	out := SpansOf(ProtoSpans(in))
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip:\n in %+v\nout %+v", in, out)
	}
	ps := ProtoSpans(in)
	if ps[1].Link != "look" || ps[2].Link != "https://example.com/" {
		t.Fatalf("classic link strings: %q %q", ps[1].Link, ps[2].Link)
	}
}
