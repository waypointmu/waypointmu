// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package gmcp implements the Generic MUD Communication Protocol's telnet side (option 201):
// "Package.Name <json>" packets in IAC SB 201 ... IAC SE. It accepts the option, turns incoming
// packets into telnet.Message{Proto:"gmcp"} events and sends packets. What the client says once
// GMCP is on (Core.Hello, Core.Supports.Set/Add/Remove) belongs to the engine's GMCP layer,
// github.com/itsnotyoutoday/waypointmu/gmcp, which sends it through Send when the option turns on.
package gmcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func init() { telnet.Register(func() telnet.Handler { return New() }) }

// H is the handler.
type H struct{}

// New returns a handler.
func New() *H { return &H{} }

func (*H) Option() byte { return telnet.OptGMCP }
func (*H) Name() string { return "gmcp" }
func (*H) Policy() telnet.Policy {
	return telnet.Policy{AcceptThem: true}
}

// OnNegotiate does nothing: the option change reaches the connection's owner as an OptionChange
// event, and the engine's GMCP layer sends Core.Hello and Core.Supports.Set from there.
func (h *H) OnNegotiate(s *telnet.Session, side telnet.Side, on bool) {}

// Split separates "Package.Name json" into its parts.
func Split(p string) (name, js string) {
	p = strings.TrimSpace(p)
	if i := strings.IndexAny(p, " \t"); i >= 0 {
		return p[:i], strings.TrimSpace(p[i+1:])
	}
	return p, ""
}

func (h *H) OnSubneg(s *telnet.Session, data []byte) bool {
	name, js := Split(string(data))
	if name == "" {
		return true
	}
	var v any
	if js != "" {
		if err := json.Unmarshal([]byte(js), &v); err != nil {
			v = js // not JSON: pass the text through
		}
	}
	s.Emit(telnet.Message{Proto: "gmcp", Name: name, Value: v, Raw: js})
	return true
}

// Send transmits a GMCP packet. value may be a string holding JSON text
// (sent verbatim if valid JSON), nil (no payload) or any marshalable value.
func (h *H) Send(s *telnet.Session, name string, value any) error {
	if !s.Enabled(telnet.OptGMCP, telnet.Them) {
		return fmt.Errorf("gmcp: not negotiated")
	}
	var js string
	switch v := value.(type) {
	case nil:
	case string:
		if json.Valid([]byte(v)) {
			js = v
		} else {
			b, _ := json.Marshal(v)
			js = string(b)
		}
	case []byte:
		js = string(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		js = string(b)
	}
	p := name
	if js != "" {
		p += " " + js
	}
	s.Subneg(telnet.OptGMCP, []byte(p))
	return nil
}
