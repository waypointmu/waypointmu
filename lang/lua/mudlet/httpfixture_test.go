// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// The spec harness's network: the fake host implements lang/lua.HTTPHost over a real fetch.Gate
// (perm, the world's http rule, a network worker), and the specs that talk to Mudlet's fixture
// server (CI/http-fixture-server.py) get one written in Go that answers the same way, on an
// ephemeral loopback port, passed in MUDLET_TEST_HTTP_PORT. The world allows plain http here, as
// a world does for a game on the player's own computer (devHttp).

// httpFixtureSpecs are the spec files that are given the fixture server's port. The media specs
// (Media, MSP, Telnet's Client.GUI offers) also use it once media downloads exist.
var httpFixtureSpecs = map[string]bool{"Networking_spec.lua": true}

// fixtureBody is CI/http-fixtures/fixture.txt.
const fixtureBody = "Mudlet self-test HTTP fixture.\n"

// startHTTPFixture serves what CI/http-fixture-server.py serves: /fixture.txt, /echo (any verb:
// the method, path, headers and body back), /media/*.wav (10 s of silence), 404 otherwise; every
// response carries X-Mudlet-Fixture: 1 and the mudlet-fixture=1 cookie.
func startHTTPFixture(t testing.TB) (port string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Mudlet-Fixture", "1")
		w.Header().Add("Set-Cookie", "mudlet-fixture=1; Path=/")
		p := r.URL.RequestURI()
		echo := p == "/echo" || strings.HasPrefix(p, "/echo/") || strings.HasPrefix(p, "/echo?")
		switch {
		case echo && r.Method != http.MethodHead:
			body, _ := io.ReadAll(r.Body)
			lines := []string{"method=" + r.Method, "path=" + p}
			if r.Host != "" {
				lines = append(lines, "header:host="+r.Host)
			}
			for k, vs := range r.Header {
				for _, v := range vs {
					lines = append(lines, "header:"+strings.ToLower(k)+"="+v)
				}
			}
			if r.ContentLength > 0 && r.Header.Get("Content-Length") == "" {
				lines = append(lines, fmt.Sprintf("header:content-length=%d", r.ContentLength))
			}
			lines = append(lines, "body="+string(body))
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			io.WriteString(w, strings.Join(lines, "\n"))
		case r.Method == http.MethodGet && strings.HasPrefix(p, "/media/") && strings.HasSuffix(p, ".wav"):
			w.Header().Set("Content-Type", "audio/wav")
			w.Write(silentWAV(10))
		case (r.Method == http.MethodGet || r.Method == http.MethodHead) && p == "/fixture.txt":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", fmt.Sprint(len(fixtureBody)))
			if r.Method == http.MethodGet {
				io.WriteString(w, fixtureBody)
			}
		case r.Method == http.MethodGet || r.Method == http.MethodHead:
			http.Error(w, "File not found", http.StatusNotFound)
		default:
			http.Error(w, "only /echo answers this method", http.StatusNotFound)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { _ = srv.Close() })
	return fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
}

// silentWAV is CI/http-fixture-server.py's silent_wav: 8 bit 8 kHz mono silence.
func silentWAV(seconds int) []byte {
	samples := make([]byte, 8000*seconds)
	for i := range samples {
		samples[i] = 0x80
	}
	le := binary.LittleEndian
	fmtChunk := []byte("fmt ")
	fmtChunk = le.AppendUint32(fmtChunk, 16)
	fmtChunk = le.AppendUint16(fmtChunk, 1)
	fmtChunk = le.AppendUint16(fmtChunk, 1)
	fmtChunk = le.AppendUint32(fmtChunk, 8000)
	fmtChunk = le.AppendUint32(fmtChunk, 8000)
	fmtChunk = le.AppendUint16(fmtChunk, 1)
	fmtChunk = le.AppendUint16(fmtChunk, 8)
	data := le.AppendUint32([]byte("data"), uint32(len(samples)))
	body := append(append(append([]byte("WAVE"), fmtChunk...), data...), samples...)
	return append(le.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

// fakeNet is the fake host's network: a fetch.Gate on a real loop. Pump drains it: while a
// request is in flight each step of the harness's clock also waits that long in real time, so a
// waitForEvent of 2000 ms gives a reply up to 2 s.
type fakeNet struct {
	loop     *core.Loop
	gate     *fetch.Gate
	inflight atomic.Int32
	mu       sync.Mutex
	clients  map[perm.Principal]*fetch.Client
}

type yesNetAsker struct{}

func (yesNetAsker) Ask(_ perm.Question, a func(perm.Answer)) { a(perm.AllowOnce) }

func newFakeNet(loop *core.Loop) *fakeNet {
	n := &fakeNet{loop: loop, clients: map[perm.Principal]*fetch.Client{}}
	n.gate = &fetch.Gate{Loop: loop, Perm: perm.NewManager(perm.Options{Asker: yesNetAsker{}}),
		Client: func(p perm.Principal) *fetch.Client {
			n.mu.Lock()
			defer n.mu.Unlock()
			if c := n.clients[p]; c != nil {
				return c // one cookie jar per owner, kept between requests as Mudlet keeps its own
			}
			jar, _ := cookiejar.New(nil)
			c := fetch.New(fetch.Config{AllowHTTP: true, Jar: jar, HTTP: &http.Client{Timeout: 10 * time.Second}})
			n.clients[p] = c
			return c
		}}
	return n
}

// principal: the player's own scripts (and the specs) are the user; "pkg:<name>" a world package.
func (n *fakeNet) principal(world, owner string) perm.Principal {
	if name, ok := strings.CutPrefix(owner, "pkg:"); ok {
		return perm.Principal{Kind: perm.WorldPkg, ID: name, World: world, Hash: "sha256:spec"}
	}
	return perm.Principal{Kind: perm.User, World: world}
}

func (n *fakeNet) do(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	n.inflight.Add(1)
	n.gate.Do(n.principal(world, owner), req, "Mudlet spec", progress, func(r fetch.Response, err error) {
		n.inflight.Add(-1)
		done(r, err)
	})
}

// drain runs what the network posted back; with requests in flight it first waits up to d.
func (n *fakeNet) drain(d time.Duration) {
	n.loop.RunUntilIdle()
	if n.inflight.Load() == 0 {
		return
	}
	deadline := time.Now().Add(d)
	for n.inflight.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		n.loop.RunUntilIdle()
	}
}
