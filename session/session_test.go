// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/nettest"
	"github.com/waypointmu/waypointmu/net/telnet"
)

func TestWriterOrderFlushAndOverflow(t *testing.T) {
	gate := make(chan struct{})
	var mu sync.Mutex
	var got []int
	w := NewWriter(3, nil)
	if err := w.Do(func() error { <-gate; return nil }); err != nil { // holds the goroutine
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond) // let the goroutine take the blocking job
	for i := 1; i <= 3; i++ {
		i := i
		if err := w.Do(func() error { mu.Lock(); got = append(got, i); mu.Unlock(); return nil }); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	if err := w.Do(func() error { return nil }); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("over the cap: got %v, want ErrQueueFull", err)
	}
	close(gate)
	if err := w.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("order %v", got)
	}
	mu.Unlock()
	w.Close()
	if err := w.Do(func() error { return nil }); !errors.Is(err, ErrWriterClosed) {
		t.Fatalf("after close: %v", err)
	}
}

func TestWriterReportsErrors(t *testing.T) {
	errs := make(chan error, 1)
	w := NewWriter(4, func(err error) { errs <- err })
	w.Do(func() error { return errors.New("boom") })
	select {
	case err := <-errs:
		if err.Error() != "boom" {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("error not reported")
	}
	w.Close()
}

// fakeSource is an EventSource the test feeds by hand.
type fakeSource struct{ ch chan net.Event }

func (f fakeSource) Events() <-chan net.Event { return f.ch }

func TestPumpBackpressureAndPaused(t *testing.T) {
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	src := fakeSource{ch: make(chan net.Event)}
	var got []string
	done := make(chan struct{})
	p := StartPump(l, 1, src, 2, func(b []net.Event) {
		for _, e := range b {
			got = append(got, string(e.(net.Text).Data))
		}
	}, done)
	// the inbox holds its cap (2) after "b": the reader then waits for the loop, so "c" is not taken
	src.ch <- net.Text{Data: []byte("a")}
	src.ch <- net.Text{Data: []byte("b")}
	third := make(chan struct{})
	go func() { src.ch <- net.Text{Data: []byte("c")}; close(third) }()
	select {
	case <-third:
		t.Fatal("the reader kept reading over the inbox cap")
	case <-time.After(50 * time.Millisecond):
	}
	l.RunUntilIdle() // the loop takes a and b; the reader reads on
	select {
	case <-third:
	case <-time.After(time.Second):
		t.Fatal("the reader did not resume after the loop drained the inbox")
	}
	src.ch <- net.Text{Data: []byte("d")} // c and d fill the inbox again
	l.RunUntilIdle()
	src.ch <- net.Paused{}
	select {
	case <-p.Paused():
	case <-time.After(time.Second):
		t.Fatal("Paused not signalled")
	}
	p.Flush()
	l.RunUntilIdle()
	if strings.Join(got, "") != "abcd" {
		t.Fatalf("delivered %q", got)
	}
	close(src.ch)
	close(done)
	l.Close()
}

type recorder struct {
	mu     sync.Mutex
	events []string
	states []string
}

func (r *recorder) opts() Options {
	return Options{
		OnEvent: func(s *Session, ev net.Event) {
			r.mu.Lock()
			defer r.mu.Unlock()
			switch e := ev.(type) {
			case net.Text:
				r.events = append(r.events, "text:"+string(e.Data))
			case net.Closed:
				r.events = append(r.events, "closed")
			case net.OptionChange:
				r.events = append(r.events, "option")
			}
		},
		OnState: func(s *Session, st State, reason string) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.states = append(r.states, st.String()+":"+reason)
		},
	}
}

