// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package ttype

import (
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/net/telnet"
)

// The TERMINAL-TYPE cycle: TinyFugue's name first (games key on it), then the terminal type, then the
// MTTS bits in the position strict readers such as Evennia expect, then our own name.
func TestRepliesOrder(t *testing.T) {
	r := Replies(telnet.EnvInfo{TermName: "xterm-256color", UTF8: true})
	if len(r) != 4 {
		t.Fatalf("want 4 answers, got %v", r)
	}
	if r[0] != "TINYFUGUE" {
		t.Errorf("first answer %q: games recognise TinyFugue by it", r[0])
	}
	if r[1] != "XTERM-256COLOR" {
		t.Errorf("second answer %q: MTTS puts the terminal type second", r[1])
	}
	if !strings.HasPrefix(r[2], "MTTS ") {
		t.Errorf("third answer %q: MTTS puts the capability bits third", r[2])
	}
	if r[3] != "WPMU" {
		t.Errorf("fourth answer %q", r[3])
	}
	if r := Replies(telnet.EnvInfo{}); r[1] != "ANSI" {
		t.Errorf("no terminal name should fall back to ANSI, got %q", r[1])
	}
}

// MTTS bit 64: the player uses a screen reader. Set only when the client says so, and it appears in the
// "MTTS <bits>" answer of the TTYPE cycle.
func TestScreenReaderBit(t *testing.T) {
	base := telnet.EnvInfo{TermName: "xterm-256color", UTF8: true, Color256: true}
	if Bits(base)&Screen != 0 {
		t.Fatalf("screen reader bit set without a screen reader: %d", Bits(base))
	}
	on := base
	on.ScreenReader = true
	if Bits(on)&Screen == 0 {
		t.Fatalf("screen reader bit missing: %d", Bits(on))
	}
	if Bits(on)&^Screen != Bits(base) {
		t.Errorf("the screen reader bit changed other bits: %d vs %d", Bits(on), Bits(base))
	}
	if got, want := Replies(on)[2], "MTTS "+strconv.Itoa(Bits(base)|Screen); got != want {
		t.Errorf("cycle answer %q, want %q", got, want)
	}
	if got := Replies(base)[2]; strings.Contains(got, strconv.Itoa(Bits(base)|Screen)) && Bits(base)&Screen == 0 {
		t.Errorf("cycle answer %q claims a screen reader", got)
	}
}

// The first answer is the client's own name, upper case; a client without one still says TINYFUGUE.
func TestFirstAnswerIsClientName(t *testing.T) {
	for name, want := range map[string]string{"WaypointMU": "WAYPOINTMU", "wpmu": "WPMU", "": "TINYFUGUE"} {
		if r := Replies(telnet.EnvInfo{ClientName: name}); r[0] != want {
			t.Errorf("ClientName %q: first answer %q, want %q", name, r[0], want)
		}
	}
}
