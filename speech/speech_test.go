// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import (
	"errors"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// fake is a backend driven by the test: reports go straight to the sink.
type fake struct {
	sink    Sink
	started int
	stopped int
	cancels int
	vocab   []string
}

func (f *fake) Name() string       { return "Fake" }
func (f *fake) Key() string        { return "fake" }
func (f *fake) Caps() Capabilities { return Capabilities{Biasing: true, Words: true, OnDevice: true} }
func (f *fake) Version() string    { return "1" }
func (f *fake) Language() string   { return "en-US" }
func (f *fake) Init(model string, s Sink) error {
	if model != "" {
		return errors.New("no models")
	}
	f.sink = s
	return nil
}
func (f *fake) Start(r Request) error {
	f.started++
	f.vocab = r.Vocabulary
	f.sink.State(Listening)
	return nil
}
func (f *fake) Stop() error   { f.stopped++; return nil }
func (f *fake) Cancel() error { f.cancels++; return nil }
func (f *fake) Close() error  { return nil }

// finish is the backend's answer to Stop.
func (f *fake) finish(text string) {
	f.sink.Final(text, []Word{{Word: text, Conf: 1}})
	f.sink.State(Ready)
}

type rec struct{ evs []Event }

func (r *rec) emit(e Event) { r.evs = append(r.evs, e) }
func (r *rec) kinds(kind string) []Event {
	var out []Event
	for _, e := range r.evs {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

var user = perm.Principal{Kind: perm.User}

func newTest(t *testing.T) (*Manager, *fake, *rec, *core.FakeClock) {
	t.Helper()
	f, r := &fake{}, &rec{}
	clk := core.NewFakeClock(time.Unix(0, 0))
	m := New(Options{Backend: f, Compiled: true, Emit: r.emit, Clock: clk})
	return m, f, r, clk
}

func TestUnavailable(t *testing.T) {
	for _, compiled := range []bool{false, true} {
		r := &rec{}
		m := New(Options{Compiled: compiled, Emit: r.emit})
		a := m.Availability()
		if a.Backend != "" || a.Why == "" {
			t.Fatalf("availability %+v", a)
		}
		want := WhyNotInBuild
		if compiled {
			want = WhyNotOnPlatform
		}
		if a.Why != want {
			t.Errorf("why %q, want %q", a.Why, want)
		}
		var got error
		m.Start(user, "w", RouteInput, PushToTalk, true, func(err error) { got = err })
		if !errors.Is(got, ErrUnavailable) {
			t.Errorf("start: %v", got)
		}
		if len(r.kinds("error")) != 1 {
			t.Error("a missing engine must still raise the error event (Mudlet's rule 2)")
		}
		if in := m.Info("w"); in.Available || in.Capabilities != (Capabilities{}) || in.State != Uninitialized {
			t.Errorf("info %+v", in)
		}
	}
}

func TestPushToTalk(t *testing.T) {
	m, f, r, _ := newTest(t)
	var err error
	m.Start(user, "w", RouteSend, PushToTalk, true, func(e error) { err = e })
	if err != nil || !m.Listening("w") || m.Listening("other") {
		t.Fatalf("start: %v listening=%v", err, m.Listening("w"))
	}
	f.sink.Partial("go no")
	if err := m.Stop("w"); err != nil {
		t.Fatal(err)
	}
	if m.State() != Processing {
		t.Fatalf("state %s after stop", m.State())
	}
	f.finish("go north")
	res := r.kinds("result")
	if len(res) != 1 || res[0].Text != "go north" || res[0].Route != RouteSend || !res[0].User || res[0].Session != "w" {
		t.Fatalf("results %+v", res)
	}
	if len(r.kinds("words")) != 1 || len(r.kinds("partial")) != 1 {
		t.Error("words or partial missing")
	}
	if m.State() != Ready || m.Owner() != "" || f.started != 1 {
		t.Fatalf("after: state %s owner %q started %d", m.State(), m.Owner(), f.started)
	}
}

func TestContinuousEndpointing(t *testing.T) {
	m, f, r, clk := newTest(t)
	m.Start(user, "w", RouteScripts, Continuous, false, nil)
	r.evs = nil // the initialisation's own ready is not between utterances
	f.sink.Partial("look")
	clk.Advance(Default.quiet() + time.Millisecond)
	if f.stopped != 1 {
		t.Fatalf("quiet time did not end the utterance (stops %d)", f.stopped)
	}
	f.finish("look")
	if f.started != 2 || !m.Listening("w") {
		t.Fatalf("continuous capture did not go on (starts %d)", f.started)
	}
	if len(r.kinds("result")) != 1 {
		t.Fatal("no result")
	}
	for _, e := range r.kinds("state") {
		if e.State == Ready {
			t.Error("a state change to ready between utterances")
		}
	}
}

func TestSilenceTimeout(t *testing.T) {
	m, f, _, clk := newTest(t)
	_ = m.SetSilenceTimeout(2 * time.Second)
	m.Start(user, "w", RouteScripts, Continuous, false, nil)
	clk.Advance(2*time.Second + time.Millisecond)
	if f.stopped != 1 || m.State() != Processing {
		t.Fatalf("silence did not stop: stops %d state %s", f.stopped, m.State())
	}
	f.finish("")
	if m.State() != Ready || f.started != 1 {
		t.Fatalf("state %s starts %d", m.State(), f.started)
	}
}

func TestHandoverAndOwnership(t *testing.T) {
	m, f, r, _ := newTest(t)
	m.Start(user, "a", RouteScripts, Continuous, false, nil)
	if err := m.Stop("b"); !errors.Is(err, ErrNotOwner) {
		t.Errorf("stop from another world: %v", err)
	}
	m.Start(user, "b", RouteScripts, Continuous, false, nil)
	h := r.kinds("handover")
	if len(h) != 1 || h[0].Session != "a" || h[0].Text != "b" {
		t.Fatalf("handover %+v", h)
	}
	if m.Owner() != "b" || f.cancels != 1 {
		t.Fatalf("owner %q cancels %d", m.Owner(), f.cancels)
	}
}

func TestCancelDiscards(t *testing.T) {
	m, f, r, _ := newTest(t)
	m.Start(user, "w", RouteInput, PushToTalk, true, nil)
	f.sink.Partial("half")
	if err := m.Cancel("w"); err != nil {
		t.Fatal(err)
	}
	if m.State() != Ready || len(r.kinds("result")) != 0 {
		t.Fatalf("state %s results %d", m.State(), len(r.kinds("result")))
	}
}

func TestPermissionAndConsent(t *testing.T) {
	f, r := &fake{}, &rec{}
	consent := false
	m := New(Options{Backend: f, Compiled: true, Emit: r.emit,
		Allow:   func(p perm.Principal, _ string, done func(bool)) { done(!p.Pushed) },
		Consent: func(_ string, done func(bool)) { done(consent) }})
	pkg := perm.Principal{Kind: perm.WorldPkg, ID: "voice", World: "w"}
	pushed := pkg
	pushed.Pushed = true
	var err error
	m.Start(pushed, "w", RouteScripts, Continuous, false, func(e error) { err = e })
	if !errors.Is(err, ErrDenied) {
		t.Errorf("pushed package: %v", err)
	}
	m.Start(pkg, "w", RouteScripts, Continuous, false, func(e error) { err = e })
	if !errors.Is(err, ErrNoConsent) {
		t.Errorf("no consent: %v", err)
	}
	consent = true
	m.Start(pkg, "w", RouteScripts, Continuous, false, func(e error) { err = e })
	if err != nil || !m.Listening("w") {
		t.Errorf("allowed: %v", err)
	}
	if f.started != 1 {
		t.Errorf("starts %d", f.started)
	}
}

func TestErrorState(t *testing.T) {
	m, f, r, _ := newTest(t)
	m.Start(user, "w", RouteInput, PushToTalk, true, nil)
	f.sink.Error("microphone denied")
	if m.State() != Error || len(r.kinds("error")) != 1 {
		t.Fatalf("state %s", m.State())
	}
	var err error
	m.Start(user, "w", RouteInput, PushToTalk, true, func(e error) { err = e })
	if !errors.Is(err, ErrState) {
		t.Errorf("start in error: %v", err)
	}
	if err := m.Init("w", ""); err != nil || m.State() != Ready {
		t.Fatalf("re-init: %v %s", err, m.State())
	}
	if err := m.Init("w", "/models/x"); err == nil {
		t.Error("a model path was accepted by a backend that loads none")
	}
}

func TestVocabularyAndSettings(t *testing.T) {
	m, f, _, _ := newTest(t)
	ok, err := m.SetVocabulary([]string{" north ", "", "south"})
	if !ok || err != nil {
		t.Fatalf("vocabulary: %v %v", ok, err)
	}
	m.Start(user, "w", RouteInput, PushToTalk, true, nil)
	if len(f.vocab) != 2 || f.vocab[0] != "north" {
		t.Errorf("vocab passed %v", f.vocab)
	}
	if err := m.SetSensitivity("loud"); err == nil {
		t.Error("bad sensitivity accepted")
	}
	if err := m.SetSilenceTimeout(-1); err == nil {
		t.Error("negative timeout accepted")
	}
	if in := m.Info("w"); !in.Capabilities.SensitivityTuning || in.Backend != "Fake" || !in.Listening {
		t.Errorf("info %+v", in)
	}
}
