// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A new world with no kind chosen is tried with TLS first; a refused certificate stops there.
func TestDetectNewWorld(t *testing.T) {
	detectLoopback = true
	t.Cleanup(func() { detectLoopback = false })
	cert := selfSigned(t)
	for _, trusted := range []bool{true, false} {
		p, port := newAutoPort(t, "silent", &cert)
		e, r := newEngine(t)
		autoCert(t, e, port, cert, trusted)
		e.Head().SendLine("", "/connect 127.0.0.1 "+strconv.Itoa(port))
		if trusted {
			eventually(t, r, "greeting", func() bool { return r.has("Welcome, securely") })
			eventually(t, r, "kind", func() bool { return r.has("Connection: TLS (encrypted).") })
		} else {
			eventually(t, r, "refusal", func() bool { return len(r.named("tls-refused")) == 1 })
		}
		if p.conns.Load() != 1 {
			t.Fatalf("trusted %v: conns %d", trusted, p.conns.Load())
		}
	}
}

// wsGame is a game that speaks only WebSocket, on a plain HTTP port.
func wsGame(t *testing.T) int {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"telnet"}})
		if err != nil {
			return
		}
		c.Write(r.Context(), websocket.MessageBinary, []byte("Welcome over a socket\r\n"))
		for {
			if _, _, err := c.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().(*net.TCPAddr).Port
}

func TestDetectWebSocket(t *testing.T) {
	shortSilence(t, 150*time.Millisecond)
	port := wsGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("Welcome over a socket") })
	eventually(t, r, "kind", func() bool { return r.has("Connection: WebSocket, not encrypted.") })
	if in := sessionInfo(t, e, "auto"); in.Transport != KindWS || in.State != "connected" {
		t.Fatalf("%+v", in)
	}
}

// A declared TLS endpoint that does not answer is not replaced by plain for a world reached encrypted before.
func TestRouteNoDowngrade(t *testing.T) {
	g := newFakeGame(t)
	bad := closedPort(t)
	e, r := newEngine(t)
	_, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port(), Route: &Route{Host: "127.0.0.1", Port: g.port(),
		Endpoints: []Endpoint{{Kind: KindPlain}, {Kind: KindTLS, Port: bad}}, Secure: true}})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "why", func() bool { return r.has("Not connecting without encryption") })
	eventually(t, r, "ended", func() bool { return sessionInfo(t, e, "w").State == "ended" })
	if r.has("Welcome to the") {
		t.Fatal("fell back")
	}
}

// A port advertised by MSSP is remembered once its certificate is accepted.
func TestOfferedTLS(t *testing.T) {
	cert := selfSigned(t)
	_, port := newAutoPort(t, "silent", &cert)
	for _, trusted := range []bool{true, false} {
		g := newFakeGame(t)
		e, r := newEngine(t)
		var offered int
		e.SetConnectionSaver(func(n ConnectionNote) (bool, error) { offered += n.OfferedTLS; return true, nil })
		autoCert(t, e, port, cert, trusted)
		if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port()}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "greeting", func() bool { return r.has("Welcome to the") })
		_ = e.Do(func() { e.offeredTLS(e.sessions["w"], strconv.Itoa(port)) })
		want := "also offers TLS on port " + strconv.Itoa(port)
		if !trusted {
			want = "certificate was refused"
		}
		eventually(t, r, want, func() bool { return r.has(want) })
		_ = e.Do(func() {
			if (offered == port) != trusted || strings.Contains(want, "offers") != trusted {
				t.Errorf("trusted %v: offered %d", trusted, offered)
			}
		})
	}
}

// /connect takes a pasted address.
func TestConnectPastedAddress(t *testing.T) {
	port := wsGame(t)
	e, r := newEngine(t)
	e.Head().SendLine("", "/connect ws://127.0.0.1:"+strconv.Itoa(port))
	eventually(t, r, "greeting", func() bool { return r.has("Welcome over a socket") })
	eventually(t, r, "kind", func() bool { return r.has("Connection: WebSocket, not encrypted.") })
}
