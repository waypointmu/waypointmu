// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/speech"
)

type luaFakeBackend struct {
	sink    speech.Sink
	started int
}

func (f *luaFakeBackend) Name() string { return "Fake" }
func (f *luaFakeBackend) Key() string  { return "fake" }
func (f *luaFakeBackend) Caps() speech.Capabilities {
	return speech.Capabilities{OnDevice: true, Words: true}
}
func (f *luaFakeBackend) Version() string                    { return "1" }
func (f *luaFakeBackend) Language() string                   { return "en-US" }
func (f *luaFakeBackend) Init(_ string, s speech.Sink) error { f.sink = s; return nil }
func (f *luaFakeBackend) Start(speech.Request) error {
	f.started++
	f.sink.State(speech.Listening)
	return nil
}
func (f *luaFakeBackend) Stop() error         { return nil }
func (f *luaFakeBackend) Cancel() error       { return nil }
func (f *luaFakeBackend) Close() error        { return nil }
func (f *luaFakeBackend) finish(text string)  { f.sink.Final(text, nil); f.sink.State(speech.Ready) }
func (f *luaFakeBackend) partial(text string) { f.sink.Partial(text) }

type speechFakeHost struct {
	*fakeHost
	m     *speech.Manager
	asked []perm.Principal
}

func (h *speechFakeHost) Speech() *speech.Manager { return h.m }
func (h *speechFakeHost) SpeechPrincipal(world, owner string) perm.Principal {
	p := perm.Principal{Kind: perm.WorldPkg, ID: owner, World: world}
	h.asked = append(h.asked, p)
	return p
}

func TestSpeechAPI(t *testing.T) {
	b := &luaFakeBackend{}
	base := newFakeHost()
	h := &speechFakeHost{fakeHost: base}
	var rt *Runtime
	h.m = speech.New(speech.Options{Backend: b, Compiled: true,
		Allow: func(_ perm.Principal, _ string, done func(bool)) { done(true) },
		Emit: func(e speech.Event) {
			if e.Kind == "result" {
				rt.FireEventFor(e.Session, "speech.result", map[string]any{"text": e.Text, "route": string(e.Route)}, true)
			}
		}})
	rt = New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	mustLoad(t, rt, `
	  wpmu.on("speech.result", function(e) wpmu.send(e.text) end)
	  local ok, why = wpmu.speech.available()
	  wpmu.log("available " .. tostring(ok))
	  wpmu.log("backend " .. wpmu.speech.info().backend)
	`)
	if err := rt.Exec("w", `wpmu.speech.start{done = function(ok, err) wpmu.log("started " .. tostring(ok)) end}`); err != nil {
		t.Fatal(err)
	}
	base.advance(10 * time.Millisecond)
	if b.started != 1 || !h.m.Listening("w") {
		t.Fatalf("not listening (starts %d)", b.started)
	}
	if len(h.asked) == 0 || h.asked[0].World != "w" {
		t.Fatalf("principal not asked for: %v", h.asked)
	}
	b.partial("go north")
	if err := rt.Exec("w", `assert(wpmu.speech.listening()); wpmu.speech.stop()`); err != nil {
		t.Fatal(err)
	}
	b.finish("go north")
	if len(base.sends) != 1 || base.sends[0].text != "go north" {
		t.Fatalf("sends %v", base.sends)
	}
	lt := base.logText()
	for _, w := range []string{"available true", "backend Fake", "started true"} {
		if !strings.Contains(lt, w) {
			t.Errorf("missing %q in %s", w, lt)
		}
	}
}

func TestSpeechWithoutHost(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  local ok, why = wpmu.speech.available()
	  wpmu.log(tostring(ok) .. " / " .. why)
	  local r, err = wpmu.speech.start()
	  wpmu.log(tostring(r) .. " / " .. err)
	  wpmu.log(wpmu.speech.info().state)
	`)
	lt := h.logText()
	for _, w := range []string{"false / " + speech.WhyNotInBuild, "nil / " + speech.WhyNotInBuild, "uninitialized"} {
		if !strings.Contains(lt, w) {
			t.Errorf("missing %q in %s", w, lt)
		}
	}
}
