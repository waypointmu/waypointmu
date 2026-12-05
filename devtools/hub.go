// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// Options configure a Hub. Zero values are usable defaults.
type Options struct {
	NetFrames int              // frames kept (default 20000)
	NetBytes  int              // bytes kept, roughly (default 16 MiB)
	Entries   int              // events and log entries kept each (default 5000)
	Client    string           // "WaypointMU 0.1.0", written into capture headers
	Now       func() time.Time // nil: time.Now
}

func (o Options) withDefaults() Options {
	if o.NetFrames <= 0 {
		o.NetFrames = 20000
	}
	if o.NetBytes <= 0 {
		o.NetBytes = 16 << 20
	}
	if o.Entries <= 0 {
		o.Entries = 5000
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Log levels.
const (
	LevelDebug = "debug"
	LevelInfo  = "info"
	LevelWarn  = "warn"
	LevelError = "error"
)

// LogEntry is a Console line: a script error, a warning, an info message, an evaluation.
type LogEntry struct {
	Seq     uint64       `json:"seq"`
	T       int64        `json:"t"`
	Session string       `json:"session,omitempty"`
	Level   string       `json:"level"`
	Source  string       `json:"source,omitempty"` // lua, js, tf, engine
	Owner   string       `json:"owner,omitempty"`  // package or script
	Text    string       `json:"text"`
	Stack   []StackFrame `json:"stack,omitempty"`
	Result  *Result      `json:"result,omitempty"` // for evaluations
}

// EventEntry is one raise on an event bus.
type EventEntry struct {
	Seq     uint64  `json:"seq"`
	T       int64   `json:"t"`
	Session string  `json:"session,omitempty"`
	Name    string  `json:"name"`
	Source  string  `json:"source,omitempty"` // engine, lua, js, tf, mudlet
	Args    []Value `json:"args,omitempty"`
}

// SessionInfo is a session's state as a new view sees it.
type SessionInfo struct {
	Name    string        `json:"name"`
	Options []OptionState `json:"options,omitempty"`
	Bytes   [2]int64      `json:"bytes"` // in, out (after inflation) since the tap was made
	Wire    int64         `json:"wire"`  // bytes read off the wire
}

// OptionState is a telnet option's negotiated state.
type OptionState struct {
	Opt     int    `json:"opt"`
	OptName string `json:"optName"`
	Us      bool   `json:"us"`
	Them    bool   `json:"them"`
}

// Msg is what a view receives: the same JSON in process, over the GUI's socket and over ext.head.
type Msg struct {
	T         string       `json:"t"` // net, event, log, clear, state
	Net       *Frame       `json:"net,omitempty"`
	Event     *EventEntry  `json:"event,omitempty"`
	Log       *LogEntry    `json:"log,omitempty"`
	Panel     string       `json:"panel,omitempty"`   // clear: net, events, console ("" = all)
	Session   *SessionInfo `json:"session,omitempty"` // state
	Recording *bool        `json:"recording,omitempty"`
}

// Snapshot is everything a view needs when it attaches.
type Snapshot struct {
	Net       []Frame       `json:"net"`
	Events    []EventEntry  `json:"events"`
	Logs      []LogEntry    `json:"logs"`
	Sessions  []SessionInfo `json:"sessions"`
	Langs     []string      `json:"langs"`
	Recording bool          `json:"recording"`
	Dropped   uint64        `json:"dropped"` // network frames the ring has let go
}

// Hub collects developer-tools data for one client process. Every method is safe from any goroutine.
type Hub struct {
	o      Options
	active atomic.Bool // a view is attached or recording is forced: the taps record

	deliverMu sync.Mutex // keeps messages in order across producers

	mu       sync.Mutex
	seq      uint64
	always   bool
	views    map[int]func(Msg)
	nextView int
	net      []Frame
	netBytes int
	dropped  uint64
	events   []EventEntry
	logs     []LogEntry
	sessions map[string]*SessionTap
	evals    map[string]Evaluator
	onLog    func(LogEntry) // the diagnostics log's sink (SetLogSink)
}

// NewHub creates a hub.
func NewHub(o Options) *Hub {
	return &Hub{o: o.withDefaults(), views: map[int]func(Msg){}, sessions: map[string]*SessionTap{}, evals: map[string]Evaluator{}}
}

// Active reports whether taps are recording.
func (h *Hub) Active() bool { return h != nil && h.active.Load() }

func (h *Hub) updateActive() { h.active.Store(h.always || len(h.views) > 0) }

// SetRecording forces recording on even with no view attached (true), or back to "only while a
// view is attached" (false).
func (h *Hub) SetRecording(always bool) {
	h.mu.Lock()
	h.always = always
	h.updateActive()
	rec := h.active.Load()
	views := h.viewList()
	h.mu.Unlock()
	for _, v := range views {
		v(Msg{T: "state", Recording: &rec})
	}
}

// Recording reports whether recording is forced on.
func (h *Hub) Recording() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.always
}

// Attach adds a view. fn receives every new message; it is called with the hub's lock released but
// in order, from whatever goroutine produced the message, and must not block. Detach with the
// returned func.
func (h *Hub) Attach(fn func(Msg)) (detach func()) {
	h.mu.Lock()
	id := h.nextView
	h.nextView++
	h.views[id] = fn
	h.updateActive()
	h.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.views, id)
			h.updateActive()
			h.mu.Unlock()
		})
	}
}

