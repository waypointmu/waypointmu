// SPDX-License-Identifier: GPL-3.0-or-later

// Package mxp negotiates telnet option 91 (MXP). The markup itself is parsed by the line package's
// Decoder; this handler only reports when MXP turns on or off, so the session can call
// Decoder.EnableMXP. Both forms games use are accepted: server WILL (we answer DO) and server DO
// (we answer WILL). MXP starts on the server's empty subnegotiation or as soon as the option is on.
//
// The connection stack does not import this package yet (net/conn.go): wiring MXP into sessions
// and wpmu is a later step (line/README.md), so wpmu keeps refusing option 91 until then.
package mxp

import "github.com/itsnotyoutoday/waypointmu/net/telnet"

func init() { telnet.Register(func() telnet.Handler { return New(true) }) }

// H is the option 91 handler. With enabled false (mxp=off) it refuses the option.
type H struct{ enabled bool }

// New returns a handler; enabled false refuses MXP (WONT/DONT).
func New(enabled bool) *H { return &H{enabled: enabled} }

// Message names emitted as telnet.Message{Proto: "mxp", Name: ...}.
const (
	On    = "on"    // the option turned on
	Off   = "off"   // the option turned off
	Start = "start" // the server's empty subnegotiation: MXP starts now
)

func (*H) Option() byte { return telnet.OptMXP }
func (*H) Name() string { return "mxp" }
func (h *H) Policy() telnet.Policy {
	return telnet.Policy{AcceptUs: h.enabled, AcceptThem: h.enabled}
}

func (h *H) OnNegotiate(s *telnet.Session, side telnet.Side, on bool) {
	name := Off
	if on {
		name = On
	}
	s.Emit(telnet.Message{Proto: "mxp", Name: name})
}

func (h *H) OnSubneg(s *telnet.Session, data []byte) bool {
	if h.enabled {
		s.Emit(telnet.Message{Proto: "mxp", Name: Start})
	}
	return true
}
