// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/net"
)

// fakeMUSH answers commands the way a MUSH does: think echoes its argument, examine prints an
// object, @pemit me= echoes, everything else says Huh?. Output is queued and handed to the
// capturer (and to "the screen" when the capturer lets it through) by pump.
type fakeMUSH struct {
	t       *testing.T
	sent    []string
	out     []string
	shown   []string
	drop    func(cmd string) bool // the game loses this command (no answer)
	failOn  string                // Send fails for this command
	c       *Capturer
	timers  []*fakeTimer
	noThink bool
}

type fakeTimer struct {
	d       time.Duration
	fn      func()
	stopped bool
}

func newFakeMUSH(t *testing.T) *fakeMUSH {
	g := &fakeMUSH{t: t}
	g.c = NewCapturer(CapturerOptions{Send: g.send, After: func(d time.Duration, fn func()) func() {
		ft := &fakeTimer{d: d, fn: fn}
		g.timers = append(g.timers, ft)
		return func() { ft.stopped = true }
	}})
	return g
}

func (g *fakeMUSH) send(cmd string) error {
	if g.failOn != "" && cmd == g.failOn {
		return errors.New("write failed")
	}
	g.sent = append(g.sent, cmd)
	if g.drop != nil && g.drop(cmd) {
		return nil
	}
	switch {
	case strings.HasPrefix(cmd, "think ") && !g.noThink:
		g.out = append(g.out, strings.TrimPrefix(cmd, "think "))
	case strings.HasPrefix(cmd, "@pemit me="):
		g.out = append(g.out, strings.TrimPrefix(cmd, "@pemit me="))
	case strings.HasPrefix(cmd, "examine "):
		g.out = append(g.out, "Widget(#12)", "Type: THING Flags: ", "DESC: A widget.")
	case cmd == "@nop":
	default:
		g.out = append(g.out, "Huh?  (Type \"help\" for help.)")
	}
	return nil
}

// say queues an unrelated game line (a page, room chatter).
func (g *fakeMUSH) say(text string) { g.out = append(g.out, text) }

// pump delivers the queued game output through the capturer.
func (g *fakeMUSH) pump() {
	for len(g.out) > 0 {
		t := g.out[0]
		g.out = g.out[1:]
		if !g.c.Offer(line.Line{Spans: []line.Span{{Text: t}}}) {
			g.shown = append(g.shown, t)
		}
	}
}

// fire runs the live (not stopped) timers.
func (g *fakeMUSH) fire() {
	ts := g.timers
	g.timers = nil
	for _, ft := range ts {
		if !ft.stopped {
			ft.fn()
		}
	}
}

type result struct {
	lines []string
	err   error
	n     int
}

func (r *result) done(ls []line.Line, err error) {
	r.n++
	r.lines, r.err = CaptureTexts(ls), err
}

func TestCaptureExamine(t *testing.T) {
	g := newFakeMUSH(t)
	g.say("Bob pages: hi")
	var r result
	g.c.Capture([]string{"examine #12"}, CaptureOptions{Token: "SQUATCAP-t1"}, r.done)
	g.pump()
	if r.n != 1 || r.err != nil {
		t.Fatalf("done %d times, err %v", r.n, r.err)
	}
	if want := []string{"Widget(#12)", "Type: THING Flags: ", "DESC: A widget."}; !slices.Equal(r.lines, want) {
		t.Fatalf("lines %q", r.lines)
	}
	if want := []string{"think SQUATCAP-t1-BEGIN", "examine #12", "think SQUATCAP-t1-END"}; !slices.Equal(g.sent, want) {
		t.Fatalf("sent %q", g.sent)
	}
	if !slices.Equal(g.shown, []string{"Bob pages: hi"}) {
		t.Fatalf("shown %q (the capture must not display, chatter before it must)", g.shown)
	}
	if g.c.Busy() {
		t.Fatal("still busy")
	}
	if !g.timers[0].stopped {
		t.Fatal("the timeout was not stopped")
	}
}

func TestCaptureAcceptLetsChatterThrough(t *testing.T) {
	g := newFakeMUSH(t)
	var r result
	g.c.Capture([]string{"examine #12"}, CaptureOptions{Accept: `^(Widget|Type|DESC)`}, r.done)
	// a page arrives in the middle of the answer
	g.out = slices.Insert(g.out, 2, "Bob pages: are you there?")
	g.pump()
	if r.err != nil || len(r.lines) != 3 {
		t.Fatalf("lines %q err %v", r.lines, r.err)
	}
	if !slices.Equal(g.shown, []string{"Bob pages: are you there?"}) {
		t.Fatalf("shown %q", g.shown)
	}
}

