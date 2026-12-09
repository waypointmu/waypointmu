// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// capture.go: the ext.head feature capture (docs/design/05-forwarding.md, "Remote capture"). An
// extension in an attached client (the object editor, docs/design/11) asks for a quiet read on a
// session the engine holds: capture.run {session, cmds, timeout, accept}; the holding engine runs
// session.Capturer there with the same marker rules and answers capture.result {lines} or
// {error, message}. Captured lines are not entries: they are never retained, replayed or shown to
// another head. The client's engine checks the extension's session:capture grant before it asks;
// the holding engine checks the device's role (operator) and that the session is visible to it.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// FeatCapture is the feature.
const FeatCapture = "capture"

// Message types.
const (
	TCaptureRun    = "capture.run"    // to the engine, with an id
	TCaptureResult = "capture.result" // to the head: the answer (reqId)
)

// MaxRemoteCaptureTimeout bounds capture.run's timeout (05).
const MaxRemoteCaptureTimeout = 30 * time.Second

// capture.result error codes (05).
const (
	CaptureErrTimeout   = "timeout"
	CaptureErrForbidden = "forbidden"
	CaptureErrNoSession = "no_session"
	CaptureErrBad       = "bad_request"
	CaptureErrInternal  = "internal"
)

// CaptureRunMsg asks the engine for a quiet read on one of its sessions.
type CaptureRunMsg struct {
	V       int      `json:"v"`
	T       string   `json:"t"`
	ID      string   `json:"id,omitempty"`
	Session string   `json:"session"`
	Cmds    []string `json:"cmds"`
	Timeout int      `json:"timeout,omitempty"` // ms, at most 30000
	Accept  string   `json:"accept,omitempty"`  // a regular expression (Go syntax)
	Marker  string   `json:"marker,omitempty"`  // the marker command template ("think %s")
	Reject  string   `json:"reject,omitempty"`  // lines it matches stay on screen (a newer engine)
	Color   bool     `json:"color,omitempty"`   // the lines come with ANSI colour (a newer engine)
}

// CaptureResultMsg is the answer: the captured lines' plain text, or an error code and message.
type CaptureResultMsg struct {
	V       int      `json:"v"`
	T       string   `json:"t"`
	ReqID   string   `json:"reqId,omitempty"`
	Lines   []string `json:"lines,omitempty"`
	Error   string   `json:"error,omitempty"`
	Message string   `json:"message,omitempty"`
}

// ErrNoCapture is what Link.Capture returns when the engine does not serve the feature.
var ErrNoCapture = errors.New("the engine that holds this world is too old for quiet reads from here (update it to a newer wpmu)")

// ErrCaptureForbidden is a capture.result's forbidden: the device may not read this session.
var ErrCaptureForbidden = errors.New("this device may not read that world quietly")

// CaptureErrCode is the capture.result code of a capture's error.
func CaptureErrCode(err error) string {
	switch {
	case errors.Is(err, session.ErrCaptureTimeout):
		return CaptureErrTimeout
	case errors.Is(err, session.ErrCaptureEnded), errors.Is(err, session.ErrNotConnected):
		return CaptureErrNoSession
	case errors.Is(err, session.ErrCaptureInput):
		return CaptureErrBad
	case errors.Is(err, ErrCaptureForbidden):
		return CaptureErrForbidden
	}
	return CaptureErrInternal
}

// captureErr turns a capture.result's code back into the session package's errors.
func captureErr(code, msg string) error {
	var base error
	switch code {
	case CaptureErrTimeout:
		base = session.ErrCaptureTimeout
	case CaptureErrNoSession:
		base = session.ErrCaptureEnded
	case CaptureErrBad:
		base = session.ErrCaptureInput
	case CaptureErrForbidden:
		base = ErrCaptureForbidden
	default:
		if msg == "" {
			msg = code
		}
		return errors.New(msg)
	}
	if msg == "" || msg == base.Error() {
		return base
	}
	return &captureError{base: base, msg: msg}
}

type captureError struct {
	base error
	msg  string
}

func (e *captureError) Error() string { return e.msg }
func (e *captureError) Unwrap() error { return e.base }

// handleCapture serves capture.run (on p's reader goroutine): Server.Capture runs on the loop and
// answers when the capture ends.
func (s *Server) handleCapture(r *Head, p wire.Peer, t, reqID string, raw []byte) (bool, error) {
	if t != TCaptureRun {
		return false, nil
	}
	if !r.Has(FeatCapture) || s.Capture == nil {
		return true, unagreed(t)
	}
	var m CaptureRunMsg
	if json.Unmarshal(raw, &m) != nil || m.Session == "" || len(m.Session) > 256 || len(m.Cmds) > session.MaxCaptureCommands ||
		m.Timeout < 0 || len(m.Accept) > 4096 || len(m.Reject) > 4096 || len(m.Marker) > 256 {
		return true, bad(t)
	}
	reply := func(lines []string, err error) {
		msg := CaptureResultMsg{V: proto.Version, T: TCaptureResult, ReqID: reqID, Lines: lines}
		if err != nil {
			msg.Lines, msg.Error, msg.Message = nil, CaptureErrCode(err), err.Error()
		}
		p.Send(msg)
	}
	if RoleOf(p) < head.Operator {
		reply(nil, ErrCaptureForbidden)
		return true, nil
	}
	o := session.CaptureOptions{Timeout: min(time.Duration(m.Timeout)*time.Millisecond, MaxRemoteCaptureTimeout),
		Accept: m.Accept, Reject: m.Reject, Color: m.Color, Marker: m.Marker}
	if o.Timeout == 0 {
		o.Timeout = session.DefaultCaptureTimeout
	}
	s.Post(func() { s.Capture(p, m.Session, m.Cmds, o, reply) })
	return true, nil
}

// Capture asks the engine for a quiet read on one of its sessions and waits for the lines (their
// plain text). Errors wrap session.ErrCaptureTimeout, ErrCaptureEnded (no such session, or it
// ended), ErrCaptureInput, or are ErrCaptureForbidden; ErrNoCapture: the engine does not serve the
// feature. o.Visible is not sent: a remote capture never shows its lines.
func (l *Link) Capture(ctx context.Context, sess string, cmds []string, o session.CaptureOptions) ([]string, error) {
	if !l.Has(FeatCapture) {
		return nil, ErrNoCapture
	}
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	if c == nil {
		return nil, wire.ErrClosed
	}
	ms := int(min(o.Timeout, MaxRemoteCaptureTimeout) / time.Millisecond)
	v, err := c.RawRequest(ctx, TCaptureRun, fields(CaptureRunMsg{Session: sess, Cmds: cmds, Timeout: ms, Accept: o.Accept, Reject: o.Reject, Color: o.Color, Marker: o.Marker}))
	if err != nil {
		return nil, err
	}
	e, ok := v.(wire.Ext)
	if !ok || e.T != TCaptureResult {
		return nil, errors.New("the engine answered something else")
	}
	var m CaptureResultMsg
	if err := json.Unmarshal(e.Raw, &m); err != nil {
		return nil, err
	}
	if m.Error != "" {
		return nil, captureErr(m.Error, m.Message)
	}
	if m.Lines == nil {
		m.Lines = []string{}
	}
	return m.Lines, nil
}
