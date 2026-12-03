// SPDX-License-Identifier: GPL-3.0-or-later

package mxp

import (
	"bytes"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func run(t *testing.T, h *H, in []byte) (string, []telnet.Message) {
	t.Helper()
	var out bytes.Buffer
	m := telnet.NewMachine(&out, telnet.NewEnv(), []telnet.Handler{h})
	var msgs []telnet.Message
	if err := m.Feed(in, func(e telnet.Event) {
		if mm, ok := e.(telnet.Message); ok {
			msgs = append(msgs, mm)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return out.String(), msgs
}

func TestWillGetsDoAndStart(t *testing.T) {
	out, msgs := run(t, New(true), []byte{255, 251, 91, 255, 250, 91, 255, 240})
	if out != string([]byte{255, 253, 91}) {
		t.Fatalf("reply = %q, want IAC DO MXP", out)
	}
	if len(msgs) != 2 || msgs[0].Name != On || msgs[1].Name != Start {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestDoGetsWill(t *testing.T) {
	out, msgs := run(t, New(true), []byte{255, 253, 91})
	if out != string([]byte{255, 251, 91}) {
		t.Fatalf("reply = %q, want IAC WILL MXP", out)
	}
	if len(msgs) != 1 || msgs[0].Name != On {
		t.Fatalf("messages = %+v", msgs)
	}
}

func TestOffRefuses(t *testing.T) {
	out, msgs := run(t, New(false), []byte{255, 253, 91, 255, 251, 91, 255, 250, 91, 255, 240})
	if out != string([]byte{255, 252, 91, 255, 254, 91}) {
		t.Fatalf("reply = %q, want IAC WONT MXP IAC DONT MXP", out)
	}
	if len(msgs) != 0 {
		t.Fatalf("messages = %+v", msgs)
	}
}
