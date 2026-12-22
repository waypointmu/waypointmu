// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package wire

import (
	"errors"
	"testing"

	"github.com/coder/websocket"
)

func TestParseLost(t *testing.T) {
	for _, in := range []string{`{"type":"lost","id":"s1","start":1}`, `{"t":"lost","session":"s1"}`} {
		l, ok := parseLost([]byte(in))
		if !ok || l.Session != "s1" || string(l.Frame) != in {
			t.Errorf("%s: %+v %v", in, l, ok)
		}
	}
	for _, in := range []string{`{"t":"line","id":"s1"}`, `{"type":"auth"}`, `nope`, `[1]`} {
		if _, ok := parseLost([]byte(in)); ok {
			t.Errorf("%s taken for lost", in)
		}
	}
}

func TestIsLostClose(t *testing.T) {
	if !IsLostClose(websocket.CloseError{Code: 4410}) || IsLostClose(websocket.CloseError{Code: 1000}) || IsLostClose(errors.New("x")) || IsLostClose(nil) {
		t.Fatal("close 4410 is the lost close, nothing else")
	}
}
