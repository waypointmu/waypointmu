// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// fakeRunner is a world's script pipeline: "orc" is shown as "ORC", "secret" is gagged, "hello"
// makes an automatic send of "wave" and a line after it; it records what it ran.
type fakeRunner struct {
	x *Local

	mu    sync.Mutex
	lines []string // "world|text|live"
	data  []string
	sess  []string
}

func (f *fakeRunner) Line(world string, l line.Line, live bool) []line.Line {
	f.mu.Lock()
	f.lines = append(f.lines, world+"|"+l.Text()+"|"+map[bool]string{true: "live", false: "replay"}[live])
	f.mu.Unlock()
	t := l.Text()
	switch {
	case strings.Contains(t, "secret"):
		return nil
	case strings.Contains(t, "orc"):
		l.Spans = []line.Span{{Text: strings.ReplaceAll(t, "orc", "ORC")}}
		return []line.Line{l}
	case t == "hello" && live:
		_ = f.x.Send(world, "wave")
		return []line.Line{l, {Session: l.Session, Origin: line.Script, Spans: []line.Span{{Text: "[waved]"}}}}
	}
	return []line.Line{l}
}

func (f *fakeRunner) Data(world string, msg any, live bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g, ok := msg.(proto.GmcpMsg); ok {
		f.data = append(f.data, world+"|"+g.Package+"|"+string(g.Data))
	}
}

func (f *fakeRunner) Session(world string, s proto.SessionInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sess = append(f.sess, world+"|"+s.ID+"|"+s.State)
}

func (f *fakeRunner) snap() (lines, data, sess []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lines...), append([]string(nil), f.data...), append([]string(nil), f.sess...)
}

func (e *engine) gmcp(id, pkg, data string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	m := proto.GmcpMsg{V: 1, T: "gmcp", Session: id, Seq: uint64(len(s.entries) + 1), Ts: time.Now().UnixMilli(), Package: pkg, Data: json.RawMessage(data)}
	// the seq is taken (SWP clients drop an entry whose seq they have seen); a backlog replays it
	// as an empty system line, which this fake does not mind
	s.entries = append(s.entries, proto.Line{V: 1, T: proto.TLine, Session: id, Seq: m.Seq, Kind: proto.KindSystem})
	for _, p := range s.attached {
		p.Send(m)
	}
}

func (e *engine) sent(id string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, l := range e.sessions[id].entries {
		if l.Kind == proto.KindEcho {
			out = append(out, l.Spans[0].S)
		}
	}
	return out
}

