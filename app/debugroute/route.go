// SPDX-License-Identifier: GPL-3.0-or-later

// Package debugroute carries DevTools' debug protocol messages (waypointmu
// docs/design/24-execution-contexts.md, section 3) between the window and the engines: the
// window's own engine (target "") through an in-process debug.Session, and an attached engine
// (target = its squatter id) through that squatter's ext.head link (feature devtools, section
// 3.5).
//
// The window names an attached engine's worlds "@<squatter>/<id>" (internal/attach); the host
// names them by its own session names. The router renames both ways: the "session" of a command
// (Runtime.evaluate, Stream.subscribe) goes out as the host's name, and the sessions in what comes
// back (the stream snapshot and its messages, evaluation results) come in as the window's ids, so
// the DevTools panels show a host world exactly as a local one.
//
// Each DevTools page (the docked panel, the popped-out window) is a View with its own local
// session and its own command order. Commands to the window's own engine wait for its loop, so a
// view serves them on a goroutine of its own, never the caller's, except Debugger.stopScript,
// which must get through while the loop is busy with the script it stops.
package debugroute

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
)

// NoRemoteDebug is what the window says when a host does not let this device debug.
const NoRemoteDebug = "this host does not allow remote debugging; set devtools_remote on the host"

// Out is one message to a view: an answer or event, and the engine it came from ("" = this
// window's own engine, else the squatter id).
type Out struct {
	Target string        `json:"target"`
	Msg    debug.Message `json:"msg"`
}

// Local opens a debug session on the window's own engine as the local user.
type Local func(name string, send func(debug.Message)) (*debug.Session, error)

// Remote is the attached engines (internal/attach.Service).
type Remote interface {
	// Devtools sends a command over the squatter's link. agreed is false when the host does not
	// serve feature devtools to this device; err when there is no such link or it is down.
	Devtools(squatter string, m debug.Message) (agreed bool, err error)
	// HostSession is the host's DevTools session name for a window session id of that squatter.
	HostSession(id string) (squatter, name string, ok bool)
	// WindowSession is the window's id for a host's session name.
	WindowSession(squatter, name string) string
}

// Router routes the views' commands and the engines' answers and events.
type Router struct {
	local  Local
	remote func() Remote // nil result: no attach service (yet)
	now    func() time.Time

	mu      sync.Mutex
	views   map[*View]struct{}
	next    int64
	pending map[int64]pend
}

type pend struct {
	v      *View
	id     int64
	sq     string
	method string
	at     time.Time
}

// pendTTL is how long an answer from a host is waited for before its entry is dropped (the page
// times the call out on its own).
const pendTTL = 2 * time.Minute

// New makes a router. remote may be nil (no attached engines).
func New(local Local, remote func() Remote) *Router {
	return &Router{local: local, remote: remote, now: time.Now, views: map[*View]struct{}{}, pending: map[int64]pend{}}
}

// View is one DevTools page.
type View struct {
	r    *Router
	name string
	send func(Out)
	q    chan job

	mu      sync.Mutex
	ss      *debug.Session
	targets map[string]bool // the hosts this view talks to: it gets their events
	closed  bool
	end     chan struct{}
}

type job struct {
	target string
	m      debug.Message
}

// View opens a view; send gets its answers and events (from any goroutine; it must not block for
// long).
func (r *Router) View(name string, send func(Out)) *View {
	v := &View{r: r, name: name, send: send, q: make(chan job, 256), targets: map[string]bool{}, end: make(chan struct{})}
	r.mu.Lock()
	r.views[v] = struct{}{}
	r.mu.Unlock()
	go v.serve()
	return v
}

// Close ends the view and its local session.
func (v *View) Close() {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	v.closed = true
	ss := v.ss
	v.ss = nil
	close(v.end)
	v.mu.Unlock()
	if ss != nil {
		ss.Close()
	}
	v.r.mu.Lock()
	delete(v.r.views, v)
	for id, p := range v.r.pending {
		if p.v == v {
			delete(v.r.pending, id)
		}
	}
	v.r.mu.Unlock()
}