func TestCaptureFIFO(t *testing.T) {
	g := newFakeMUSH(t)
	var a, b result
	g.c.Capture([]string{"examine #1"}, CaptureOptions{Token: "SQUATCAP-a"}, a.done)
	g.c.Capture([]string{"@nop"}, CaptureOptions{Token: "SQUATCAP-b"}, b.done)
	if len(g.sent) != 3 {
		t.Fatalf("the second capture went out before the first finished: %q", g.sent)
	}
	g.pump()
	if a.n != 1 || a.err != nil || len(a.lines) != 3 {
		t.Fatalf("first: %+v", a)
	}
	if b.n != 1 || b.err != nil || len(b.lines) != 0 {
		t.Fatalf("second: %+v", b)
	}
	if want := []string{"think SQUATCAP-a-BEGIN", "examine #1", "think SQUATCAP-a-END",
		"think SQUATCAP-b-BEGIN", "@nop", "think SQUATCAP-b-END"}; !slices.Equal(g.sent, want) {
		t.Fatalf("sent %q", g.sent)
	}
	if len(g.shown) != 0 {
		t.Fatalf("shown %q", g.shown)
	}
}

func TestCaptureTimeoutSwallowsLateMarkers(t *testing.T) {
	g := newFakeMUSH(t)
	g.drop = func(cmd string) bool { return strings.HasSuffix(cmd, "-END") }
	var a, b result
	g.c.Capture([]string{"examine #1"}, CaptureOptions{Token: "SQUATCAP-slow", Timeout: time.Second}, a.done)
	g.c.Capture([]string{"@nop"}, CaptureOptions{Token: "SQUATCAP-next"}, b.done)
	g.pump()
	if a.n != 0 {
		t.Fatal("finished without its END")
	}
	if g.timers[0].d != time.Second {
		t.Fatalf("timeout %v", g.timers[0].d)
	}
	g.drop = nil
	g.fire()
	if a.n != 1 || !errors.Is(a.err, ErrCaptureTimeout) || len(a.lines) != 0 {
		t.Fatalf("first: %+v", a)
	}
	// the next capture started; the slow one's END shows up late and is swallowed
	g.say("SQUATCAP-slow-END")
	g.pump()
	if b.n != 1 || b.err != nil {
		t.Fatalf("second: %+v", b)
	}
	g.say("SQUATCAP-slow-END")
	g.say("an ordinary line")
	g.pump()
	if !slices.Equal(g.shown, []string{"an ordinary line"}) {
		t.Fatalf("shown %q", g.shown)
	}
}

func TestCaptureEndFailsAll(t *testing.T) {
	g := newFakeMUSH(t)
	var a, b, c result
	g.c.Capture([]string{"examine #1"}, CaptureOptions{}, a.done)
	g.c.Capture([]string{"examine #2"}, CaptureOptions{}, b.done)
	g.c.End()
	g.c.Capture([]string{"examine #3"}, CaptureOptions{}, c.done)
	for i, r := range []result{a, b, c} {
		if r.n != 1 || !errors.Is(r.err, ErrCaptureEnded) {
			t.Fatalf("capture %d: %+v", i, r)
		}
	}
	if len(g.sent) != 3 {
		t.Fatalf("sent %q", g.sent)
	}
	g.c.Reset()
	var d result
	g.c.Capture([]string{"@nop"}, CaptureOptions{}, d.done)
	g.out = nil
	g.c.End()
	if !errors.Is(d.err, ErrCaptureEnded) {
		t.Fatalf("after reset: %+v", d)
	}
}

func TestCaptureInputErrors(t *testing.T) {
	g := newFakeMUSH(t)
	for _, tc := range []struct {
		cmds []string
		o    CaptureOptions
	}{
		{[]string{"examine #1\n@destroy me"}, CaptureOptions{}},
		{[]string{"x\x00"}, CaptureOptions{}},
		{nil, CaptureOptions{Marker: "think\r%s"}},
		{nil, CaptureOptions{Marker: "think %s %s"}},
		{nil, CaptureOptions{Token: "nope"}},
		{nil, CaptureOptions{Token: "SQUATCAP-a;b"}},
		{nil, CaptureOptions{Accept: "("}},
		{make([]string, MaxCaptureCommands+1), CaptureOptions{}},
	} {
		var r result
		g.c.Capture(tc.cmds, tc.o, r.done)
		if r.n != 1 || !errors.Is(r.err, ErrCaptureInput) {
			t.Errorf("%q %+v: %+v", tc.cmds, tc.o, r)
		}
	}
	if len(g.sent) != 0 || g.c.Busy() {
		t.Fatalf("sent %q", g.sent)
	}
}

