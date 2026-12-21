// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package ttype implements TERMINAL-TYPE (RFC 1091) with MTTS (Mud Terminal
// Type Standard): the client answers successive SEND requests, first
// with its own name in upper case (WAYPOINTMU for the desktop client, WPMU for the terminal client; TINYFUGUE
// only when a client has no name), then the terminal type, then "MTTS <bits>", then "WPMU". Servers decide
// prompts from negotiation (EOR, GA, SGA) and use the name only as a fallback. The trailing "WPMU" is for
// servers that read the whole cycle and want to enable wpmu-specific features.
package ttype

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/net/telnet"
)

func init() { telnet.Register(func() telnet.Handler { return &H{} }) }

// MTTS capability bits.
const (
	ANSI      = 1
	VT100     = 2
	UTF8      = 4
	Color256  = 8
	Mouse     = 16
	OSCPalete = 32
	Screen    = 64
	Proxy     = 128
	TrueColor = 256
	MNES      = 512
	MSLP      = 1024
	SSL       = 2048
)

// H is the handler.
type H struct{ step int }

func (*H) Option() byte { return telnet.OptTType }
func (*H) Name() string { return "ttype" }
func (*H) Policy() telnet.Policy {
	return telnet.Policy{AcceptUs: true}
}
func (h *H) OnNegotiate(s *telnet.Session, side telnet.Side, on bool) {
	if side == telnet.Us && on {
		h.step = 0
	}
}

// Bits computes the MTTS bitvector for env.
func Bits(e telnet.EnvInfo) int {
	b := ANSI | VT100
	if e.UTF8 {
		b |= UTF8
	}
	if e.Color256 {
		b |= Color256
	}
	if e.TrueColor {
		b |= TrueColor
	}
	if e.TLS {
		b |= SSL
	}
	if e.ScreenReader {
		b |= Screen // MTTS: the player uses a screen reader
	}
	return b
}

// Replies returns the cycle of answers for env.
func Replies(e telnet.EnvInfo) []string {
	term := strings.ToUpper(e.TermName)
	if term == "" {
		term = "ANSI"
	}
	// MTTS order: client name, terminal type, capability bits (Evennia and others read the cycle strictly in
	// that order). Then our own name for a server that keeps asking until an answer repeats, so it can
	// switch on gtf-specific features; servers that stop after three answers never see it.
	return []string{clientAnswer(e), term, "MTTS " + strconv.Itoa(Bits(e)), "WPMU"}
}

// clientAnswer is the first answer: the client's own name in upper case (the desktop client is "WAYPOINTMU",
// the terminal client "WPMU"), TINYFUGUE only when the client has no name of its own. Servers decide prompts
// from telnet negotiation (EOR, GA, SGA) first and from this name only as a fallback.
func clientAnswer(e telnet.EnvInfo) string {
	if n := strings.ToUpper(strings.TrimSpace(e.ClientName)); n != "" {
		return n
	}
	return "TINYFUGUE"
}

func (h *H) OnSubneg(s *telnet.Session, data []byte) bool {
	if len(data) != 1 || data[0] != 1 { // SEND
		return true
	}
	if !s.Enabled(telnet.OptTType, telnet.Us) {
		return true
	}
	r := Replies(s.Env().Snapshot())
	i := h.step
	if i >= len(r) {
		i = len(r) - 1
	} else {
		h.step++
	}
	s.Subneg(telnet.OptTType, append([]byte{0}, r[i]...)) // IS
	return true
}

// SaveState and LoadState carry the position in the answer cycle across /restart.
func (h *H) SaveState() []byte { b, _ := json.Marshal(h.step); return b }
func (h *H) LoadState(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err != nil || n < 0 || n > 16 {
		return telnet.ErrBadState
	}
	h.step = n
	return nil
}