func (v *View) out(o Out) {
	v.mu.Lock()
	closed := v.closed
	v.mu.Unlock()
	if !closed {
		v.send(o)
	}
}

// Send takes one command as JSON for target ("" = the window's own engine, else a squatter id).
// It never waits for an engine: the answer comes through the view's send.
func (v *View) Send(target string, raw []byte) {
	var m debug.Message
	if err := json.Unmarshal(raw, &m); err != nil || m.Method == "" {
		msg := "not a protocol command"
		if err != nil {
			msg += ": " + err.Error()
		}
		v.out(Out{Target: target, Msg: debug.Message{ID: m.ID, Error: &debug.Error{Code: debug.ErrBadRequest, Message: msg}}})
		return
	}
	if m.Method == "Debugger.stopScript" {
		go v.do(job{target, m}) // the loop may be stuck in the very script to stop
		return
	}
	select {
	case v.q <- job{target, m}:
	case <-v.end:
	default:
		v.out(Out{Target: target, Msg: debug.Message{ID: m.ID, Error: &debug.Error{Code: debug.ErrUnavailable, Message: "too many debugger commands in flight"}}})
	}
}

func (v *View) serve() {
	for {
		select {
		case j := <-v.q:
			v.do(j)
		case <-v.end:
			return
		}
	}
}

func (v *View) do(j job) {
	if j.target == "" {
		v.doLocal(j.m)
		return
	}
	v.doRemote(j.target, j.m)
}

func (v *View) fail(target string, id int64, code, msg string) {
	v.out(Out{Target: target, Msg: debug.Message{ID: id, Error: &debug.Error{Code: code, Message: msg}}})
}

func (v *View) doLocal(m debug.Message) {
	v.mu.Lock()
	ss, closed := v.ss, v.closed
	v.mu.Unlock()
	if closed {
		return
	}
	if ss == nil {
		if v.r.local == nil {
			v.fail("", m.ID, debug.ErrUnavailable, "the engine is not running")
			return
		}
		var err error
		ss, err = v.r.local(v.name, func(dm debug.Message) { v.out(Out{Msg: dm}) })
		if err != nil {
			v.fail("", m.ID, debug.ErrUnavailable, err.Error())
			return
		}
		v.mu.Lock()
		if v.closed {
			v.mu.Unlock()
			ss.Close()
			return
		}
		if v.ss != nil { // a stopScript on its own goroutine connected first
			ss.Close()
			ss = v.ss
		} else {
			v.ss = ss
		}
		v.mu.Unlock()
	}
	ss.Handle(m)
}

func (v *View) doRemote(sq string, m debug.Message) {
	var rem Remote
	if v.r.remote != nil {
		rem = v.r.remote()
	}
	if rem == nil {
		v.fail(sq, m.ID, debug.ErrUnavailable, "no attached engines")
		return
	}
	v.mu.Lock()
	v.targets[sq] = true
	v.mu.Unlock()
	orig := m.ID
	m.Params = renameParams(m.Params, func(id string) string {
		if q, name, ok := rem.HostSession(id); ok && q == sq {
			return name
		}
		return id
	})
	r := v.r
	now := r.now()
	r.mu.Lock()
	for id, p := range r.pending {
		if now.Sub(p.at) > pendTTL {
			delete(r.pending, id)
		}
	}
	r.next++
	m.ID = r.next
	r.pending[m.ID] = pend{v: v, id: orig, sq: sq, method: m.Method, at: now}
	r.mu.Unlock()
	agreed, err := rem.Devtools(sq, m)
	if err == nil && agreed {
		return
	}
	r.mu.Lock()
	delete(r.pending, m.ID)
	r.mu.Unlock()
	if err != nil {
		v.fail(sq, orig, debug.ErrUnavailable, err.Error())
		return
	}
	v.fail(sq, orig, debug.ErrForbidden, NoRemoteDebug)
}

