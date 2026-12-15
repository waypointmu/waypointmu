// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package tlsmigrate

import (
	stdtls "crypto/tls"
	"errors"
	"net"
)

// A browser has no sockets to speak TLS over (the relay does that) and no second process to hand a
// session to, so the web build leaves the patched copy of crypto/tls out. These stand in for it.

// Conn is a TLS connection; in a browser none is ever made.
type Conn struct{ *stdtls.Conn }

// State is never exported in a browser.
type State struct{}

// ErrUnsupported: a session cannot be handed over here.
var ErrUnsupported = errors.New("tlsmigrate: not available in a browser")

func (*Conn) ExportState() (*State, error)    { return nil, ErrUnsupported }
func (c *Conn) Discard() error                { return c.Close() }
func (*State) MarshalBinary() ([]byte, error) { return nil, ErrUnsupported }
func (*State) Zero()                          {}

func Unmarshal([]byte) (*State, error)                       { return nil, ErrUnsupported }
func Client(net.Conn, *stdtls.Config) (*Conn, error)         { return nil, ErrUnsupported }
func Import(net.Conn, *stdtls.Config, *State) (*Conn, error) { return nil, ErrUnsupported }
func IsUnsupported(err error) bool                           { return errors.Is(err, ErrUnsupported) }