func (h *Hub) viewList() []func(Msg) {
	if len(h.views) == 0 {
		return nil
	}
	ids := make([]int, 0, len(h.views))
	for id := range h.views {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	out := make([]func(Msg), len(ids))
	for i, id := range ids {
		out[i] = h.views[id]
	}
	return out
}

func (h *Hub) deliver(views []func(Msg), msgs []Msg) {
	if len(views) == 0 || len(msgs) == 0 {
		return
	}
	h.deliverMu.Lock()
	defer h.deliverMu.Unlock()
	for _, m := range msgs {
		for _, v := range views {
			v(m)
		}
	}
}

func (h *Hub) now() int64 { return h.o.Now().UnixMilli() }

// addFrames stores frames (h.mu held) and returns their messages.
func (h *Hub) addFrames(fs []Frame) []Msg {
	msgs := make([]Msg, 0, len(fs))
	for i := range fs {
		h.seq++
		fs[i].Seq = h.seq
		h.net = append(h.net, fs[i])
		h.netBytes += fs[i].size()
		f := fs[i]
		msgs = append(msgs, Msg{T: "net", Net: &f})
	}
	for len(h.net) > 0 && (len(h.net) > h.o.NetFrames || h.netBytes > h.o.NetBytes) {
		h.netBytes -= h.net[0].size()
		h.net[0] = Frame{}
		h.net = h.net[1:]
		h.dropped++
	}
	return msgs
}

// Event records one raise on an event bus. Arguments become trees.
func (h *Hub) Event(session, name, source string, args ...any) {
	if !h.Active() {
		return
	}
	e := EventEntry{T: h.now(), Session: session, Name: name, Source: source}
	for _, a := range args {
		e.Args = append(e.Args, FromAny(a))
	}
	h.mu.Lock()
	h.seq++
	e.Seq = h.seq
	h.events = appendCapped(h.events, e, h.o.Entries)
	views := h.viewList()
	h.mu.Unlock()
	h.deliver(views, []Msg{{T: "event", Event: &e}})
}

// Log records a Console entry. Logs are kept even with no view attached (a script error before
// DevTools opened is what the user opens it to see); only the ring's size bounds them.
func (h *Hub) Log(e LogEntry) {
	if h == nil {
		return
	}
	if e.T == 0 {
		e.T = h.now()
	}
	if e.Level == "" {
		e.Level = LevelInfo
	}
	h.mu.Lock()
	h.seq++
	e.Seq = h.seq
	h.logs = appendCapped(h.logs, e, h.o.Entries)
	views := h.viewList()
	sink := h.onLog
	h.mu.Unlock()
	if sink != nil {
		sink(e)
	}
	h.deliver(views, []Msg{{T: "log", Log: &e}})
}

// SetLogSink hands every Console entry to fn as well (nil: none): the clients' diagnostics log
// (waypointmu/diaglog) keeps script errors and warnings, with their stacks, on disk. fn is called
// on the logging goroutine, after the entry is in the ring.
func (h *Hub) SetLogSink(fn func(LogEntry)) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.onLog = fn
	h.mu.Unlock()
}

func appendCapped[T any](s []T, v T, max int) []T {
	s = append(s, v)
	if len(s) > max {
		var zero T
		s[0] = zero
		s = s[1:]
	}
	return s
}