func TestLocalScriptsOfAnAttachedWorld(t *testing.T) {
	r := newRig(t, false, nil)
	var primary atomic.Value // head.ID; "" the hub's
	primary.Store(head.ID(""))
	r.e.srv.Sessions = func() []string {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		return append([]string(nil), r.e.order...)
	}
	r.e.srv.Primary = func(string) head.ID { return primary.Load().(head.ID) }
	var gmcpMu sync.Mutex
	var gmcpSent []string
	r.e.extra = func(p wire.Peer, t, reqID string, raw []byte) bool {
		if t != wire.TGmcpSend {
			return false
		}
		var m struct {
			Session, Package string
			Data             json.RawMessage
		}
		_ = json.Unmarshal(raw, &m)
		gmcpMu.Lock()
		gmcpSent = append(gmcpSent, m.Session+"|"+m.Package+"|"+string(m.Data))
		gmcpMu.Unlock()
		p.Send(map[string]any{"v": 1, "t": wire.TOK, "reqId": reqID})
		return true
	}
	r.e.addSession("s1")
	r.e.line("s1", "an old orc", proto.KindGame) // in the ring before this display attaches

	rec := &recorder{}
	run := &fakeRunner{}
	x := NewLocal(LocalConfig{Relay: "Nexus", Sink: rec, Runner: run})
	run.x = x
	l := r.link(t, x, "operator", nil)
	x.SetLink(l)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	const world = "h:1 @Nexus"
	eventually(t, "the backlog ran", func() bool { ls, _, _ := run.snap(); return len(ls) == 1 })
	if ls, _, ss := run.snap(); ls[0] != world+"|an old orc|replay" || len(ss) == 0 || ss[0] != world+"|s1|connected" {
		t.Fatalf("replay %v sessions %v", ls, ss)
	}
	if w, ok := x.World("s1"); !ok || w != world {
		t.Fatalf("world %q", w)
	}
	eventually(t, "head.scripts", func() bool { l.mu.Lock(); defer l.mu.Unlock(); _, ok := l.focus["s1"]; return ok })
	if f := l.ScriptFocus("s1"); !f.Auto || f.By != "test head" {
		t.Fatalf("focus %+v", f)
	}

	// live: substitution and gag are this display's; a trigger's send goes to the relay
	r.e.line("s1", "an orc", proto.KindGame)
	r.e.line("s1", "the secret", proto.KindGame)
	r.e.line("s1", "hello", proto.KindGame)
	r.e.gmcp("s1", "Char.Vitals", `{"hp":70}`)
	eventually(t, "the trigger's send", func() bool { return strings.Join(r.e.sent("s1"), ",") == "wave" })
	eventually(t, "gmcp ran", func() bool { _, d, _ := run.snap(); return len(d) == 1 })
	if _, d, _ := run.snap(); d[0] != world+`|Char.Vitals|{"hp":70}` {
		t.Fatalf("gmcp %v", d)
	}
	eventually(t, "the echo shown", func() bool { return strings.HasSuffix(strings.Join(rec.lineTexts("s1"), "|"), "|wave") })
	got := strings.Join(rec.lineTexts("s1"), "|")
	if got != "an old ORC|an ORC|hello|[waved]|wave" {
		t.Fatalf("shown %q", got)
	}
	if ls, _, _ := run.snap(); strings.Contains(strings.Join(ls, ","), "wave|") {
		t.Fatalf("an echo ran through the triggers: %v", ls)
	}
	if err := x.SendGMCP(world, "Core.Ping", ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "gmcp sent", func() bool { gmcpMu.Lock(); defer gmcpMu.Unlock(); return len(gmcpSent) == 1 })

	// another display becomes the session's primary: automatic sends stop here, typed ones go
	other := r.link(t, &recorder{}, "operator", func(c *LinkConfig) { c.DeviceName = "phone" })
	if err := other.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	primary.Store(head.ID(other.Info().HeadID))
	r.e.srv.ScriptsChanged()
	eventually(t, "focus moved", func() bool { return !l.ScriptFocus("s1").Auto })
	if f := l.ScriptFocus("s1"); f.By != "phone" {
		t.Fatalf("focus %+v", f)
	}
	r.e.line("s1", "hello", proto.KindGame)
	r.e.line("s1", "hello", proto.KindGame)
	_ = x.SendGMCP(world, "Core.Ping", "")
	x.Typed(world, func() { _ = x.Send(world, "typed by me") })
	eventually(t, "the typed send", func() bool { return strings.Join(r.e.sent("s1"), ",") == "wave,typed by me" })
	notes := 0
	for _, m := range rec.all() {
		if ln, ok := m.Payload.(line.Line); ok && m.Class == head.Ephemeral && strings.Contains(ln.Text(), "go out from phone") {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("notices: %d", notes)
	}
	gmcpMu.Lock()
	n := len(gmcpSent)
	gmcpMu.Unlock()
	if n != 1 {
		t.Fatalf("an automatic sendGMCP went out: %d", n)
	}
	if err := x.SendTyped(world, "look"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "typed line", func() bool { return strings.Join(r.e.sent("s1"), ",") == "wave,typed by me,look" })
	if err := x.Send("elsewhere @Nexus", "x"); err != ErrNotAttached {
		t.Fatalf("unknown world: %v", err)
	}
}

// An engine without feature scripts (older): automatic sends go out, as for a direct connection.
func TestLocalScriptFocusOldEngine(t *testing.T) {
	r := newRig(t, false, nil) // no Sessions: the feature is not offered
	r.e.addSession("s1")
	l := r.link(t, &recorder{}, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatScripts) || !l.ScriptFocus("s1").Auto {
		t.Fatal("old engine: automatic sends refused")
	}
}
