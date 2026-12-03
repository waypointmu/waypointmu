// SPDX-License-Identifier: GPL-3.0-or-later

// Package speech is speech to text for the engine: one recognizer per process, owned by the session
// that started it, behind wpmu.speech in TF, Lua and JS and Mudlet's stt table
// (docs/design/18-input-emoji-speech.md, part B).
//
// The package is pure Go and always compiled, so every language binding builds the same way. The
// recognizers (Backend) are not: they are compiled only with the build tag wpmu_speech
// (speech/native), so a default or web build has the API, reports "not available in this build"
// (Compiled is false) and opens no microphone.
//
// The Manager is loop-owned. A Backend reports through its Sink from any goroutine; the Manager
// posts those reports to the loop (Options.Post) before acting on them.
package speech

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// State is the recognizer's state, with Mudlet's six names.
type State string

const (
	Uninitialized State = "uninitialized"
	Ready         State = "ready"
	Starting      State = "starting"
	Listening     State = "listening"
	Processing    State = "processing"
	Error         State = "error"
)

// Capabilities is what a backend really does (Mudlet's getInfo().capabilities). OnDevice is a
// promise that audio never leaves the machine.
type Capabilities struct {
	Biasing           bool `json:"biasing"`
	Grammar           bool `json:"grammar"`
	Words             bool `json:"words"`
	SensitivityTuning bool `json:"sensitivityTuning"`
	OnDevice          bool `json:"onDevice"`
}