// RegisterEval sets the evaluator for a language ("tf", "lua", "js"); nil removes it.
func (h *Hub) RegisterEval(lang string, fn Evaluator) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if fn == nil {
		delete(h.evals, lang)
		return
	}
	h.evals[lang] = fn
}

// Langs lists the languages that can be evaluated, in the order tf, lua, js.
func (h *Hub) Langs() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.langs()
}

func (h *Hub) langs() []string {
	var out []string
	for _, l := range []string{"tf", "lua", "js"} {
		if h.evals[l] != nil {
			out = append(out, l)
		}
	}
	for l := range h.evals {
		if l != "tf" && l != "lua" && l != "js" {
			out = append(out, l)
		}
	}
	return out
}

// ErrNoLanguage is the error of an evaluation in a language the client does not run.
var ErrNoLanguage = errors.New("devtools: no evaluator for this language")

// Eval evaluates code in a session's language runtime through the client's evaluator and records
// the result as a Console entry. Call it from a view's goroutine, never from the engine loop (the
// evaluator waits for the loop).
func (h *Hub) Eval(lang, session, code string) Result {
	h.mu.Lock()
	fn := h.evals[lang]
	h.mu.Unlock()
	var r Result
	if fn == nil {
		r = Result{Error: &ScriptError{Message: ErrNoLanguage.Error() + ": " + lang}}
	} else {
		start := time.Now()
		r = fn(session, code)
		if r.Micros == 0 {
			r.Micros = time.Since(start).Microseconds()
		}
	}
	r.Lang, r.Session, r.Code = lang, session, code
	h.Record(r)
	return r
}

// Record adds an evaluation done outside Eval (a client that evaluates asynchronously on its own
// loop) to the Console. Lang, Session and Code must be set.
func (h *Hub) Record(r Result) {
	lvl := LevelInfo
	if r.Error != nil {
		lvl = LevelError
	}
	h.Log(LogEntry{Session: r.Session, Level: lvl, Source: r.Lang, Text: r.Code, Result: &r})
}

// Clear empties a panel's ring: "net", "events", "console", or "" for all.
func (h *Hub) Clear(panel string) {
	h.mu.Lock()
	if panel == "" || panel == "net" {
		h.net, h.netBytes, h.dropped = nil, 0, 0
	}
	if panel == "" || panel == "events" {
		h.events = nil
	}
	if panel == "" || panel == "console" {
		h.logs = nil
	}
	views := h.viewList()
	h.mu.Unlock()
	h.deliver(views, []Msg{{T: "clear", Panel: panel}})
}

// Snapshot copies the rings, filtered to one session when session is not "". Option states are
// read from the connections now.
func (h *Hub) Snapshot(session string) Snapshot {
	h.mu.Lock()
	s := Snapshot{Recording: h.active.Load(), Dropped: h.dropped, Langs: h.langs()}
	for _, f := range h.net {
		if session == "" || f.Session == session {
			s.Net = append(s.Net, f)
		}
	}
	for _, e := range h.events {
		if session == "" || e.Session == "" || e.Session == session {
			s.Events = append(s.Events, e)
		}
	}
	for _, l := range h.logs {
		if session == "" || l.Session == "" || l.Session == session {
			s.Logs = append(s.Logs, l)
		}
	}
	taps := make([]*SessionTap, 0, len(h.sessions))
	for _, t := range h.sessions {
		taps = append(taps, t)
	}
	h.mu.Unlock()
	sort.Slice(taps, func(i, j int) bool { return taps[i].name < taps[j].name })
	for _, t := range taps {
		s.Sessions = append(s.Sessions, t.Info())
	}
	return s
}

// Frames copies the network ring for a session ("" = all).
func (h *Hub) Frames(session string) []Frame {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []Frame
	for _, f := range h.net {
		if session == "" || f.Session == session {
			out = append(out, f)
		}
	}
	return out
}

// Session returns the tap for a session, creating it. Pass it as net.Options.Tap (or Conn.SetTap)
// for the session's connection. A reconnect reuses the same tap.
func (h *Hub) Session(name string) *SessionTap {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t := h.sessions[name]; t != nil {
		return t
	}
	t := &SessionTap{h: h, name: name}
	h.sessions[name] = t
	return t
}

