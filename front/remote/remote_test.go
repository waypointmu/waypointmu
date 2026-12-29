// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
)

func TestNegotiate(t *testing.T) {
	raw, _ := json.Marshal(Offer{V: 1, Features: []string{FeatModel, "nonsense", FeatKeys}})
	got, ok := Negotiate(raw, AllFeatures)
	if !ok || fmt.Sprint(got) != "[model keys]" {
		t.Fatalf("Negotiate = %v %v", got, ok)
	}
	for _, bad := range []string{``, `{`, `{"v":0}`, `{"v":2,"minV":2,"features":[]}`} {
		if _, ok := Negotiate(json.RawMessage(bad), AllFeatures); ok {
			t.Errorf("Negotiate(%s) accepted", bad)
		}
	}
	if got, ok := Negotiate(json.RawMessage(`{"v":3,"minV":1,"features":["display"]}`), AllFeatures); !ok || fmt.Sprint(got) != "[display]" {
		t.Errorf("a newer head that still speaks v1: %v %v", got, ok)
	}
}

func TestDisplayRecord(t *testing.T) {
	g := display.GUICaps(120, 40, true)
	if c := DisplayOf(g).Caps(); c.Frontend != display.GUI || c.Cols != 120 || c.Rows != 40 || !c.Reader {
		t.Fatalf("gui round trip %+v", c)
	}
	d := DisplayMsg{Front: "tui", Color: 256, Cols: 5000, Rows: 2, Unicode: true, Mouse: "sgr", Images: "kitty"}
	c := d.Caps()
	if c.Frontend != display.TUI || c.Cols != MaxCells || c.Rows != 10 || c.Depth != display.Depth256 || c.Mouse != "sgr" || c.Images != "none" {
		t.Fatalf("tui caps %+v", c)
	}
	if DisplayMsg(DisplayOf(display.Caps{Frontend: display.TUI, Depth: display.Depth24})).Color != 24 {
		t.Fatal("depth 24")
	}
}

func TestURLFor(t *testing.T) {
	for in, want := range map[string]string{
		"example.org":    "wss://example.org:10328/tfsp",
		"example.org:9":  "wss://example.org:9/tfsp",
		"[::1]":          "wss://[::1]:10328/tfsp",
		"[::1]:7":        "wss://[::1]:7/tfsp",
		"wss://x:1/tfsp": "wss://x:1/tfsp",
		" 127.0.0.1:4 ":  "wss://127.0.0.1:4/tfsp",
	} {
		if got, err := URLFor(in, false); err != nil || got != want {
			t.Errorf("URLFor(%q) = %q %v, want %q", in, got, err, want)
		}
	}
	if _, err := URLFor("", false); err == nil {
		t.Error("empty host accepted")
	}
}

