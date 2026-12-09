// SPDX-License-Identifier: GPL-3.0-or-later

package session

// capture.go: quiet reads (docs/design/03-go-client-api.md, "Capture: quiet reads"). Ported from
// squatClientDaemon's pkg/engine/capture.go: commands go to the game bracketed by
// "think SQUATCAP-<token>-BEGIN" / "-END" marker lines, and the game lines that arrive between the
// markers are handed to the caller instead of being shown, run through triggers or kept in
// history. Captures on one session run one at a time, first come first served; a timeout ends one
// whose END never arrives, and a marker of a failed capture that arrives late is still swallowed.
//
// The engine stays game-neutral: what the commands are (examine, &ATTR, @set) is the caller's
// business (the object editor extension, docs/design/11). A front end's line pipeline calls
// Capturer.Offer for every complete game line before its triggers; a line Offer takes is diverted.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

// Capture errors.
var (
	// ErrCaptureTimeout: the END marker did not arrive in time. Lines collected so far are dropped;
	// a marker that shows up late is still swallowed.
	ErrCaptureTimeout = errors.New("capture timed out waiting for the game")
	// ErrCaptureEnded: the session ended (or was never connected) before the capture finished.
	ErrCaptureEnded = errors.New("the session ended during the capture")
	// ErrCaptureInput: a command, marker or option is unsafe (a newline, NUL, a bad pattern).
	ErrCaptureInput = errors.New("invalid capture input")
)

// CapturePrefix starts every marker token, so a marker line is recognisable even when another
// client logged in as the same character produced it (gtf's squatcap.tf gags those).
const CapturePrefix = "SQUATCAP-"

// DefaultCaptureMarker is the marker command template: the game command that echoes its argument
// back to the player. %s is the marker token.
const DefaultCaptureMarker = "think %s"

// DefaultCaptureTimeout bounds a capture whose options give none.
const DefaultCaptureTimeout = 10 * time.Second

// MaxCaptureTimeout bounds every capture (a remote capture.run is bounded to 30 s by 05).
const MaxCaptureTimeout = 5 * time.Minute

// MaxCaptureCommands bounds the commands of one capture.
const MaxCaptureCommands = 256

// CaptureOptions tune one capture.
type CaptureOptions struct {
	// Timeout bounds the time from the capture's start (after it waited its turn) to its END
	// marker. Default DefaultCaptureTimeout, at most MaxCaptureTimeout.
	Timeout time.Duration
	// Accept is an optional regular expression (Go syntax) over a line's plain text: only lines it
	// matches belong to the capture. Lines it rejects (pages, room chatter) display as usual.
	Accept string
	// Reject is an optional regular expression (Go syntax): a line it matches is not part of the
	// capture and displays as usual, even when Accept matches it.
	Reject string
	// Color keeps the lines' colour and attributes: each captured line is its text with ANSI SGR
	// sequences (line.Line.ANSI), which CaptureTexts, a relay's answer included, carries as text and
	// CaptureSpans turns back into spans. Accept and Reject still see the plain text. It has colour
	// only if the client offers its lines with their style.
	Color bool
	// Visible lets the captured lines display and run through triggers as usual (debugging). Marker
	// lines are always swallowed.
	Visible bool
	// Marker is the marker command template for this capture ("think %s", "@pemit me=%s"); a
	// template without %s gets the token appended (after a space unless it ends with "=").
	// Default: the Capturer's (SetMarker), else DefaultCaptureMarker.
	Marker string
	// Token overrides the random marker token (tests); it must start with CapturePrefix.
	Token string
}

// CapturerOptions connect a Capturer to its session.
type CapturerOptions struct {
	// Send sends one line to the game with no local echo, no scripts and no history (required).
	Send func(text string) error
	// After runs fn after d on the goroutine that calls Offer (the engine loop) and returns a stop
	// function (required for timeouts; nil: captures never time out).
	After func(d time.Duration, fn func()) (stop func())
}