func (r *recorder) has(prefix string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range append(append([]string(nil), r.events...), r.states...) {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

func runLoop(t *testing.T) (*core.Loop, func()) {
	l := core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	return l, func() { l.Close(); cancel(); <-done }
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSessionConnectSendReceiveClose(t *testing.T) {
	before := runtime.NumGoroutine()
	l, stop := runLoop(t)
	srvc := make(chan *nettest.Server, 1)
	dial := func(ctx context.Context, world string) (Conn, error) {
		rw, srv := nettest.Pair(t)
		srvc <- srv
		return net.NewConn(rw, net.Options{}), nil
	}
	var r recorder
	var m *Manager
	l.Do(context.Background(), func() { m = NewManager(l, dial, r.opts()) })
	var s *Session
	l.Do(context.Background(), func() {
		var err error
		if s, err = m.Connect("nexus"); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Connect("nexus"); !errors.Is(err, ErrExists) {
			t.Fatalf("second connect: %v", err)
		}
	})
	srv := <-srvc
	waitFor(t, "connected", func() bool { return r.has("connected") })
	l.Do(context.Background(), func() {
		if err := s.Send("look"); err != nil {
			t.Fatal(err)
		}
		if err := s.RequestEcho(false); err != nil { // /localecho off: IAC DO ECHO, after the text
			t.Fatal(err)
		}
	})
	srv.Expect([]byte("look\r\n"), nettest.IAC(telnet.DO, telnet.OptEcho))
	srv.Send([]byte("You see a room.\r\n"))
	waitFor(t, "text", func() bool { return r.has("text:You see a room.") })
	srv.Close()
	waitFor(t, "closed", func() bool { return r.has("closed:remote closed") && r.has("closed") })
	l.Do(context.Background(), func() {
		if s.State() != Closed {
			t.Fatalf("state %v", s.State())
		}
		if err := s.Send("x"); !errors.Is(err, ErrNotConnected) {
			t.Fatalf("send after close: %v", err)
		}
		m.Forget(s.ID())
		if len(m.List()) != 0 {
			t.Fatal("forget kept the session")
		}
		m.Close()
	})
	stop()
	waitFor(t, "goroutines to end", func() bool { return runtime.NumGoroutine() <= before+1 })
}

func TestSessionDialFailureAndDisconnectWhileDialling(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	release := make(chan struct{})
	dial := func(ctx context.Context, world string) (Conn, error) {
		if world == "bad" {
			return nil, errors.New("no route")
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, ctx.Err()
	}
	var r recorder
	var m *Manager
	var slow *Session
	l.Do(context.Background(), func() {
		m = NewManager(l, dial, r.opts())
		m.Connect("bad")
		slow, _ = m.Connect("slow")
	})
	waitFor(t, "dial failure", func() bool { return r.has("closed:connect failed: no route") })
	l.Do(context.Background(), func() { slow.Disconnect("user /dc") })
	waitFor(t, "disconnect", func() bool { return r.has("closed:user /dc") })
	close(release)
	l.Do(context.Background(), func() { m.Close() })
}

type gmcpEvents struct {
	mu  sync.Mutex
	got []string
}

func (g *gmcpEvents) Emit(session, name string, args ...any) {
	g.mu.Lock()
	g.got = append(g.got, name)
	g.mu.Unlock()
}

func (g *gmcpEvents) has(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Contains(g.got, name)
}

// The GMCP layer rides on the session: the option turning on sends Core.Hello and Core.Supports.Set
// (exactly the bytes the telnet layer used to send itself), messages are merged and raise events.
func TestSessionGMCP(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	srvc := make(chan *nettest.Server, 1)
	dial := func(ctx context.Context, world string) (Conn, error) {
		rw, srv := nettest.Pair(t)
		srvc <- srv
		return net.NewConn(rw, net.Options{}), nil
	}
	ev := &gmcpEvents{}
	g := gmcp.New(gmcp.Options{Client: "wpmu", Version: "0.1", Emitter: ev})
	g.RegisterSupports("engine", gmcp.DefaultSupports...)
	var r recorder
	o := r.opts()
	o.GMCP = g
	var m *Manager
	var s *Session
	l.Do(context.Background(), func() {
		m = NewManager(l, dial, o)
		var err error
		if s, err = m.Connect("nexus"); err != nil {
			t.Fatal(err)
		}
		if err := g.AddSupportsAs(string(s.ID()), "cmcp", gmcp.CobraGate); err != nil {
			t.Fatal(err)
		}
	})
	srv := <-srvc
	srv.Send(nettest.IAC(telnet.WILL, telnet.OptGMCP))
	srv.Expect(nettest.IAC(telnet.DO, telnet.OptGMCP),
		nettest.SB(telnet.OptGMCP, []byte(`Core.Hello {"client":"wpmu","version":"0.1"}`)...),
		nettest.SB(telnet.OptGMCP, []byte(`Core.Supports.Set ["Char 1","Room 1","Comm 1","Core 1","Group 1","Client.Media 1","Cobra 2","GNext.Core 1","GNext.Cmd 1","GNext.Subscribe 1"]`)...))
	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`Char.Vitals {"hp":10}`)...))
	waitFor(t, "gmcp event", func() bool { return ev.has("gmcp.Char.Vitals") })
	l.Do(context.Background(), func() {
		hp, err := gmcp.Typed[int](g, string(s.ID()), "Char.Vitals.hp")
		if err != nil || hp != 10 {
			t.Fatalf("hp %v %v", hp, err)
		}
		if err := g.Send(string(s.ID()), "Char.Vitals.Get", nil); err != nil {
			t.Fatal(err)
		}
	})
	srv.Expect(nettest.SB(telnet.OptGMCP, []byte("Char.Vitals.Get")...))
	srv.Close()
	waitFor(t, "disabled", func() bool { return ev.has(gmcp.EventDisabled) })
	l.Do(context.Background(), func() { m.Close() })
}

// A session renamed while connected keeps its connection: it sends and receives under the new name.
func TestSessionRenameWhileConnected(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	var mu sync.Mutex
	srvs := map[string]*nettest.Server{}
	dial := func(ctx context.Context, world string) (Conn, error) {
		rw, srv := nettest.Pair(t)
		mu.Lock()
		srvs[world] = srv
		mu.Unlock()
		return net.NewConn(rw, net.Options{}), nil
	}
	var r recorder
	var m *Manager
	var s *Session
	l.Do(context.Background(), func() {
		m = NewManager(l, dial, r.opts())
		s, _ = m.Connect("old")
		m.Connect("other")
	})
	waitFor(t, "connected", func() bool { mu.Lock(); defer mu.Unlock(); return len(srvs) == 2 && r.has("connected") })
	waitFor(t, "old connected", func() bool {
		var st State
		l.Do(context.Background(), func() { st = s.State() })
		return st == Connected
	})
	mu.Lock()
	srv := srvs["old"]
	mu.Unlock()
	l.Do(context.Background(), func() {
		if err := m.Rename("old", "other"); !errors.Is(err, ErrExists) {
			t.Fatalf("rename onto a live session: %v", err)
		}
		if err := m.Rename("old", "new"); err != nil {
			t.Fatal(err)
		}
		if got, ok := m.ByWorld("new"); !ok || got != s || s.World() != "new" {
			t.Fatal("the session did not follow the rename")
		}
		if _, ok := m.ByWorld("old"); ok {
			t.Fatal("the old name kept the session")
		}
		if err := s.Send("look"); err != nil {
			t.Fatal(err)
		}
	})
	srv.Expect([]byte("look\r\n"))
	srv.Send([]byte("still here\r\n"))
	waitFor(t, "text", func() bool { return r.has("text:still here") })
	l.Do(context.Background(), func() { m.Close() })
}