// A remote GUI head gets what an in-process one gets: the trees (snapshot, then patches with their
// seq), the layouts and the named state, and draws them with front/gui's own Head.
func TestRemoteGUIHeadFollowsTheModel(t *testing.T) {
	r := newRig(t, true, nil)
	e := r.e
	trees := ui.NewTrees(ui.Options{})
	var treeID string
	var mountErr error
	e.on(func() {
		trees.Subscribe(func(u ui.Update) { e.hub.Post(head.Message{Class: head.Entry, Payload: u, Size: 256}) })
		treeID, mountErr = trees.Mount("tool-ext", "world", ui.Surface{Kind: "screen"}, &ui.Node{ID: "root", Widget: "box",
			Children: []*ui.Node{{ID: "hp", Widget: "text", Props: map[string]ui.Value{"value": 10.0}}}})
		e.mu.Lock()
		e.snap = trees.Snapshot("")
		e.mu.Unlock()
	})
	if mountErr != nil {
		t.Fatal(mountErr)
	}

	var emu sync.Mutex
	var events []string
	gh := gui.NewHead(gui.Options{ID: "remote-gui", Emit: gui.EmitFunc(func(name string, data any) {
		emu.Lock()
		events = append(events, name)
		emu.Unlock()
	})})
	caps := display.GUICaps(132, 43, false)
	l := r.link(t, gh, "operator", func(c *LinkConfig) { c.Display = &caps })
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if in := l.Info(); in.State != StateAttached || len(in.Features) != len(AllFeatures)-9 || // not devtools, pkg, session, capture, scripts, worlds, worldids, gplus, lock
		in.HeadID == "" || in.Role != "operator" {
		t.Fatalf("info %+v", in)
	}
	eventually(t, "the snapshot drawn", func() bool {
		s, _ := gh.Model()
		_, ok := s.Tree(treeID)
		return ok
	})
	eventually(t, "the head on the hub with its display record", func() bool {
		var ok bool
		e.on(func() {
			for _, in := range e.hub.List() {
				ok = ok || (in.Remote && in.Display.Cols == 132 && in.Display.Frontend == display.GUI && in.Role == head.Operator)
			}
		})
		return ok
	})
	var applyErr error
	e.on(func() {
		applyErr = trees.Apply(treeID, []ui.Patch{{Op: ui.OpSetProp, Node: "hp", Prop: "value", Value: 42.0}})
		e.hub.Post(head.Message{Class: head.State, Session: "world", Key: "layout", Payload: gui.Layout{Session: "world", State: "red"}})
		e.hub.Post(head.Message{Class: head.State, Session: "world", Key: "status", Payload: gui.Event{Name: "status", Data: map[string]any{"hp": 42}}})
		e.hub.Post(head.Message{Class: head.Ephemeral, Session: "world", Payload: gui.Event{Name: "bell"}})
	})
	if applyErr != nil {
		t.Fatal(applyErr)
	}
	eventually(t, "the patch applied with its seq", func() bool {
		s, _ := gh.Model()
		tr, _ := s.Tree(treeID)
		return tr.Root != nil && len(tr.Root.Children) == 1 && tr.Root.Children[0].Props["value"] == 42.0 && tr.Seq == 2
	})
	eventually(t, "layout, status and bell", func() bool {
		emu.Lock()
		defer emu.Unlock()
		return slices.Contains(events, gui.EvLayout) && slices.Contains(events, "status") && slices.Contains(events, "bell")
	})
	if _, ls := gh.Model(); len(ls) != 1 || ls[0].State != "red" {
		t.Fatalf("layouts %+v", ls)
	}
}