// Capturer is one session's capture machinery. Its methods are safe from any goroutine; done
// callbacks run on the goroutine that completes the capture (Offer's, the timer's or End's, all
// the engine loop in a front end), never with the Capturer's lock held.
type Capturer struct {
	o CapturerOptions

	mu     sync.Mutex
	active *capReq
	queue  []*capReq
	stale  []string // tokens of failed captures whose markers may still arrive
	marker string
	ended  bool
}

type capReq struct {
	cmds          []string
	base          string
	begin, end    string
	marker        string
	accept        *regexp.Regexp
	reject        *regexp.Regexp
	visible       bool
	color         bool
	timeout       time.Duration
	collecting    bool
	lines         []line.Line
	stop          func()
	done          func([]line.Line, error)
	sent, settled bool
}

const maxStale = 16

// NewCapturer returns a session's capturer.
func NewCapturer(o CapturerOptions) *Capturer { return &Capturer{o: o} }

// CheckCaptureLine reports text that would not go to the game as exactly one line.
func CheckCaptureLine(t string) error {
	for _, r := range t {
		if r == '\n' || r == '\r' || r == 0 || (r < 0x20 && r != '\t') || r == 0x7f {
			return fmt.Errorf("%w: control character %q", ErrCaptureInput, r)
		}
	}
	return nil
}

// SetMarker sets the session's marker command template ("say %s" for a game with no think); ""
// restores DefaultCaptureMarker.
func (c *Capturer) SetMarker(template string) error {
	if err := CheckCaptureLine(template); err != nil {
		return err
	}
	c.mu.Lock()
	c.marker = strings.TrimSpace(template)
	c.mu.Unlock()
	return nil
}

// Marker is the session's marker template.
func (c *Capturer) Marker() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.marker == "" {
		return DefaultCaptureMarker
	}
	return c.marker
}

// markerLine is the marker command for one token.
func markerLine(template, token string) string {
	if strings.Contains(template, "%s") {
		return strings.Replace(template, "%s", token, 1)
	}
	if strings.HasSuffix(template, "=") {
		return template + token
	}
	return template + " " + token
}

// NewCaptureToken returns a fresh random marker token.
func NewCaptureToken() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return CapturePrefix + hex.EncodeToString(b[:])
}

// Capture sends cmds bracketed by the marker lines and calls done once with the game lines that
// arrived between the markers (and passed o.Accept), or an error. An input error is reported
// before anything is queued, and done is then called before Capture returns.
func (c *Capturer) Capture(cmds []string, o CaptureOptions, done func([]line.Line, error)) {
	if done == nil {
		done = func([]line.Line, error) {}
	}
	r, err := c.prepare(cmds, o)
	if err != nil {
		done(nil, err)
		return
	}
	r.done = done
	c.mu.Lock()
	if c.ended {
		c.mu.Unlock()
		done(nil, ErrCaptureEnded)
		return
	}
	if c.active != nil {
		c.queue = append(c.queue, r)
		c.mu.Unlock()
		return
	}
	c.active = r
	c.mu.Unlock()
	c.start(r)
}

