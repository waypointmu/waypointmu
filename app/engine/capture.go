// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// capture.go: quiet reads (waypointmu docs/design/03 "Capture", 05 capture, 11 step 2). A script
// sends commands to the game and gets their answer without it being shown, triggered on or kept
// in the history: wpmu.session.capture in Lua and JS. Each direct connection has a
// session.Capturer, offered every complete game line before anything else sees it (processLine);
// a world a relay holds captures in the relay's engine over SWP (the attach link's Capture,
// remote.Link.Capture), which diverts the lines there.

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	wline "github.com/waypointmu/waypointmu/line"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/perm"
	wsess "github.com/waypointmu/waypointmu/session"
)

// captureWhy is what the permission prompt says session:capture does.
const captureWhy = "send commands to the game quietly and read their answers (neither is shown)"

// newCapturer is a connection's capturer: its marker and commands go straight to the game (no
// echo, scripts or history); timeouts run on the loop.
func (e *Engine) newCapturer(s *session) *wsess.Capturer {
	return wsess.NewCapturer(wsess.CapturerOptions{
		Send: func(text string) error {
			return s.write(func(c *gnet.Conn) error { return c.SendLine(text) })
		},
		After: func(d time.Duration, fn func()) func() {
			t := time.AfterFunc(d, func() { e.post(fn) })
			return func() { t.Stop() }
		},
	})
}

// captureOffer gives a complete game line to the session's capturer first: true when it belongs
// to a capture and goes no further. The line keeps its style, which a capture may ask for.
func (e *Engine) captureOffer(s *session, spans []gui.Span) bool {
	if s.cap == nil {
		return false
	}
	return s.cap.Offer(wline.Line{Spans: lineSpans(spans)})
}

// lineSpans is the window's spans as the engine's line spans (links are not carried).
func lineSpans(in []gui.Span) []wline.Span {
	color := func(v any) wline.Color {
		switch c := v.(type) {
		case int:
			return wline.IndexColor(uint8(c))
		case string:
			if n, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32); err == nil {
				return wline.RGBColor(uint32(n))
			}
		}
		return wline.Color{}
	}
	out := make([]wline.Span, len(in))
	for i, s := range in {
		out[i] = wline.Span{Text: s.S, Fg: color(s.Fg), Bg: color(s.Bg)}
		for _, a := range []struct {
			on  bool
			bit wline.Attr
		}{{s.B, wline.Bold}, {s.Dim, wline.Dim}, {s.I, wline.Italic}, {s.U, wline.Underline}, {s.St, wline.Strike}, {s.Blink, wline.Blink}, {s.Rev, wline.Reverse}} {
			if a.on {
				out[i].Attr |= a.bit
			}
		}
	}
	return out
}

// capture runs a quiet read in world: a direct connection's capturer, or the relay's for an
// attached world. done runs once, on the loop.
func (e *Engine) capture(world string, cmds []string, o wsess.CaptureOptions, done func([]wline.Line, error)) {
	if aw := e.attached(world); aw != nil {
		if aw.link == nil || !aw.open {
			done(nil, wsess.ErrCaptureEnded)
			return
		}
		aw.link.Capture(aw.key, cmds, o, func(texts []string, err error) {
			e.post(func() {
				if err != nil {
					done(nil, err)
					return
				}
				ls := make([]wline.Line, len(texts))
				for i, t := range texts {
					ls[i] = wline.Line{Spans: []wline.Span{{Text: t}}}
				}
				done(ls, nil)
			})
		})
		return
	}
	s := e.sessions[world]
	if s == nil || !s.open() || s.cap == nil {
		done(nil, wsess.ErrCaptureEnded)
		return
	}
	s.cap.Capture(cmds, o, done)
}

// Capture is the app's own quiet read in world (no permission prompt: the caller is the app itself, for
// example the desktop client's gmpp tools). It is safe from any goroutine: the work is posted to the
// loop, and done runs there once.
func (e *Engine) Capture(world string, cmds []string, o wsess.CaptureOptions, done func([]wline.Line, error)) {
	e.post(func() { e.capture(world, cmds, o, done) })
}

// Capture implements lua.CaptureHost: the owner needs session:capture (implicit for a world
// package in its own world; the player's own scripts always may).
func (h luaHost) Capture(world, owner string, cmds []string, o wsess.CaptureOptions, done func([]wline.Line, error)) {
	e := h.e
	if world == "" {
		world = h.w
	}
	p := e.principal(world, owner)
	if p.Kind == perm.User {
		e.capture(world, cmds, o, done)
		return
	}
	e.scr().pm.Request(p, perm.SessionCapture, captureWhy, func(granted bool) {
		if !granted {
			done(nil, errors.New("permission: session:capture was refused"))
			return
		}
		e.capture(world, cmds, o, done)
	})
}

// Capture implements js.CaptureHost (the realm checked session:capture already).
func (j jsSessions) Capture(world string, cmds []string, o wsess.CaptureOptions, done func([]wline.Line, error)) {
	j.e.capture(world, cmds, o, done)
}

var (
	_ lua.CaptureHost = luaHost{}
	_ js.CaptureHost  = jsSessions{}
)
