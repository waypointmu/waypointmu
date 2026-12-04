// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// fakeClock is a manual clock.
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

type sched struct {
	at   time.Time
	seq  int
	fn   func()
	dead bool
}

// fakeHost records output and sends and runs scheduled functions when the test advances time.
type fakeHost struct {
	clock  *fakeClock
	echoes [][]proto.Span
	sent   []string
	gmcp   []string
	logs   []string
	queue  []*sched
	seq    int
	conf   *fakeConf   // settings and the input line (fakehost_conf_test.go)
	sess   fakeSession // the game session (fakesession_test.go)
	net    *fakeNet    // HTTP (httpfixture_test.go); nil: every request fails as unavailable
	// loop, if set, schedules on a real engine loop instead of the fake clock (wait_test.go)
	loop *core.Loop
}

func newFakeHost() *fakeHost {
	return &fakeHost{clock: &fakeClock{t: time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)}}
}

func (h *fakeHost) Echo(_ string, spans []proto.Span) { h.echoes = append(h.echoes, spans) }
func (h *fakeHost) Notify(title, body string)         {}
func (h *fakeHost) Log(level lua.LogLevel, plugin, text string) {
	h.logs = append(h.logs, level.String()+" "+plugin+": "+text)
}
func (h *fakeHost) Send(_ string, text string) error { h.sent = append(h.sent, text); return nil }
func (h *fakeHost) WorldName(w string) string        { return w }
func (h *fakeHost) Schedule(d time.Duration, fn func()) func() {
	if h.loop != nil {
		id := h.loop.After(d, fn)
		return func() { h.loop.Stop(id) }
	}
	h.seq++
	s := &sched{at: h.clock.t.Add(d), seq: h.seq, fn: fn}
	h.queue = append(h.queue, s)
	return func() { s.dead = true }
}
func (h *fakeHost) ReadScript(name string) ([]byte, error) { return nil, errors.New("no scripts") }

// HTTP implements lang/lua.HTTPHost over the harness's network (fakeNet).
func (h *fakeHost) HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	if h.net == nil {
		h.Schedule(0, func() { done(fetch.Response{URL: req.URL}, fetch.ErrUnavailable) })
		return
	}
	h.net.do(world, owner, req, progress, done)
}
func (h *fakeHost) ListScripts() ([]string, error) { return nil, nil }
func (h *fakeHost) RunTF(world, line string) error { return nil }
func (h *fakeHost) SendGMCP(_ string, pkg, data string) error {
	if !h.sess.connected {
		return errNotConnected
	}
	h.gmcp = append(h.gmcp, strings.TrimSpace(pkg+" "+data))
	return nil
}

// advance moves the clock by d, running everything due in time order.
func (h *fakeHost) advance(d time.Duration) {
	end := h.clock.t.Add(d)
	for {
		sort.SliceStable(h.queue, func(i, j int) bool {
			if h.queue[i].at.Equal(h.queue[j].at) {
				return h.queue[i].seq < h.queue[j].seq
			}
			return h.queue[i].at.Before(h.queue[j].at)
		})
		if len(h.queue) == 0 || h.queue[0].at.After(end) {
			break
		}
		s := h.queue[0]
		h.queue = h.queue[1:]
		if s.dead {
			continue
		}
		if s.at.After(h.clock.t) {
			h.clock.t = s.at
		}
		s.fn()
	}
	h.clock.t = end
	if h.net != nil {
		h.net.drain(d)
	}
}

// echoed returns the plain text of every echoed line.
func (h *fakeHost) echoed() []string {
	var out []string
	for _, sp := range h.echoes {
		var b strings.Builder
		for _, s := range sp {
			b.WriteString(s.S)
		}
		out = append(out, b.String())
	}
	return out
}

func (h *fakeHost) errors() []string {
	var out []string
	for _, l := range h.logs {
		if strings.HasPrefix(l, "error") {
			out = append(out, l)
		}
	}
	return out
}

const testLib = "testdata/mudlet-lua"

// newTestLayer builds a runtime with the Mudlet layer over the pinned library and a temp /profile.
// Each tune may change the runtime's options (the spec runner adds a watchdog).
func newTestLayer(t testing.TB, tune ...func(*lua.Options)) (*lua.Runtime, *Layer, *fakeHost) {
	return newTestLayerMode(t, false, tune...)
}

// newTestLayerMode is newTestLayer with Mudlet's test mode on or off (pumpEvents and
// waitForEvent advance the fake clock).
func newTestLayerMode(t testing.TB, testMode bool, tune ...func(*lua.Options)) (*lua.Runtime, *Layer, *fakeHost) {
	return newTestLayerWith(t, testMode, nil, tune...)
}

// newTestLayerWith is newTestLayerMode where layer may also change the layer's options before it
// is installed; home is the folder behind /profile.
func newTestLayerWith(t testing.TB, testMode bool, layer func(o *Options, home string), tune ...func(*lua.Options)) (*lua.Runtime, *Layer, *fakeHost) {
	t.Helper()
	h := newFakeHost()
	homeDir := filepath.Join(t.TempDir(), "profile")
	home, err := vfs.NewDir(homeDir, vfs.Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = home.Close() })
	// no instruction or heap-growth budget: the specs measure Mudlet compatibility, and Mudlet has
	// neither (a heap check sampled near its limit made big-table specs flaky)
	lo := lua.Options{Clock: h.clock, MaxInstructions: -1, MaxHeapGrowth: -1}
	for _, f := range tune {
		f(&lo)
	}
	rt := lua.New(h, lo)
	h.sess.rt = rt
	t.Cleanup(rt.Close)
	// Mudlet's built-in resources (":/icons/mudlet.png"): a copy of the few the specs name
	res, err := vfs.NewDir(filepath.Join("testdata", "resources"), vfs.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Close() })
	o := Options{World: "w", Dir: testLib, Home: home, Resources: res, TestMode: testMode, Pump: h.advance}
	if layer != nil {
		layer(&o, homeDir)
	}
	m := New(o)
	if err := rt.Use(m); err != nil {
		t.Fatalf("install: %v\nlogs:\n%s", err, strings.Join(h.logs, "\n"))
	}
	return rt, m, h
}