// Rename moves a session's tap to its new name (the world was renamed while connected): frames
// from now on carry the new name; those already in the ring keep the old one. A tap the new name
// had already is replaced.
func (h *Hub) Rename(name, newName string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	t := h.sessions[name]
	if t == nil || name == newName {
		return
	}
	delete(h.sessions, name)
	h.sessions[newName] = t
	t.mu.Lock()
	t.name = newName
	t.mu.Unlock()
}

// Forget drops a session's tap (its frames stay in the ring).
func (h *Hub) Forget(name string) {
	h.mu.Lock()
	delete(h.sessions, name)
	h.mu.Unlock()
}

// SessionTap is one session's telnet tap. It implements telnet.Tap.
type SessionTap struct {
	h    *Hub
	name string

	mu      sync.Mutex
	in, out decoder
	states  func() []telnet.OptionState
	bytes   [2]int64
	wire    int64
}

var _ telnet.Tap = (*SessionTap)(nil)

// SetStates gives the tap a way to read the connection's option states (net.Conn.OptionStates).
func (t *SessionTap) SetStates(f func() []telnet.OptionState) {
	t.mu.Lock()
	t.states = f
	t.mu.Unlock()
}

// Info is the session's state for a view.
func (t *SessionTap) Info() SessionInfo {
	t.mu.Lock()
	f := t.states
	si := SessionInfo{Name: t.name, Bytes: t.bytes, Wire: t.wire}
	t.mu.Unlock()
	if f != nil {
		for _, o := range f() {
			if !o.Us && !o.Them {
				continue
			}
			si.Options = append(si.Options, OptionState{Opt: int(o.Opt), OptName: OptionName(o.Opt), Us: o.Us, Them: o.Them})
		}
	}
	return si
}

func (t *SessionTap) record(dir string, fs []Frame, wire int) {
	if len(fs) == 0 {
		return
	}
	now := t.h.now()
	t.mu.Lock()
	name := t.name
	t.mu.Unlock()
	for i := range fs {
		fs[i].T, fs[i].Session, fs[i].Dir = now, name, dir
	}
	if wire > 0 {
		fs[0].Wire = wire
	}
	h := t.h
	h.mu.Lock()
	msgs := h.addFrames(fs)
	views := h.viewList()
	h.mu.Unlock()
	h.deliver(views, msgs)
}

// In implements telnet.Tap.
func (t *SessionTap) In(p []byte, wire int, compressed bool) {
	t.mu.Lock()
	t.bytes[0] += int64(len(p))
	t.wire += int64(wire)
	if !t.h.Active() {
		// keep the decoder in step without keeping anything: a sequence split across the moment
		// recording starts would otherwise decode as garbage
		t.in.feed(p, func(Frame) {})
		t.mu.Unlock()
		return
	}
	var fs []Frame
	t.in.feed(p, func(f Frame) { fs = append(fs, f) })
	t.mu.Unlock()
	w := 0
	if compressed {
		w = wire
	}
	t.record("in", fs, w)
}

// Out implements telnet.Tap.
func (t *SessionTap) Out(p []byte, secret bool) {
	t.mu.Lock()
	t.bytes[1] += int64(len(p))
	if !t.h.Active() {
		if !secret {
			t.out.feed(p, func(Frame) {})
		}
		t.mu.Unlock()
		return
	}
	var fs []Frame
	if secret {
		// application data typed while the game echoes: never recorded
		fs = []Frame{{Kind: KindText, Redacted: true, Len: len(p), Text: "(typed with echo off: not recorded)"}}
	} else {
		t.out.feed(p, func(f Frame) {
			redactOut(&f)
			fs = append(fs, f)
		})
	}
	t.mu.Unlock()
	t.record("out", fs, 0)
}

// Compress implements telnet.Tap.
func (t *SessionTap) Compress(on bool) {
	if !t.h.Active() {
		return
	}
	text := "MCCP compression started"
	if !on {
		text = "MCCP compression ended"
	}
	t.record("in", []Frame{{Kind: KindMCCP, On: on, Text: text}}, 0)
}

// Note records a note in the session's timeline (connect, disconnect).
func (t *SessionTap) Note(text string) {
	if !t.h.Active() {
		return
	}
	t.record("in", []Frame{{Kind: KindNote, Text: text}}, 0)
}

// Reset starts the decoders afresh: call it when the session's connection is replaced.
func (t *SessionTap) Reset() {
	t.mu.Lock()
	t.in, t.out = decoder{}, decoder{}
	t.bytes, t.wire = [2]int64{}, 0
	t.mu.Unlock()
}