func (c *Capturer) prepare(cmds []string, o CaptureOptions) (*capReq, error) {
	if len(cmds) > MaxCaptureCommands {
		return nil, fmt.Errorf("%w: %d commands, at most %d", ErrCaptureInput, len(cmds), MaxCaptureCommands)
	}
	for _, cmd := range cmds {
		if err := CheckCaptureLine(cmd); err != nil {
			return nil, err
		}
	}
	tmpl := strings.TrimSpace(o.Marker)
	if tmpl == "" {
		tmpl = c.Marker()
	}
	if err := CheckCaptureLine(tmpl); err != nil {
		return nil, err
	}
	if strings.Count(tmpl, "%s") > 1 {
		return nil, fmt.Errorf("%w: the marker template has more than one %%s", ErrCaptureInput)
	}
	base := o.Token
	if base == "" {
		base = NewCaptureToken()
	} else if !strings.HasPrefix(base, CapturePrefix) || CheckCaptureLine(base) != nil || strings.ContainsAny(base, " ;[]{}()%\\,=") {
		return nil, fmt.Errorf("%w: token", ErrCaptureInput)
	}
	r := &capReq{cmds: cmds, base: base, begin: base + "-BEGIN", end: base + "-END", marker: tmpl, visible: o.Visible, color: o.Color}
	if o.Accept != "" {
		re, err := regexp.Compile(o.Accept)
		if err != nil {
			return nil, fmt.Errorf("%w: accept: %v", ErrCaptureInput, err)
		}
		r.accept = re
	}
	if o.Reject != "" {
		re, err := regexp.Compile(o.Reject)
		if err != nil {
			return nil, fmt.Errorf("%w: reject: %v", ErrCaptureInput, err)
		}
		r.reject = re
	}
	r.timeout = o.Timeout
	if r.timeout <= 0 {
		r.timeout = DefaultCaptureTimeout
	}
	r.timeout = min(r.timeout, MaxCaptureTimeout)
	return r, nil
}

// start sends r's lines and arms its timer; r is the active capture.
func (c *Capturer) start(r *capReq) {
	if c.o.After != nil {
		stop := c.o.After(r.timeout, func() { c.fail(r, ErrCaptureTimeout) })
		c.mu.Lock()
		if r.settled {
			c.mu.Unlock()
			stop()
		} else {
			r.stop = stop
			c.mu.Unlock()
		}
	}
	all := make([]string, 0, len(r.cmds)+2)
	all = append(all, markerLine(r.marker, r.begin))
	all = append(all, r.cmds...)
	all = append(all, markerLine(r.marker, r.end))
	for i, l := range all {
		err := c.o.Send(l)
		if i == 0 {
			c.mu.Lock()
			r.sent = err == nil
			c.mu.Unlock()
		}
		if err != nil {
			c.fail(r, err)
			return
		}
	}
}

// fail ends r with err (idempotent).
func (c *Capturer) fail(r *capReq, err error) {
	c.mu.Lock()
	next := c.settleLocked(r, err)
	c.mu.Unlock()
	c.finish(r, next)
}

// settleLocked takes r out of the queue and returns the capture to start next (nil: none).
func (c *Capturer) settleLocked(r *capReq, err error) *capReq {
	if r.settled {
		return nil
	}
	r.settled = true
	if err != nil {
		r.lines = nil
		if r.sent {
			c.stale = append(c.stale, r.base)
			if over := len(c.stale) - maxStale; over > 0 {
				c.stale = c.stale[over:]
			}
		}
	}
	r.done = wrapErr(r.done, err)
	if c.active != r {
		for i, q := range c.queue {
			if q == r {
				c.queue = append(c.queue[:i], c.queue[i+1:]...)
				break
			}
		}
		return nil
	}
	c.active = nil
	if c.ended || len(c.queue) == 0 {
		return nil
	}
	c.active, c.queue = c.queue[0], c.queue[1:]
	return c.active
}

// wrapErr binds the error a settled capture reports.
func wrapErr(done func([]line.Line, error), err error) func([]line.Line, error) {
	if err == nil {
		return done
	}
	return func([]line.Line, error) { done(nil, err) }
}

// finish runs r's done and starts next, outside the lock.
func (c *Capturer) finish(r *capReq, next *capReq) {
	c.mu.Lock()
	stop, d, lines := r.stop, r.done, r.lines
	r.stop, r.done = nil, nil
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
	if d != nil {
		d(lines, nil)
	}
	if next != nil {
		c.start(next)
	}
}

// Busy reports whether a capture is running or waiting.
func (c *Capturer) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active != nil || len(c.queue) > 0
}

// End fails the running and waiting captures with ErrCaptureEnded (the session ended); later
// captures fail at once. Reset makes the capturer usable again (a new connection).
func (c *Capturer) End() {
	c.mu.Lock()
	c.ended = true
	var all []*capReq
	if c.active != nil {
		all = append(all, c.active)
	}
	all = append(all, c.queue...)
	for _, r := range all {
		c.settleLocked(r, ErrCaptureEnded)
	}
	c.active, c.queue = nil, nil
	c.mu.Unlock()
	for _, r := range all {
		c.finish(r, nil)
	}
}

