// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/speech"
)

type sttBackend struct {
	sink    speech.Sink
	started int
}

func (f *sttBackend) Name() string { return "Fake" }
func (f *sttBackend) Key() string  { return "fake" }
func (f *sttBackend) Caps() speech.Capabilities {
	return speech.Capabilities{Biasing: true, Words: true, OnDevice: true}
}
func (f *sttBackend) Version() string                    { return "1" }
func (f *sttBackend) Language() string                   { return "en-US" }
func (f *sttBackend) Init(_ string, s speech.Sink) error { f.sink = s; return nil }
func (f *sttBackend) Start(speech.Request) error {
	f.started++
	f.sink.State(speech.Listening)
	return nil
}
func (f *sttBackend) Stop() error   { return nil }
func (f *sttBackend) Cancel() error { return nil }
func (f *sttBackend) Close() error  { return nil }

func TestSTT(t *testing.T) {
	rt, m, h := newTestLayer(t)
	b := &sttBackend{}
	mg := speech.New(speech.Options{Backend: b, Compiled: true, Emit: func(e speech.Event) {
		p := map[string]any{"text": e.Text, "state": string(e.State), "user": e.User, "words": e.Words, "caps": e.Caps}
		rt.FireEventFor(e.Session, "speech."+e.Kind, p, true)
	}})
	stt := &STT{Layer: m, Speech: func() *speech.Manager { return mg },
		Principal: func(string, string) perm.Principal { return perm.Principal{Kind: perm.User} }}
	if err := rt.Use(stt); err != nil {
		t.Fatal(err)
	}
	if err := rt.Exec("w", `
	  heard = {}
	  registerAnonymousEventHandler("sysSTTResult", function(_, text) heard[#heard+1] = "result:" .. text end)
	  registerAnonymousEventHandler("sysSTTStateChanged", function(_, s) heard[#heard+1] = "state:" .. s end)
	  assert(stt.available() == true)
	  assert(stt.init() == true)
	  assert(stt.initialized())
	  assert(stt.start() == true)
	  assert(stt.listening())
	  assert(stt.getInfo().capabilities.onDevice == true)
	  assert(stt.getInfo().backend == "Fake")
	  assert(stt.setVocabulary({"north", "south"}) == true)
	  local ok, err = stt.setSilenceTimeout(-1)
	  assert(ok == nil and err)
	  assert(#stt.listModels() == 0)
	  local r, msg = stt.reloadLibrary()
	  assert(r == false and msg)
	`); err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(h.logs, "\n"))
	}
	b.sink.Final("open door", nil)
	if err := rt.Exec("w", `assert(stt.stop() == true)`); err != nil {
		t.Fatal(err)
	}
	b.sink.State(speech.Ready)
	if err := rt.Exec("w", `echo(table.concat(heard, ",") .. "\n")`); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(h.echoed(), "\n")
	for _, w := range []string{"state:ready", "state:starting", "state:listening", "result:open door", "state:processing"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
	// a player's own capture: Mudlet scripts see state changes, not its text
	mg.Start(perm.Principal{Kind: perm.User}, "w", speech.RouteInput, speech.PushToTalk, true, nil)
	b.sink.Final("say hello", nil)
	if err := rt.Exec("w", `assert(not stt.listening()); echo(heard[#heard] .. "\n")`); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(h.echoed(), "\n"), "result:say hello") {
		t.Error("a mic-button phrase reached sysSTTResult")
	}
}

func TestSTTNotAvailable(t *testing.T) {
	rt, m, h := newTestLayer(t)
	mg := speech.New(speech.Options{}) // a build without wpmu_speech
	if err := rt.Use(&STT{Layer: m, Speech: func() *speech.Manager { return mg }}); err != nil {
		t.Fatal(err)
	}
	if err := rt.Exec("w", `
	  assert(stt.available() == false)
	  local ok, err = stt.start()
	  assert(ok == nil and err:find("not available"))
	  assert(stt.getInfo().state == "uninitialized")
	  assert(stt.getInfo().capabilities.onDevice == false)
	`); err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(h.logs, "\n"))
	}
}
