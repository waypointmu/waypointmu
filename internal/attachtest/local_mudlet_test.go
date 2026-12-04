// SPDX-License-Identifier: GPL-3.0-or-later

// Package attachtest drives an attached world's local script context end to end
// (docs/design/25-package-scope-activation.md 5.3): a relay's stream, as front/remote's Link
// delivers it, runs through a Mudlet-mode Lua state on this computer (front/remote Local), and the
// scripts' sends go back to the relay. It sits above the engine, the front ends and the language
// bindings, which may not import each other.
package attachtest

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/front/remote"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua/mudlet"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// fakeLink is the relay's side as a Local sees it: what goes out, and the scripts focus.
type fakeLink struct {
	mu    sync.Mutex
	lines []string
	gmcp  []string
	auto  bool
	by    string
}

func (f *fakeLink) SendLine(session, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lines = append(f.lines, session+"|"+text)
}

func (f *fakeLink) SendGMCP(session, pkg, data string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gmcp = append(f.gmcp, session+"|"+pkg+"|"+data)
	return nil
}

func (f *fakeLink) ScriptFocus(session string) remote.ScriptFocus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return remote.ScriptFocus{Session: session, Auto: f.auto, By: f.by}
}

func (f *fakeLink) sent() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lines...), append([]string(nil), f.gmcp...)
}

// sink is the front end's head: what the display shows.
type sink struct {
	mu  sync.Mutex
	got []head.Message
}

func (s *sink) ID() head.ID     { return "gui" }
func (s *sink) Kind() head.Kind { return head.GUI }
func (s *sink) Close(string)    {}
func (s *sink) Deliver(b []head.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, b...)
	return nil
}

func (s *sink) texts(class head.Class) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.got {
		if l, ok := m.Payload.(line.Line); ok && m.Class == class {
			out = append(out, l.Text())
		}
	}
	return out
}

// host is the rendering client's lua.Host for the attached world: input goes through the Local.
type host struct {
	loop  *core.Loop
	x     *remote.Local
	mu    sync.Mutex
	echo  []string
	errs  []string
	world string
}

func (h *host) Echo(_ string, spans []proto.Span) {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.S)
	}
	h.mu.Lock()
	h.echo = append(h.echo, b.String())
	h.mu.Unlock()
}
func (h *host) Notify(string, string) {}
func (h *host) Log(level lua.LogLevel, plugin, text string) {
	if level == lua.LogError {
		h.mu.Lock()
		h.errs = append(h.errs, plugin+": "+text)
		h.mu.Unlock()
	}
}
func (h *host) Send(world, text string) error { return h.x.Send(world, text) }
func (h *host) SendGMCP(world, pkg, data string) error {
	return h.x.SendGMCP(world, pkg, data)
}
func (h *host) WorldName(w string) string { return w }
func (h *host) Schedule(d time.Duration, fn func()) func() {
	id := h.loop.After(d, fn)
	return func() { h.loop.Stop(id) }
}
func (h *host) ReadScript(string) ([]byte, error) { return nil, errors.New("no scripts") }
func (h *host) ListScripts() ([]string, error)    { return nil, nil }
func (h *host) RunTF(string, string) error        { return nil }

// runner is the client's script pipeline for a world: the Lua runtime's line stage and GMCP.
type runner struct{ rt *lua.Runtime }

func (r runner) Line(world string, l line.Line, live bool) []line.Line {
	res := r.rt.OnLine(world, proto.Line{Spans: remote.ProtoSpans(l.Spans), Prompt: l.Prompt, Gag: l.Gagged}, live)
	var out []line.Line
	if !res.Gag {
		l.Spans = remote.SpansOf(res.Spans)
		out = append(out, l)
	}
	for _, a := range res.After {
		out = append(out, line.Line{Session: l.Session, Origin: line.Script, Spans: remote.SpansOf(a)})
	}
	return out
}

func (r runner) Data(world string, msg any, live bool) {
	if g, ok := msg.(proto.GmcpMsg); ok {
		r.rt.FireEventFor(world, "gmcp", g, live)
	}
}

