// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// fakeSession is the spec harness's game session: offline, so feedTelnet works, and built on the
// real engine path a client's session uses: net.Loopback (telnet machine, charset decoder), lines
// split at LF (a GA/EOR prompt or the posting timeout ends a partial one), line.Decoder for ANSI,
// then the Lua runtime's OnLine (Layer.Line: the main console and the triggers).
type fakeSession struct {
	rt        *lua.Runtime
	lb        *net.Loopback
	connected bool
	pend      string // the line the game has not finished
	dec       *line.Decoder
	postGen   int // the posting timer's generation
}

// postingTimeout is cTelnet's mTimeOut: a partial line the game has been quiet on for this long is
// shown (and run through the triggers) as it is.
const postingTimeout = 300 * time.Millisecond

func (h *fakeHost) session() *fakeSession {
	if h.sess.lb == nil {
		h.sess.lb = net.NewLoopback(net.Options{})
		h.sess.dec = line.NewDecoder(line.Options{MXP: line.Off, Pueblo: line.Off})
	}
	return &h.sess
}

func (h *fakeHost) Charset(string) string { return h.session().lb.Charset() }

func (h *fakeHost) SetCharset(_ string, name string) error { return h.session().lb.SetCharset(name) }

func (h *fakeHost) CharacterName(string) string { return "" }

func (h *fakeHost) Latency(string) time.Duration { return 0 }

func (h *fakeHost) Disconnect(world string) error {
	s := h.session()
	if !s.connected {
		return nil
	}
	s.connected = false
	if s.rt != nil {
		s.rt.FireEventFor(world, "disconnect", map[string]any{"world": world}, true)
	}
	return nil
}

func (h *fakeHost) Feed(world string, data []byte) error {
	s := h.session()
	if s.connected {
		return lua.ErrFeedConnected
	}
	return s.lb.Feed(data, func(ev net.Event) { h.onEvent(world, ev) })
}

// onEvent is the client's connection event handler.
func (h *fakeHost) onEvent(world string, ev net.Event) {
	s := h.session()
	switch e := ev.(type) {
	case net.Text:
		s.pend += string(e.Data)
		for {
			i := strings.IndexByte(s.pend, '\n')
			if i < 0 {
				break
			}
			l := strings.TrimRight(s.pend[:i], "\r")
			s.pend = s.pend[i+1:]
			h.gameLine(world, l, false)
		}
		s.postGen++
		if s.pend != "" {
			gen := s.postGen
			h.Schedule(postingTimeout, func() {
				if s.postGen == gen && s.pend != "" {
					// an escape sequence the pause split waits for the rest of the line
					cut := line.OpenSequence(s.pend)
					l := s.pend[:cut]
					s.pend = s.pend[cut:]
					if l != "" {
						h.gameLine(world, l, false)
					}
				}
			})
		}
	case net.Prompt:
		s.postGen++
		l := s.pend
		s.pend = ""
		h.gameLine(world, l, true)
	case net.Message:
		if e.Proto == "gmcp" && s.rt != nil {
			s.rt.FireEventFor(world, "gmcp", proto.GmcpMsg{Session: world, Package: e.Name, Data: []byte(e.Raw)}, true)
		}
	}
}

// gameLine runs one line through ANSI decoding and the scripts, as a client does.
func (h *fakeHost) gameLine(world, raw string, prompt bool) {
	s := h.session()
	if s.rt == nil {
		return
	}
	var spans []proto.Span
	for _, l := range s.dec.Decode(raw).Lines {
		spans = append(spans, SpansOfLine(l)...)
	}
	res := s.rt.OnLine(world, proto.Line{Spans: spans, Prompt: prompt}, true)
	if !res.Gag {
		h.echoes = append(h.echoes, res.Spans)
	}
	h.echoes = append(h.echoes, res.After...)
}

// errNotConnected is the fake's sendGMCP refusal while offline.
var errNotConnected = errors.New("not connected to game server - connect first before sending GMCP")