// FromRemote takes an answer or event a squatter's link received (on the link's goroutine).
func (r *Router) FromRemote(sq string, m debug.Message) {
	var rem Remote
	if r.remote != nil {
		rem = r.remote()
	}
	win := func(name string) string {
		if name == "" || rem == nil {
			return name
		}
		return rem.WindowSession(sq, name)
	}
	if m.Method == "" { // an answer
		r.mu.Lock()
		p, ok := r.pending[m.ID]
		delete(r.pending, m.ID)
		r.mu.Unlock()
		if !ok || p.sq != sq {
			return
		}
		m.ID = p.id
		if m.Error != nil && m.Error.Code == debug.ErrForbidden {
			m.Error = &debug.Error{Code: debug.ErrForbidden, Message: NoRemoteDebug + " (" + m.Error.Message + ")"}
		}
		if m.Error == nil {
			m.Result = renameResult(p.method, m.Result, win)
		}
		p.v.out(Out{Target: sq, Msg: m})
		return
	}
	if m.Method == "Stream.msg" {
		m.Params = renameMsg(m.Params, win)
	}
	r.mu.Lock()
	var to []*View
	for v := range r.views {
		v.mu.Lock()
		if v.targets[sq] {
			to = append(to, v)
		}
		v.mu.Unlock()
	}
	r.mu.Unlock()
	for _, v := range to {
		v.out(Out{Target: sq, Msg: m})
	}
}

// LinkLost answers every command still waiting on a squatter that went away.
func (r *Router) LinkLost(sq string) {
	r.mu.Lock()
	var lost []pend
	for id, p := range r.pending {
		if p.sq == sq {
			lost = append(lost, p)
			delete(r.pending, id)
		}
	}
	r.mu.Unlock()
	for _, p := range lost {
		p.v.fail(sq, p.id, debug.ErrUnavailable, "the link to the host was lost")
	}
}

// ---- renaming ----

// renameParams renames a command's "session" parameter.
func renameParams(raw json.RawMessage, f func(string) string) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return raw
	}
	var s string
	if v, ok := obj["session"]; !ok || json.Unmarshal(v, &s) != nil || s == "" {
		return raw
	}
	n := f(s)
	if n == s {
		return raw
	}
	obj["session"], _ = json.Marshal(n)
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func renameResult(method string, raw json.RawMessage, f func(string) string) json.RawMessage {
	switch method {
	case "Stream.subscribe":
		var s devtools.Snapshot
		if json.Unmarshal(raw, &s) != nil {
			return raw
		}
		for i := range s.Net {
			s.Net[i].Session = f(s.Net[i].Session)
		}
		for i := range s.Events {
			s.Events[i].Session = f(s.Events[i].Session)
		}
		for i := range s.Logs {
			renameLog(&s.Logs[i], f)
		}
		for i := range s.Sessions {
			s.Sessions[i].Name = f(s.Sessions[i].Name)
		}
		return remarshal(raw, s)
	case "Runtime.evaluate":
		var res devtools.Result
		if json.Unmarshal(raw, &res) != nil {
			return raw
		}
		res.Session = f(res.Session)
		return remarshal(raw, res)
	}
	return raw
}

func renameLog(l *devtools.LogEntry, f func(string) string) {
	l.Session = f(l.Session)
	if l.Result != nil {
		r := *l.Result
		r.Session = f(r.Session)
		l.Result = &r
	}
}

func renameMsg(raw json.RawMessage, f func(string) string) json.RawMessage {
	var m devtools.Msg
	if json.Unmarshal(raw, &m) != nil {
		return raw
	}
	switch {
	case m.Net != nil:
		x := *m.Net
		x.Session = f(x.Session)
		m.Net = &x
	case m.Event != nil:
		x := *m.Event
		x.Session = f(x.Session)
		m.Event = &x
	case m.Log != nil:
		x := *m.Log
		renameLog(&x, f)
		m.Log = &x
	case m.Session != nil:
		x := *m.Session
		x.Name = f(x.Name)
		m.Session = &x
	}
	return remarshal(raw, m)
}

func remarshal(orig json.RawMessage, v any) json.RawMessage {
	out, err := json.Marshal(v)
	if err != nil {
		return orig
	}
	return out
}

// ErrNoLink is a Remote's error for a squatter with no live link.
var ErrNoLink = errors.New("the host is not connected")