type uiSink struct{ m **mudlet.Layer }

func (s uiSink) Callback(_ ui.Owner, e ui.Event) { (*s.m).UIEvent(e) }

const script = `
local box = Geyser.Container:new({name = "box", x = 0, y = 0, width = "100%", height = "100%"})
hp = Geyser.Gauge:new({name = "hp", x = "60%", y = 0, width = "40%", height = 16}, box)
hp:setValue(100, 100)
registerAnonymousEventHandler("gmcp.Char.Vitals", function()
  hp:setValue(tonumber(gmcp.Char.Vitals.hp), 100)
end)
tempRegexTrigger("^You see an? (\\w+)\\.$", function() send("kill " .. matches[2]) end)
tempRegexTrigger("^You feel weak\\.$", function() sendGMCP("Char.Rest", "{}") end)
tempTrigger("password", function() deleteLine() end)
tempAlias("^k (\\w+)$", function() send("kill " .. matches[2]) end)
`

func TestAttachedWorldRunsMudletLocally(t *testing.T) {
	loop := core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = loop.Run(ctx); close(done) }()
	t.Cleanup(func() { loop.Close(); cancel(); <-done })
	on := func(f func()) {
		t.Helper()
		if err := loop.Do(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}

	world := mpkg.RelayWorld("startrekkin.net", 1701, "Nexus")
	disp := &sink{}
	link := &fakeLink{auto: true}
	var rt *lua.Runtime
	h := &host{loop: loop, world: world}
	x := remote.NewLocal(remote.LocalConfig{Relay: "Nexus", Sink: disp, Runner: runnerOf(&rt), Post: func(f func()) { loop.Post(1, f) }})
	x.SetLink(link)
	h.x = x

	var trees *ui.Trees
	on(func() {
		home, err := vfs.NewDir(filepath.Join(t.TempDir(), "profile"), vfs.Options{Create: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = home.Close() })
		var m *mudlet.Layer
		trees = ui.NewTrees(ui.Options{Events: uiSink{&m}})
		w, err := wm.New(wm.Options{Trees: trees, Session: world})
		if err != nil {
			t.Fatal(err)
		}
		w.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 80, H: 24})
		rt = lua.New(h, lua.Options{MaxInstructions: -1, MaxHeapGrowth: -1})
		t.Cleanup(func() { _ = loop.Do(context.Background(), rt.Close) })
		m = mudlet.New(mudlet.Options{World: world, Dir: filepath.Join("..", "..", "lang", "lua", "mudlet", "testdata", "mudlet-lua"),
			Home: home, UI: func() *wm.WM { return w }, WindowSize: func() (int, int) { return 640, 384 }})
		if err := rt.Use(m); err != nil {
			t.Fatal(err)
		}
		if err := rt.LoadString("pkg", script); err != nil {
			t.Fatal(err)
		}
	})

	// the relay's stream, as a Link delivers it: the session, a replayed line, then live ones
	deliver := func(ms ...head.Message) { _ = x.Deliver(ms) }
	gameLine := func(seq uint64, text string, replay bool) head.Message {
		m := head.Message{Class: head.Entry, Session: "s7", Seq: seq,
			Payload: line.Line{Seq: seq, Session: "s7", Origin: line.Game, Spans: []line.Span{{Text: text}}}}
		if replay {
			m.Key = remote.KeyReplay
		}
		return m
	}
	deliver(head.Message{Class: head.State, Session: "s7", Key: remote.KeySession,
		Payload: proto.SessionInfo{ID: "s7", Name: "startrekkin", Host: "StarTrekkin.net", Port: 1701, State: proto.StateConnected}})
	deliver(gameLine(1, "You see a klingon.", true)) // replayed: shown, no send
	deliver(gameLine(2, "You see a romulan.", false))
	deliver(gameLine(3, "Your password is swordfish", false))
	deliver(head.Message{Class: head.Entry, Session: "s7", Seq: 4,
		Payload: proto.GmcpMsg{Session: "s7", Seq: 4, Package: "Char.Vitals", Data: json.RawMessage(`{"hp":"50"}`)}})
	deliver(gameLine(5, "You feel weak.", false))
	on(func() {}) // everything posted so far has run

	if w, ok := x.World("s7"); !ok || w != world {
		t.Fatalf("world key %q", w)
	}
	lines, gm := link.sent()
	if strings.Join(lines, ",") != "s7|kill romulan" || strings.Join(gm, ",") != "s7|Char.Rest|{}" {
		t.Fatalf("sent %v gmcp %v", lines, gm)
	}
	// Mudlet echoes a script's send into the line it is handling, as Mudlet does; the password line
	// is gagged here (the relay's scrollback keeps it)
	if got := strings.Join(disp.texts(head.Entry), "|"); got != "You see a klingon.|You see a romulan.kill romulan|You feel weak." {
		t.Fatalf("shown %q", got)
	}
	// the gauge is a window here, and the GMCP event moved it
	var front *ui.Node
	on(func() { front = gauge(trees) })
	if front == nil {
		t.Fatal("no gauge window")
	}
	if front.Layout.W != "128px" {
		t.Fatalf("gauge front after hp 50: %+v", front.Layout)
	}

	// another display is the session's primary: a trigger's send is dropped here, with one notice
	link.mu.Lock()
	link.auto, link.by = false, "phone"
	link.mu.Unlock()
	deliver(gameLine(6, "You see an orc.", false), gameLine(7, "You see an elf.", false), gameLine(8, "You feel weak.", false))
	on(func() {})
	lines, gm = link.sent()
	if len(lines) != 1 || len(gm) != 1 {
		t.Fatalf("automatic sends went out: %v %v", lines, gm)
	}
	notes := 0
	for _, n := range disp.texts(head.Ephemeral) {
		if strings.Contains(n, "go out from phone") {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("notices %d: %v", notes, disp.texts(head.Ephemeral))
	}
	// what the user types still goes: the alias runs here and its send is the user's
	on(func() { x.Typed(world, func() { rt.OnInput(world, "k orc") }) })
	if lines, _ = link.sent(); strings.Join(lines, ",") != "s7|kill romulan,s7|kill orc" {
		t.Fatalf("typed %v", lines)
	}
	// display-only work runs on every display
	deliver(head.Message{Class: head.Entry, Session: "s7", Seq: 9,
		Payload: proto.GmcpMsg{Session: "s7", Seq: 9, Package: "Char.Vitals", Data: json.RawMessage(`{"hp":"25"}`)}})
	deadline := time.Now().Add(5 * time.Second)
	for {
		on(func() { front = gauge(trees) })
		if front != nil && front.Layout.W == "64px" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("gauge front after hp 25: %+v", front)
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.errs) > 0 {
		t.Fatalf("script errors: %v", h.errs)
	}
}

// runnerOf defers to the runtime made on the loop.
func runnerOf(rt **lua.Runtime) remote.LocalRunner { return lazyRunner{rt} }

type lazyRunner struct{ rt **lua.Runtime }

func (r lazyRunner) Line(world string, l line.Line, live bool) []line.Line {
	return runner{*r.rt}.Line(world, l, live)
}
func (r lazyRunner) Data(world string, msg any, live bool) { runner{*r.rt}.Data(world, msg, live) }

func walk(n *ui.Node, f func(*ui.Node)) {
	if n == nil {
		return
	}
	f(n)
	for _, c := range n.Children {
		walk(c, f)
	}
}

// gauge is the hp gauge's front node (on the loop).
func gauge(trees *ui.Trees) *ui.Node {
	var front *ui.Node
	for _, ts := range trees.Snapshot("").Trees {
		walk(ts.Root, func(n *ui.Node) {
			if strings.HasSuffix(string(n.ID), ":hp_front") {
				front = n.Clone()
			}
		})
	}
	return front
}
