// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
	"testing"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/nettest"
	"github.com/waypointmu/waypointmu/net/telnet"
)

// onLoop runs fn on the loop and returns its error on the test goroutine. fn must not call
// t.Fatal: that would end the loop goroutine.
func onLoop(t *testing.T, l *core.Loop, fn func() error) error {
	t.Helper()
	var err error
	if e := l.Do(context.Background(), func() { err = fn() }); e != nil {
		t.Fatal(e)
	}
	return err
}

// gnextHandshake is the GMCP handshake of a session with the GNext features: the server turns GMCP
// on and the client answers with Core.Hello and the features in Core.Supports.Set.
func gnextHandshake(t *testing.T, srv *nettest.Server) {
	t.Helper()
	srv.Send(nettest.IAC(telnet.WILL, telnet.OptGMCP))
	srv.Expect(nettest.IAC(telnet.DO, telnet.OptGMCP),
		nettest.SB(telnet.OptGMCP, []byte(`Core.Hello {"client":"wpmu","version":"0.1"}`)...),
		nettest.SB(telnet.OptGMCP, []byte(`Core.Supports.Set ["Char 1","Room 1","Comm 1","Core 1","Group 1","Client.Media 1","GNext 1"]`)...))
}

// gnextWelcome sends a GNext.Core.Welcome and expects the client's GNext.Core.Client.
func gnextWelcome(srv *nettest.Server) {
	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`GNext.Core.Welcome {"edition":1,"limits":{"max_subs":10}}`)...))
	srv.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Core.Client {"classes":["text"],"unsupported":["GNext.Package.Upload","GNext.Frame","GNext.Sound"]}`)...))
}

// newGNextManager returns a manager on g whose one world dials fake servers, one per connection,
// on the channel it returns.
func newGNextManager(t *testing.T, l *core.Loop, g *gmcp.State, r *recorder) (*Manager, chan *nettest.Server) {
	srvc := make(chan *nettest.Server, 2)
	dial := func(ctx context.Context, world string) (Conn, error) {
		rw, srv := nettest.Pair(t)
		srvc <- srv
		return net.NewConn(rw, net.Options{}), nil
	}
	o := r.opts()
	o.GMCP = g
	var m *Manager
	if err := onLoop(t, l, func() error { m = NewManager(l, dial, o); return nil }); err != nil {
		t.Fatal(err)
	}
	return m, srvc
}

// TestSessionGNextWelcomeAndSubscribe runs the GNext client on a real session: the handshake
// advertises GNext, a Welcome from the fake server attaches the client, and a Subscribe round trip
// goes out through the session and comes back through gmcp.State.Feed to the client's document.
func TestSessionGNextWelcomeAndSubscribe(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	g := gmcp.New(gmcp.Options{Client: "wpmu", Version: "0.1", Emitter: &gmcpEvents{}})
	g.RegisterSupports("engine", gmcp.DefaultSupports...)
	var r recorder
	m, srvc := newGNextManager(t, l, g, &r)
	var id string
	onLoop(t, l, func() error {
		s, err := m.Connect("nexus")
		if err == nil {
			id = string(s.ID())
		}
		return err
	})
	srv := <-srvc
	gnextHandshake(t, srv)

	gnextWelcome(srv)
	if err := onLoop(t, l, func() error {
		if _, ok := m.GNext().Welcome(id); !ok {
			return errors.New("the Welcome did not attach the GNext client")
		}
		return m.GNext().Subscribe(id, gnext.SubReq{Pkg: "Space.Shields", RateMS: 500})
	}); err != nil {
		t.Fatal(err)
	}
	srv.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500}]}`)...))

	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribed {"subs":[{"pkg":"Space.Shields","rate_ms":500,"source":"client","ok":true}]}`)...))
	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`Space.Shields {"f":{"hp":40}}`)...))
	waitFor(t, "the subscription and its data", func() bool {
		ok := onLoop(t, l, func() error {
			if _, doc := m.GNext().Doc(id, "Space.Shields"); !doc || len(m.GNext().Subscribed(id)) != 1 {
				return errors.New("not yet")
			}
			return nil
		})
		return ok == nil
	})
	onLoop(t, l, func() error { m.Close(); return nil })
	srv.Close()
}

// dropAndReconnect ends the session of world (its connection drops) and connects the world again.
// It returns the new session's fake server, after its GMCP handshake and GNext welcome.
func dropAndReconnect(t *testing.T, l *core.Loop, m *Manager, ev *gmcpEvents, srv *nettest.Server, srvc chan *nettest.Server, first string) *nettest.Server {
	t.Helper()
	srv.Close()
	waitFor(t, "the first session to end", func() bool { return ev.has(gmcp.EventDisabled) })
	if err := onLoop(t, l, func() error {
		if _, ok := m.GNext().Welcome(first); ok {
			return errors.New("the ended session kept its welcome")
		}
		_, err := m.Connect("nexus")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	srv2 := <-srvc
	gnextHandshake(t, srv2)
	gnextWelcome(srv2)
	return srv2
}

// TestSessionGNextReconnectRestoresWanted is the reconnect rule of SPEC.2 section 2.3.1 rules 2 and 3 on
// the engine's path. A dropped session ends its GNext state, and a new session starts with no
// subscriptions. The Manager keeps the wanted set per world, so the new session's Welcome sends the
// same Subscribe again, and the data arrives on the new session.
func TestSessionGNextReconnectRestoresWanted(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	ev := &gmcpEvents{}
	g := gmcp.New(gmcp.Options{Client: "wpmu", Version: "0.1", Emitter: ev})
	g.RegisterSupports("engine", gmcp.DefaultSupports...)
	var r recorder
	m, srvc := newGNextManager(t, l, g, &r)
	var first string
	onLoop(t, l, func() error {
		s, err := m.Connect("nexus")
		if err == nil {
			first = string(s.ID())
		}
		return err
	})
	srv := <-srvc
	gnextHandshake(t, srv)
	gnextWelcome(srv)
	if err := onLoop(t, l, func() error {
		return m.GNext().Subscribe(first, gnext.SubReq{Pkg: "Space.Shields", RateMS: 500})
	}); err != nil {
		t.Fatal(err)
	}
	srv.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500}]}`)...))
	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribed {"subs":[{"pkg":"Space.Shields","rate_ms":500,"source":"client","ok":true}]}`)...))
	waitFor(t, "the first subscription", func() bool {
		return onLoop(t, l, func() error {
			if len(m.GNext().Subscribed(first)) != 1 {
				return errors.New("not yet")
			}
			return nil
		}) == nil
	})

	srv2 := dropAndReconnect(t, l, m, ev, srv, srvc, first)
	// The new session's welcome sends the wanted subscription again, after Core.Client.
	srv2.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500}]}`)...))
	srv2.Send(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribed {"subs":[{"pkg":"Space.Shields","rate_ms":500,"source":"client","ok":true}]}`)...))
	srv2.Send(nettest.SB(telnet.OptGMCP, []byte(`Space.Shields {"f":{"hp":12}}`)...))
	var second string
	waitFor(t, "the restored subscription and its data on the new session", func() bool {
		return onLoop(t, l, func() error {
			s, ok := m.ByWorld("nexus")
			if !ok || string(s.ID()) == first {
				return errors.New("no new session")
			}
			second = string(s.ID())
			if _, doc := m.GNext().Doc(second, "Space.Shields"); !doc || len(m.GNext().Subscribed(second)) != 1 {
				return errors.New("not yet")
			}
			return nil
		}) == nil
	})
	onLoop(t, l, func() error { m.Close(); return nil })
	srv2.Close()
}

// TestSessionGNextRefusedNotRestored: a package the server refused (ok:false in GNext.Subscribed)
// leaves the wanted set, so a reconnect sends only the packages that were accepted.
func TestSessionGNextRefusedNotRestored(t *testing.T) {
	l, stop := runLoop(t)
	defer stop()
	ev := &gmcpEvents{}
	g := gmcp.New(gmcp.Options{Client: "wpmu", Version: "0.1", Emitter: ev})
	g.RegisterSupports("engine", gmcp.DefaultSupports...)
	var r recorder
	m, srvc := newGNextManager(t, l, g, &r)
	var first string
	onLoop(t, l, func() error {
		s, err := m.Connect("nexus")
		if err == nil {
			first = string(s.ID())
		}
		return err
	})
	srv := <-srvc
	gnextHandshake(t, srv)
	gnextWelcome(srv)
	if err := onLoop(t, l, func() error {
		return m.GNext().Subscribe(first,
			gnext.SubReq{Pkg: "Space.Shields", RateMS: 500},
			gnext.SubReq{Pkg: "Space.Crew", RateMS: 500})
	}); err != nil {
		t.Fatal(err)
	}
	srv.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500},{"pkg":"Space.Crew","rate_ms":500}]}`)...))
	srv.Send(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribed {"subs":[{"pkg":"Space.Shields","rate_ms":500,"source":"client","ok":true},{"pkg":"Space.Crew","rate_ms":500,"source":"client","ok":false,"err":"no_such_package"}]}`)...))
	waitFor(t, "the subscription answer", func() bool {
		return onLoop(t, l, func() error {
			if len(m.GNext().Subscribed(first)) != 1 {
				return errors.New("not yet")
			}
			return nil
		}) == nil
	})

	srv2 := dropAndReconnect(t, l, m, ev, srv, srvc, first)
	// Only the accepted package is sent again.
	srv2.Expect(nettest.SB(telnet.OptGMCP, []byte(`GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500}]}`)...))
	srv2.Close()
	onLoop(t, l, func() error { m.Close(); return nil })
}