// Word is per-word detail of a result (Mudlet's sysSTTWords): confidence 0..1, start and end in
// seconds, relative within one result.
type Word struct {
	Word  string  `json:"word"`
	Conf  float64 `json:"conf"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Route is where a transcript goes.
type Route string

const (
	RouteInput   Route = "input"   // into the input bar, for the player to read and send
	RouteSend    Route = "send"    // sent as a command
	RouteScripts Route = "scripts" // only the speech events (a script started it)
)

// Mode is how capture ends.
type Mode string

const (
	PushToTalk Mode = "ptt"        // until Stop: one result
	Continuous Mode = "continuous" // until stopped; each utterance is a result
)

// Sensitivity is how quickly an utterance is judged finished in continuous capture.
type Sensitivity string

const (
	Short   Sensitivity = "short"
	Default Sensitivity = "default"
	Long    Sensitivity = "long"
)

// quiet is how long without a new partial result ends an utterance.
func (s Sensitivity) quiet() time.Duration {
	switch s {
	case Short:
		return 800 * time.Millisecond
	case Long:
		return 3 * time.Second
	}
	return 1500 * time.Millisecond
}

// Request is what a backend's Start is given.
type Request struct {
	Vocabulary []string // contextual hints
	Language   string   // BCP 47 tag; "" = the system's
}

// Backend is one recognizer. Its methods run on the engine loop and must not block on audio; it
// reports through the Sink from any goroutine.
type Backend interface {
	Name() string // as Mudlet's getInfo().backend: "Apple Speech"
	Key() string  // as display.Caps.Speech: "apple", "windows", "model"
	Caps() Capabilities
	Version() string
	Language() string
	// Init loads a model ("" = the default, or none needed) and keeps sink for every report.
	Init(model string, sink Sink) error
	// Start opens the microphone; State(Starting/Listening) or Error follow.
	Start(r Request) error
	// Stop ends the utterance and finalises: the pending text arrives as Final, then State(Ready).
	Stop() error
	// Cancel ends it and discards. It is final: nothing more is reported for that capture.
	Cancel() error
	// Close releases native resources.
	Close() error
}

// Sink receives a backend's reports, from any goroutine.
type Sink interface {
	Partial(text string)
	Final(text string, words []Word)
	State(s State)
	Error(msg string)
	Level(v float64)
}

// Availability is whether speech can be used here.
type Availability struct {
	Compiled bool   // built with the wpmu_speech tag
	Backend  string // the backend's name, "" when none
	Key      string // display.Caps.Speech
	OnDevice bool
	Why      string // when Backend is "": why not
}

// Messages for what is missing.
const (
	WhyNotInBuild    = "speech to text is not available in this build"
	WhyNotOnPlatform = "speech to text is not available on this platform yet"
)

// Errors (wrapped with detail).
var (
	ErrUnavailable = errors.New("speech: not available")
	ErrDenied      = errors.New("speech: not allowed to listen")
	ErrNoConsent   = errors.New("speech: the microphone has not been allowed in WaypointMU's settings")
	ErrBusy        = errors.New("speech: the microphone is busy")
	ErrNotOwner    = errors.New("speech: this session does not hold the microphone")
	ErrState       = errors.New("speech: speech recognition is in an error state; initialise it again")
	ErrUnsupported = errors.New("speech: not supported by this backend")
)

// Event is what the Manager reports, on the loop. Kind is "partial", "result", "words", "state",
// "error", "handover" or "capabilities". Session is the session it is for ("" for capabilities,
// which concern every session).
type Event struct {
	Kind    string
	Session string
	Text    string // partial, result, error; handover: the session that took the microphone
	Route   Route  // result
	Words   []Word // words
	State   State  // state
	Caps    Capabilities
	// User is set when the capture was the player's own (the mic button, the hotkey, /speech):
	// Mudlet's stt events skip its results.
	User bool
}

// Options configure a Manager.
type Options struct {
	// Backend is the recognizer; nil leaves speech unavailable with Why.
	Backend  Backend
	Compiled bool
	Why      string
	Clock    core.Clock   // default core.RealClock
	Post     func(func()) // runs a function on the engine loop (required with a Backend)
	Emit     func(Event)  // receives every event, on the loop
	// Allow decides a principal's speech:listen (perm.Manager.Request). Nil allows User only.
	Allow func(p perm.Principal, session string, done func(bool))
	// Consent asks for (or reports) the player's own consent to use the microphone. Nil: granted.
	Consent func(session string, done func(bool))
	// Language is the recognition language ("" = the system's).
	Language string
}

// Info is getInfo's record.
type Info struct {
	Backend        string       `json:"backend"`
	Available      bool         `json:"available"`
	Initialized    bool         `json:"initialized"`
	Listening      bool         `json:"listening"`
	State          State        `json:"state"`
	ModelPath      string       `json:"modelPath"`
	SilenceTimeout int          `json:"silenceTimeout"`
	AudioLevel     float64      `json:"audioLevel"`
	Sensitivity    Sensitivity  `json:"sensitivity"`
	Capabilities   Capabilities `json:"capabilities"`
	Version        string       `json:"version,omitempty"`
	Language       string       `json:"language,omitempty"`
	Owner          string       `json:"owner,omitempty"`
	Route          Route        `json:"route,omitempty"`
	Mode           Mode         `json:"mode,omitempty"`
	Why            string       `json:"why,omitempty"`
}

// Manager is the one recognizer of a process. Loop-owned.
type Manager struct {
	o     Options
	sink  *sink
	gen   int // bumped when the backend is replaced or closed: stale reports are dropped
	state State
	init  bool
	model string

	owner     string // session holding the microphone
	route     Route
	mode      Mode
	user      bool
	capturing bool // capture wanted (restart after each utterance)
	stopping  bool // Stop was called: the next Ready ends capture
	level     float64

	silence     time.Duration
	sensitivity Sensitivity
	vocab       []string

	quietT, silenceT core.Timer
	tick             int // invalidates timers
}

// New returns a Manager. A nil Options.Backend makes every start fail with Options.Why.
func New(o Options) *Manager {
	if o.Clock == nil {
		o.Clock = core.RealClock{}
	}
	if o.Why == "" && o.Backend == nil {
		if o.Compiled {
			o.Why = WhyNotOnPlatform
		} else {
			o.Why = WhyNotInBuild
		}
	}
	if o.Post == nil {
		o.Post = func(f func()) { f() }
	}
	m := &Manager{o: o, state: Uninitialized, sensitivity: Default}
	return m
}

// Availability reports whether speech can be used.
func (m *Manager) Availability() Availability {
	a := Availability{Compiled: m.o.Compiled, Why: m.o.Why}
	if b := m.o.Backend; b != nil {
		a.Backend, a.Key, a.OnDevice, a.Why = b.Name(), b.Key(), b.Caps().OnDevice, ""
	}
	return a
}

// Available is Availability().Backend != "".
func (m *Manager) Available() bool { return m.o.Backend != nil }

// State is the recognizer's state.
func (m *Manager) State() State { return m.state }

// Owner is the session holding the microphone ("" when none).
func (m *Manager) Owner() string { return m.owner }

// UserCapture reports whether the open capture is the player's own (the mic button, the hotkey):
// Mudlet's stt treats it as not its own.
func (m *Manager) UserCapture() bool { return m.owner != "" && m.user && m.open() }

// Listening reports whether session holds the microphone and capture is open.
func (m *Manager) Listening(session string) bool {
	return m.owner != "" && m.owner == session && m.open()
}

func (m *Manager) open() bool {
	return m.state == Starting || m.state == Listening || m.state == Processing
}

// Info is getInfo for session.
func (m *Manager) Info(session string) Info {
	in := Info{Available: m.Available(), Initialized: m.Initialized(), Listening: m.Listening(session),
		State: m.state, ModelPath: m.model, SilenceTimeout: int(m.silence / time.Millisecond),
		Sensitivity: m.sensitivity, Owner: m.owner, Route: m.route, Mode: m.mode, Why: m.o.Why}
	if m.Listening(session) {
		in.AudioLevel = m.level
	}
	if b := m.o.Backend; b != nil {
		in.Backend, in.Capabilities, in.Why = b.Name(), m.caps(), ""
		if m.init {
			in.Version, in.Language = b.Version(), b.Language()
		}
	}
	return in
}

// caps adds what the Manager does itself: endpointing makes sensitivity tunable for any backend.
func (m *Manager) caps() Capabilities {
	c := m.o.Backend.Caps()
	c.SensitivityTuning = true
	return c
}

// Capabilities is the backend's record ("all false" without one).
func (m *Manager) Capabilities() Capabilities {
	if m.o.Backend == nil {
		return Capabilities{}
	}
	return m.caps()
}

// Initialized reports whether a model is loaded (state neither uninitialized nor error).
func (m *Manager) Initialized() bool { return m.init && m.state != Uninitialized && m.state != Error }

func (m *Manager) unavailable() error { return fmt.Errorf("%w: %s", ErrUnavailable, m.o.Why) }

// Init loads a model ("" = the default; a backend that loads none refuses a path).
func (m *Manager) Init(session, model string) error {
	b := m.o.Backend
	if b == nil {
		err := m.unavailable()
		m.emit(Event{Kind: "error", Session: session, Text: err.Error()})
		return err
	}
	if m.open() && m.owner != "" && m.owner != session {
		return fmt.Errorf("%w: another world is listening", ErrBusy)
	}
	if m.open() {
		m.cancelCapture()
	}
	m.gen++
	m.sink = &sink{m: m, gen: m.gen}
	if err := b.Init(model, m.sink); err != nil {
		m.setState(session, Error)
		m.emit(Event{Kind: "error", Session: session, Text: err.Error()})
		return err
	}
	m.init, m.model = true, model
	m.setState(session, Ready)
	m.emit(Event{Kind: "capabilities", Caps: m.caps()})
	return nil
}

// Start asks for the microphone for session. p is who asked (perm, speech:listen); user marks the
// player's own capture (the mic button). done runs on the loop with nil once capture was requested
// (the state then moves through starting to listening) or the reason it was refused.
func (m *Manager) Start(p perm.Principal, session string, r Route, mode Mode, user bool, done func(error)) {
	if done == nil {
		done = func(error) {}
	}
	b := m.o.Backend
	if b == nil {
		err := m.unavailable()
		m.emit(Event{Kind: "error", Session: session, Text: err.Error()})
		done(err)
		return
	}
	if m.state == Error {
		done(ErrState)
		return
	}
	if m.owner == session && m.open() {
		done(nil) // already listening (or starting): nothing to ask twice
		return
	}
	if m.owner != "" && m.owner != session && m.state == Processing {
		done(fmt.Errorf("%w: the last phrase of another world is still being recognised; try again in a moment", ErrBusy))
		return
	}
	m.allow(p, session, func(ok bool) {
		if !ok {
			err := fmt.Errorf("%w: %s may not use the microphone (speech:listen)", ErrDenied, who(p))
			m.emit(Event{Kind: "error", Session: session, Text: err.Error()})
			done(err)
			return
		}
		m.consent(session, func(ok bool) {
			if !ok {
				m.emit(Event{Kind: "error", Session: session, Text: ErrNoConsent.Error()})
				done(ErrNoConsent)
				return
			}
			m.begin(session, r, mode, user, done)
		})
	})
}

func who(p perm.Principal) string {
	if p.ID == "" {
		return "this script"
	}
	return p.ID
}

func (m *Manager) allow(p perm.Principal, session string, done func(bool)) {
	if p.Kind == perm.User {
		done(true)
		return
	}
	if m.o.Allow == nil {
		done(false)
		return
	}
	m.o.Allow(p, session, done)
}

func (m *Manager) consent(session string, done func(bool)) {
	if m.o.Consent == nil {
		done(true)
		return
	}
	m.o.Consent(session, done)
}

func (m *Manager) begin(session string, r Route, mode Mode, user bool, done func(error)) {
	b := m.o.Backend
	if !m.init {
		if err := m.Init(session, ""); err != nil {
			done(err)
			return
		}
	}
	if m.owner != "" && m.owner != session && m.open() {
		old := m.owner
		m.cancelCapture()
		m.emit(Event{Kind: "handover", Session: old, Text: session})
		m.setState(old, Ready)
	}
	m.owner, m.route, m.mode, m.user = session, r, mode, user
	if m.route == "" {
		m.route = RouteScripts
	}
	if m.mode == "" {
		m.mode = Continuous
	}
	m.capturing, m.stopping = true, false
	m.setState(session, Starting)
	if err := b.Start(Request{Vocabulary: m.vocab, Language: m.o.Language}); err != nil {
		m.capturing = false
		m.setState(session, Error)
		m.emit(Event{Kind: "error", Session: session, Text: err.Error()})
		m.owner = ""
		done(err)
		return
	}
	m.armSilence()
	done(nil)
}

// Stop ends capture and finalises: the pending phrase arrives as a result.
func (m *Manager) Stop(session string) error {
	if m.o.Backend == nil {
		return m.unavailable()
	}
	if m.state == Error {
		return ErrState
	}
	if !m.open() {
		return nil
	}
	if m.owner != session {
		return ErrNotOwner
	}
	m.stopCapture()
	return nil
}

func (m *Manager) stopCapture() {
	m.capturing, m.stopping = false, true
	m.stopTimers()
	if m.state == Listening || m.state == Starting {
		m.setState(m.owner, Processing)
	}
	if err := m.o.Backend.Stop(); err != nil {
		m.fail(err.Error())
	}
}

// Cancel ends capture and discards the phrase in progress.
func (m *Manager) Cancel(session string) error {
	if m.o.Backend == nil {
		return m.unavailable()
	}
	if m.state == Error {
		return ErrState
	}
	if !m.open() {
		return nil
	}
	if m.owner != session {
		return ErrNotOwner
	}
	owner := m.owner
	m.cancelCapture()
	m.setState(owner, Ready)
	return nil
}

// cancelCapture discards the capture. A backend sends nothing more for a cancelled capture, so the
// caller sets the state that follows.
func (m *Manager) cancelCapture() {
	m.capturing, m.stopping = false, false
	m.stopTimers()
	_ = m.o.Backend.Cancel()
	m.owner = ""
}

// Toggle starts capture, or stops the session's own. done gets whether it is now listening.
func (m *Manager) Toggle(p perm.Principal, session string, r Route, mode Mode, user bool, done func(bool, error)) {
	if m.Listening(session) {
		err := m.Stop(session)
		done(false, err)
		return
	}
	m.Start(p, session, r, mode, user, func(err error) { done(err == nil, err) })
}

// Close releases the backend; the state returns to uninitialized.
func (m *Manager) Close(session string) error {
	b := m.o.Backend
	if b == nil {
		return nil
	}
	if m.open() && m.owner != "" && m.owner != session {
		return fmt.Errorf("%w: another world is listening", ErrBusy)
	}
	if m.open() {
		m.cancelCapture()
	}
	m.gen++
	err := b.Close()
	m.init, m.model = false, ""
	m.setState(session, Uninitialized)
	m.emit(Event{Kind: "capabilities", Caps: m.caps()})
	return err
}

// SetSilenceTimeout ends continuous capture after d of silence (0 = never).
func (m *Manager) SetSilenceTimeout(d time.Duration) error {
	if d < 0 {
		return errors.New("speech: the silence timeout cannot be negative")
	}
	m.silence = d
	if m.capturing {
		m.armSilence()
	}
	return nil
}

// SetSensitivity sets how quickly an utterance is judged finished.
func (m *Manager) SetSensitivity(s Sensitivity) error {
	switch s {
	case Short, Default, Long:
	default:
		return fmt.Errorf("speech: sensitivity %q: want short, default or long", s)
	}
	m.sensitivity = s
	return nil
}

// SetLanguage sets the recognition language ("" = the system's) from the next capture on.
func (m *Manager) SetLanguage(lang string) { m.o.Language = lang }

// Sensitivity is the current mode.
func (m *Manager) Sensitivity() Sensitivity { return m.sensitivity }

// SetVocabulary sets the hint words, used from the next utterance. It reports whether the backend
// uses them (the capability answer, Mudlet's setVocabulary).
func (m *Manager) SetVocabulary(words []string) (bool, error) {
	if m.o.Backend == nil {
		return false, m.unavailable()
	}
	clean := make([]string, 0, len(words))
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			clean = append(clean, w)
		}
	}
	m.vocab = clean
	return m.o.Backend.Caps().Biasing, nil
}

// Vocabulary is the current hint list.
func (m *Manager) Vocabulary() []string { return append([]string(nil), m.vocab...) }

// SessionClosed releases the microphone if session held it (its world closed): discarded, no events.
func (m *Manager) SessionClosed(session string) {
	if m.owner == session && m.open() && m.o.Backend != nil {
		m.cancelCapture()
		m.setState("", Ready)
	}
}

// ---- reports from the backend (on the loop)

func (m *Manager) setState(session string, s State) {
	if m.state == s {
		return
	}
	m.state = s
	m.emit(Event{Kind: "state", Session: session, State: s, User: m.user})
}

func (m *Manager) emit(e Event) {
	if m.o.Emit != nil {
		m.o.Emit(e)
	}
}

func (m *Manager) onPartial(text string) {
	if m.owner == "" {
		return
	}
	if m.state == Starting {
		m.setState(m.owner, Listening)
	}
	m.emit(Event{Kind: "partial", Session: m.owner, Text: text, User: m.user})
	m.armSilence()
	if m.mode == Continuous && m.capturing && strings.TrimSpace(text) != "" {
		m.armQuiet()
	}
}

func (m *Manager) onFinal(text string, words []Word) {
	if m.owner == "" {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	m.emit(Event{Kind: "result", Session: m.owner, Text: text, Route: m.route, User: m.user})
	if len(words) > 0 && m.o.Backend.Caps().Words {
		m.emit(Event{Kind: "words", Session: m.owner, Words: words, User: m.user})
	}
}

func (m *Manager) onState(s State) {
	switch s {
	case Listening, Starting:
		if m.owner == "" {
			return
		}
		m.setState(m.owner, s)
	case Processing:
		if m.owner != "" {
			m.setState(m.owner, Processing)
		}
	case Ready:
		if m.capturing && m.owner != "" {
			// one utterance ended; keep listening with a fresh request
			if err := m.o.Backend.Start(Request{Vocabulary: m.vocab, Language: m.o.Language}); err != nil {
				m.fail(err.Error())
			}
			return
		}
		owner := m.owner
		m.owner, m.stopping = "", false
		m.stopTimers()
		m.setState(owner, Ready)
	case Error:
		m.fail("")
	}
}

func (m *Manager) fail(msg string) {
	owner := m.owner
	m.capturing, m.stopping, m.owner = false, false, ""
	m.stopTimers()
	if msg != "" {
		m.emit(Event{Kind: "error", Session: owner, Text: msg})
	}
	m.setState(owner, Error)
}

func (m *Manager) onError(msg string) {
	m.fail(msg)
}

// ---- endpointing and the silence timeout

func (m *Manager) stopTimers() {
	m.tick++
	if m.quietT != nil {
		m.quietT.Stop()
		m.quietT = nil
	}
	if m.silenceT != nil {
		m.silenceT.Stop()
		m.silenceT = nil
	}
}

func (m *Manager) after(d time.Duration, f func()) core.Timer {
	tick := m.tick
	return m.o.Clock.AfterFunc(d, func() {
		m.o.Post(func() {
			if m.tick == tick {
				f()
			}
		})
	})
}

// armQuiet ends the utterance when no new partial result arrives for the sensitivity's quiet time.
func (m *Manager) armQuiet() {
	if m.quietT != nil {
		m.quietT.Stop()
	}
	m.quietT = m.after(m.sensitivity.quiet(), func() {
		m.quietT = nil
		if m.capturing && m.state == Listening {
			if err := m.o.Backend.Stop(); err != nil { // finalise this utterance; Ready restarts
				m.fail(err.Error())
			}
		}
	})
}

// armSilence ends capture after the silence timeout without speech.
func (m *Manager) armSilence() {
	if m.silenceT != nil {
		m.silenceT.Stop()
		m.silenceT = nil
	}
	if m.silence <= 0 || !m.capturing {
		return
	}
	m.silenceT = m.after(m.silence, func() {
		m.silenceT = nil
		if m.capturing {
			m.stopCapture()
		}
	})
}

// ---- the sink a backend reports to

type sink struct {
	m   *Manager
	gen int
}

func (s *sink) do(f func()) {
	s.m.o.Post(func() {
		if s.gen == s.m.gen {
			f()
		}
	})
}

func (s *sink) Partial(text string)             { s.do(func() { s.m.onPartial(text) }) }
func (s *sink) Final(text string, words []Word) { s.do(func() { s.m.onFinal(text, words) }) }
func (s *sink) State(st State)                  { s.do(func() { s.m.onState(st) }) }
func (s *sink) Error(msg string)                { s.do(func() { s.m.onError(msg) }) }
func (s *sink) Level(v float64)                 { s.do(func() { s.m.level = v }) }