func TestCaptureVisibleAndMarkers(t *testing.T) {
	g := newFakeMUSH(t)
	g.noThink = true
	if err := g.c.SetMarker("@pemit me=%s"); err != nil {
		t.Fatal(err)
	}
	var r result
	g.c.Capture([]string{"examine #12"}, CaptureOptions{Visible: true, Token: "SQUATCAP-v"}, r.done)
	g.pump()
	if r.err != nil || len(r.lines) != 3 {
		t.Fatalf("%+v", r)
	}
	if g.sent[0] != "@pemit me=SQUATCAP-v-BEGIN" {
		t.Fatalf("marker %q", g.sent[0])
	}
	if len(g.shown) != 3 || g.shown[0] != "Widget(#12)" {
		t.Fatalf("visible capture shown %q (markers must still be swallowed)", g.shown)
	}
	for _, tc := range []struct{ tmpl, want string }{
		{"say", "say T"}, {"@pemit me=", "@pemit me=T"}, {"@emit [ansi(h,%s)]", "@emit [ansi(h,T)]"},
	} {
		if got := markerLine(tc.tmpl, "T"); got != tc.want {
			t.Errorf("%q: %q", tc.tmpl, got)
		}
	}
	_ = g.c.SetMarker("")
	if g.c.Marker() != DefaultCaptureMarker {
		t.Fatal(g.c.Marker())
	}
}

func TestCaptureSendFailure(t *testing.T) {
	g := newFakeMUSH(t)
	g.failOn = "examine #1"
	var a, b result
	g.c.Capture([]string{"examine #1"}, CaptureOptions{Token: "SQUATCAP-f"}, a.done)
	g.failOn = ""
	g.c.Capture([]string{"@nop"}, CaptureOptions{}, b.done)
	g.pump()
	if a.n != 1 || a.err == nil || a.err.Error() != "write failed" {
		t.Fatalf("first: %+v", a)
	}
	if b.n != 1 || b.err != nil {
		t.Fatalf("second: %+v", b)
	}
	if len(g.shown) != 0 {
		t.Fatalf("the failed capture's BEGIN echo must be swallowed: %q", g.shown)
	}
}

func TestCapturePromptsAndIdlePassThrough(t *testing.T) {
	g := newFakeMUSH(t)
	if g.c.Offer(line.Line{Spans: []line.Span{{Text: "SQUATCAP-x-BEGIN"}}}) {
		t.Fatal("an idle capturer took a line")
	}
	var r result
	g.c.Capture([]string{"examine #1"}, CaptureOptions{}, r.done)
	if g.c.Offer(line.Line{Prompt: true, Spans: []line.Span{{Text: "> "}}}) {
		t.Fatal("a prompt was captured")
	}
}

// fakeConn is a Conn whose writes go to a channel.
type fakeConn struct {
	ev    chan net.Event
	lines chan string
}

func (f *fakeConn) Events() <-chan net.Event            { return f.ev }
func (f *fakeConn) SendLine(text string) error          { f.lines <- text; return nil }
func (f *fakeConn) Write(string) error                  { return nil }
func (f *fakeConn) SendProto(string, string, any) error { return nil }
func (f *fakeConn) RequestEcho(bool)                    {}
func (f *fakeConn) Resize(int, int)                     {}
func (f *fakeConn) Close() error                        { return nil }

func TestSessionCapture(t *testing.T) {
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	m := NewManager(l, nil, Options{})
	fc := &fakeConn{ev: make(chan net.Event), lines: make(chan string, 16)}
	s, err := m.Adopt("w", fc)
	if err != nil {
		t.Fatal(err)
	}
	var r result
	s.Capture([]string{"examine #1"}, CaptureOptions{Token: "SQUATCAP-s"}, r.done)
	var sent []string
	for range 3 {
		select {
		case x := <-fc.lines:
			sent = append(sent, x)
		case <-time.After(2 * time.Second):
			t.Fatalf("sent only %q", sent)
		}
	}
	if sent[1] != "examine #1" {
		t.Fatalf("%q", sent)
	}
	c := s.Captures()
	for _, x := range []string{"SQUATCAP-s-BEGIN", "Widget(#1)", "SQUATCAP-s-END"} {
		if !c.Offer(line.Line{Spans: []line.Span{{Text: x}}}) {
			t.Fatalf("%q not taken", x)
		}
	}
	if r.n != 1 || r.err != nil || !slices.Equal(r.lines, []string{"Widget(#1)"}) {
		t.Fatalf("%+v", r)
	}
	var q result
	s.Capture([]string{"examine #2"}, CaptureOptions{}, q.done)
	s.Disconnect("bye")
	if q.n != 1 || !errors.Is(q.err, ErrCaptureEnded) {
		t.Fatalf("after disconnect: %+v", q)
	}
	var z result
	s.Capture(nil, CaptureOptions{}, z.done)
	if !errors.Is(z.err, ErrNotConnected) {
		t.Fatalf("closed session: %+v", z)
	}
	m.Close()
}