// Reset readies an ended capturer for a new connection (stale tokens are forgotten).
func (c *Capturer) Reset() {
	c.mu.Lock()
	c.ended, c.stale = false, nil
	c.mu.Unlock()
}

// Offer is called by the line pipeline for every complete game line before triggers, display and
// history. It returns true when the line belongs to a capture (a marker, or a collected line that
// is not Visible) and must go no further.
func (c *Capturer) Offer(l line.Line) bool {
	if l.Prompt {
		return false
	}
	c.mu.Lock()
	if c.active == nil && len(c.stale) == 0 {
		c.mu.Unlock()
		return false
	}
	plain := l.Text()
	if c.active == nil && !strings.Contains(plain, CapturePrefix) {
		c.mu.Unlock()
		return false
	}
	if r := c.active; r != nil {
		switch {
		case strings.Contains(plain, r.begin):
			r.collecting = true
			c.mu.Unlock()
			return true
		case strings.Contains(plain, r.end):
			if !r.collecting {
				c.mu.Unlock()
				return true
			}
			next := c.settleLocked(r, nil)
			c.mu.Unlock()
			c.finish(r, next)
			return true
		case r.collecting && (r.accept == nil || r.accept.MatchString(plain)) && (r.reject == nil || !r.reject.MatchString(plain)):
			kept := l
			if r.color {
				kept = line.Line{Spans: []line.Span{{Text: l.ANSI(nil)}}}
			}
			r.lines = append(r.lines, kept)
			c.mu.Unlock()
			return !r.visible
		}
	}
	defer c.mu.Unlock()
	if !strings.Contains(plain, CapturePrefix) {
		return false
	}
	for _, t := range c.stale {
		if strings.Contains(plain, t) {
			return true
		}
	}
	return false
}

// StyledText is one run of a captured line with its style, as scripts and the window's pages write
// spans: fg and bg are a palette index or "#rrggbb", absent for the default.
type StyledText struct {
	S     string `json:"s"`
	Fg    any    `json:"fg,omitempty"`
	Bg    any    `json:"bg,omitempty"`
	B     bool   `json:"b,omitempty"`
	Dim   bool   `json:"dim,omitempty"`
	I     bool   `json:"i,omitempty"`
	U     bool   `json:"u,omitempty"`
	St    bool   `json:"st,omitempty"`
	Blink bool   `json:"blink,omitempty"`
	Rev   bool   `json:"rev,omitempty"`
}

// CaptureSpans is the styled runs of the lines of a Color capture, one list per line.
func CaptureSpans(ls []line.Line) [][]StyledText {
	color := func(c line.Color) any {
		switch c.Kind {
		case line.Indexed:
			return int(c.Index)
		case line.RGB:
			return fmt.Sprintf("#%06x", c.RGB)
		}
		return nil
	}
	out := make([][]StyledText, len(ls))
	for i, l := range ls {
		d := line.NewDecoder(line.Options{MXP: line.Off, Pueblo: line.Off})
		runs := []StyledText{}
		for _, x := range d.Decode(l.Text()).Lines {
			for _, s := range x.Spans {
				if s.Text == "" {
					continue
				}
				runs = append(runs, StyledText{S: s.Text, Fg: color(s.Fg), Bg: color(s.Bg),
					B: s.Attr&line.Bold != 0, Dim: s.Attr&line.Dim != 0, I: s.Attr&line.Italic != 0, U: s.Attr&line.Underline != 0,
					St: s.Attr&line.Strike != 0, Blink: s.Attr&line.Blink != 0, Rev: s.Attr&line.Reverse != 0})
			}
		}
		out[i] = runs
	}
	return out
}

// CaptureTexts is the plain text of captured lines (what scripts receive).
func CaptureTexts(ls []line.Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.Text()
	}
	return out
}