// Input from a remote head reaches the engine as hub input: keys, clicks, window commands, telnet
// echo, views and display changes.
func TestRemoteInputReachesTheEngine(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	gh := gui.NewHead(gui.Options{Emit: gui.EmitFunc(func(string, any) {})})
	var l *Link
	gh = gui.NewHead(gui.Options{Emit: gui.EmitFunc(func(string, any) {}), Input: func(in head.Input) { l.Input(in) }})
	l = r.link(t, gh, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	gh.Key("w", "^X")
	gh.Activate("w", gui.Activation{Tree: "t1", Node: "btn", Event: "click", Value: "yes"})
	gh.Command("w", gui.Command{Name: "help", Args: map[string]any{"topic": "attach"}})
	gh.Focus("w")
	gh.Resize("w", 90, 30, false)
	l.Input(head.Input{Session: "w", Kind: head.Telnet, Data: true})
	eventually(t, "six inputs", func() bool { return len(r.e.inputsCopy()) >= 6 })
	var kinds []string
	for _, in := range r.e.inputsCopy() {
		switch in.Kind {
		case head.Key:
			kinds = append(kinds, "key "+in.Key)
		case head.Click:
			a := in.Data.(gui.Activation)
			kinds = append(kinds, fmt.Sprintf("click %s/%s %s %v", a.Tree, a.Node, a.Event, a.Value))
		case head.WorkspaceCmd:
			c := in.Data.(gui.Command)
			kinds = append(kinds, "cmd "+c.Name+" "+fmt.Sprint(c.Args["topic"]))
		case head.Focus:
			kinds = append(kinds, "focus "+in.Session)
		case head.Caps:
			kinds = append(kinds, fmt.Sprintf("caps %dx%d", in.Caps.Cols, in.Caps.Rows))
		case head.Telnet:
			kinds = append(kinds, fmt.Sprint("telnet ", in.Data))
		}
		if in.Session != "w" && in.Kind != head.Caps {
			t.Errorf("input without its session: %+v", in)
		}
	}
	want := "[key ^X click t1/btn click yes cmd help attach focus w caps 90x30 telnet true]"
	if fmt.Sprint(kinds) != want {
		t.Fatalf("inputs\n got %v\nwant %s", kinds, want)
	}
	// and typed lines go through SWP send: the engine echoes them to every head
	gh.SendLine("w", "say hi")
	eventually(t, "echo", func() bool {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		es := r.e.sessions["w"].entries
		return len(es) == 1 && es[0].Spans[0].S == "say hi"
	})
}

// A viewer may watch but not act: its input frames are refused (forbidden) and never reach the
// engine; the link refuses typed lines before they leave.
func TestViewerCannotAct(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	rec := &recorder{}
	l := r.link(t, rec, "viewer", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	l.Input(head.Input{Session: "w", Kind: head.Key, Key: "^X"})
	l.Input(head.Input{Session: "w", Kind: head.Click, Data: gui.Activation{Tree: "t", Node: "n", Event: "click"}})
	l.Input(head.Input{Session: "w", Kind: head.Focus}) // allowed for any role
	eventually(t, "the view", func() bool { return len(r.e.inputsCopy()) == 1 })
	time.Sleep(50 * time.Millisecond)
	if in := r.e.inputsCopy(); len(in) != 1 || in[0].Kind != head.Focus {
		t.Fatalf("a viewer's input reached the engine: %+v", in)
	}
	l.SendLine("w", "nope")
	eventually(t, "a note instead of sending", func() bool {
		for _, m := range rec.all() {
			if m.Class == head.Ephemeral && strings.Contains(fmt.Sprint(m.Payload), "viewer") {
				return true
			}
		}
		return false
	})
}

// Lines come from the session's ring: backlog on attach, live after; Suspend detaches (the session
// keeps running), Resume replays exactly what was missed.
func TestSuspendResumeReplaysWhatWasMissed(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	r.e.line("w", "one", proto.KindGame)
	r.e.line("w", "two", proto.KindGame)
	rec := &recorder{}
	var states []string
	var smu sync.Mutex
	l := r.link(t, rec, "operator", func(c *LinkConfig) {
		c.OnState = func(in Info) { smu.Lock(); states = append(states, in.State); smu.Unlock() }
	})
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "backlog", func() bool { return len(rec.lineSeqs("w")) == 2 })
	r.e.line("w", "three", proto.KindGame)
	eventually(t, "live", func() bool { return len(rec.lineSeqs("w")) == 3 })

	if n := l.Suspend(ctx5(t)); n != 1 {
		t.Fatalf("Suspend detached %d", n)
	}
	if in := l.Info(); in.State != StateDetached || !in.Suspended {
		t.Fatalf("after suspend %+v", in)
	}
	eventually(t, "detached in the engine", func() bool {
		r.e.mu.Lock()
		defer r.e.mu.Unlock()
		return len(r.e.sessions["w"].attached) == 0
	})
	r.e.line("w", "four", proto.KindGame)
	r.e.line("w", "five", proto.KindGame)
	time.Sleep(30 * time.Millisecond)
	if n := len(rec.lineSeqs("w")); n != 3 {
		t.Fatalf("a suspended head got lines: %d", n)
	}
	l.SendLine("w", "typed while suspended")
	if err := l.Resume(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "replay", func() bool { return len(rec.lineSeqs("w")) == 5 })
	if got := fmt.Sprint(rec.lineTexts("w")); got != "[one two three four five]" {
		t.Fatalf("lines %s", got)
	}
	if got := fmt.Sprint(rec.lineSeqs("w")); got != "[1 2 3 4 5]" {
		t.Fatalf("seqs %s", got)
	}
	smu.Lock()
	defer smu.Unlock()
	if !slices.Contains(states, StateDetached) || states[len(states)-1] != StateAttached {
		t.Fatalf("states %v", states)
	}
}

// Several heads share one session: each sees what the other typed, and a second head that
// attaches later resyncs from the ring.
func TestHeadsShareASession(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	a, b := &recorder{}, &recorder{}
	la := r.link(t, a, "operator", nil)
	if err := la.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	la.SendLine("w", "from a")
	eventually(t, "a's echo", func() bool { return len(a.lineSeqs("w")) == 1 })
	lb := r.link(t, b, "admin", nil)
	if err := lb.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b's backlog", func() bool { return len(b.lineSeqs("w")) == 1 })
	lb.SendLine("w", "from b")
	eventually(t, "both see b", func() bool { return len(a.lineSeqs("w")) == 2 && len(b.lineSeqs("w")) == 2 })
	var n int
	r.e.on(func() { n = len(r.e.hub.List()) })
	if n != 2 {
		t.Fatalf("%d heads on the hub", n)
	}
	la.Close()
	eventually(t, "a's head detached, b's stays", func() bool {
		r.e.on(func() { n = len(r.e.hub.List()) })
		return n == 1
	})
}

// A head that cannot keep up is resynced, not dropped: the engine discards what it queued, says
// head.resync, and the head re-attaches from the last seq it holds. Nothing is lost or repeated.
func TestOverflowResyncsWithoutLossOrDuplicates(t *testing.T) {
	r := newRig(t, false, func(c *wire.ServerConfig) { c.QueueLimit = 8 })
	r.e.addSession("w")
	rec := &recorder{}
	l := r.link(t, rec, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	total := 0
	for burst := 0; burst < 20; burst++ {
		for range 400 {
			total++
			r.e.line("w", fmt.Sprintf("line %d", total), proto.KindGame)
		}
		r.e.mu.Lock()
		n := r.e.resyncs
		r.e.mu.Unlock()
		if n > 0 && burst >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Delivery is done when every line is there. How long that takes depends on the machine, so
	// wait while the count keeps advancing and give up only after it stalls for 3 s (or 30 s).
	{
		start, last, moved := time.Now(), -1, time.Now()
		for n := len(rec.lineSeqs("w")); n < total; n = len(rec.lineSeqs("w")) {
			if n != last {
				last, moved = n, time.Now()
			}
			if time.Since(moved) > 3*time.Second || time.Since(start) > 30*time.Second {
				t.Fatalf("timed out: every line (%d of %d delivered, stalled %v)", n, total, time.Since(moved))
			}
			time.Sleep(3 * time.Millisecond)
		}
	}
	seqs := rec.lineSeqs("w")
	if len(seqs) != total {
		t.Fatalf("%d lines delivered for %d", len(seqs), total)
	}
	for i, s := range seqs {
		if s != uint64(i+1) {
			t.Fatalf("seq %d at %d: lost or repeated", s, i)
		}
	}
	r.e.mu.Lock()
	n := r.e.resyncs
	r.e.mu.Unlock()
	if n == 0 {
		t.Fatal("the head never overflowed: the test proves nothing")
	}
	if in := l.Info(); in.State != StateAttached {
		t.Fatalf("link %+v", in)
	}
	t.Logf("%d lines, %d resyncs", total, n)
}

// Pinning: a link with the wrong fingerprint refuses the engine before sending its key; a link with
// none verifies the certificate as any client would, so a self-signed one is refused.
func TestFingerprintPinning(t *testing.T) {
	r := newRig(t, true, nil)
	rec := &recorder{}
	bad := r.link(t, rec, "operator", func(c *LinkConfig) {
		c.Fingerprint = strings.Repeat("AB:", 31) + "AB"
		c.InsecureLoopback = false
	})
	if err := bad.Connect(ctx5(t)); err == nil {
		t.Fatal("connected with a wrong pin")
	}
	if in := bad.Info(); in.State != StateUnreachable || in.Problem != ProblemFingerprint {
		t.Fatalf("info %+v", in)
	}
	if in, ok := rec.lastLink(); !ok || in.Problem != ProblemFingerprint {
		t.Fatalf("the sink was not told: %+v", in)
	}
	unpinned := r.link(t, &recorder{}, "operator", func(c *LinkConfig) { c.Fingerprint = "" })
	if err := unpinned.Connect(ctx5(t)); err == nil {
		t.Fatal("a self-signed certificate was accepted without a pin")
	}
	pinned := r.link(t, &recorder{}, "operator", nil)
	if err := pinned.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
}

// Plain ws:// is refused except to loopback, and only when asked for.
func TestPlainWebSocketOnlyToLoopback(t *testing.T) {
	r := newRig(t, false, nil)
	l := r.link(t, &recorder{}, "operator", func(c *LinkConfig) { c.InsecureLoopback = false })
	if err := l.Connect(ctx5(t)); err == nil {
		t.Fatal("plain ws accepted without InsecureLoopback")
	}
	l2 := r.link(t, &recorder{}, "operator", func(c *LinkConfig) { c.URL = "ws://example.invalid:1/tfsp" })
	if err := l2.Connect(ctx5(t)); err == nil {
		t.Fatal("plain ws accepted to a remote host")
	}
}

// A lost connection makes the link unreachable; Resume connects again and replays.
func TestLostLinkIsUnreachableUntilResume(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	r.e.line("w", "before", proto.KindGame)
	rec := &recorder{}
	l := r.link(t, rec, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "backlog", func() bool { return len(rec.lineSeqs("w")) == 1 })
	r.cut(t, "w")
	eventually(t, "unreachable", func() bool { return l.Info().State == StateUnreachable })
	if l.Info().Problem != ProblemConnectionLost {
		t.Fatalf("%+v", l.Info())
	}
	r.e.line("w", "while away", proto.KindGame)
	if err := l.Resume(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "replayed", func() bool { return len(rec.lineSeqs("w")) == 2 })
	if got := fmt.Sprint(rec.lineTexts("w")); got != "[before while away]" {
		t.Fatalf("%s", got)
	}
}

// An unreachable engine with AutoReconnect is retried until it answers.
func TestAutoReconnect(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	rec := &recorder{}
	l := r.link(t, rec, "operator", func(c *LinkConfig) { c.AutoReconnect = true })
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	r.cut(t, "w")
	eventually(t, "unreachable", func() bool { return l.Info().State == StateUnreachable })
	eventually(t, "attached again", func() bool { return l.Info().State == StateAttached })
}

// A plain SWP peer next to an ext.head one is served exactly as before and gets no head frames.
func TestPlainPeerUnchanged(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	r.e.on(func() { r.e.snap = ui.Snapshot{Trees: []ui.TreeSnapshot{}} })
	key, _ := authKey(t)
	ctx := ctx5(t)
	r.enrol(t, key, "", "")
	c, err := wire.Dial(ctx, r.url, wire.ClientOptions{Key: key, InsecureLoopback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, ok := ParseWelcome(c.WelcomeExt()); ok {
		t.Fatal("ext.head answered to a peer that did not offer it")
	}
	var n int
	r.e.on(func() { n = len(r.e.hub.List()) })
	if n != 0 {
		t.Fatal("a plain peer became a head")
	}
	r.e.on(func() { r.e.hub.Post(head.Message{Class: head.Reply, Payload: ui.Snapshot{}}) })
	if err := c.RawSend(ctx, TKey, map[string]any{"session": "w", "key": "^X"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if len(r.e.inputsCopy()) != 0 {
		t.Fatal("a plain peer's head.key reached the engine")
	}
	select {
	case ev := <-c.Events():
		if x, ok := ev.(wire.Ext); ok && strings.HasPrefix(x.T, "model.") {
			t.Fatalf("plain peer got %s", x.T)
		}
	default:
	}
	_ = context.Background
}
