// SPDX-License-Identifier: GPL-3.0-or-later

package ttype

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func TestCeiling(t *testing.T) {
	plain := telnet.EnvInfo{TermName: "xterm", ClientName: "wpmu", UTF8: true, Charset: "UTF-8", TLS: true}
	cases := []struct {
		setting  string
		headless bool
		term     string
		bits     int
	}{
		{"", true, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | TrueColor | SSL},
		{"ceiling", false, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | TrueColor | SSL},
		{"gui", true, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | TrueColor | SSL},
		{"tui", false, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | SSL},
		{"host", false, "XTERM", ANSI | VT100 | UTF8 | SSL}, // the host's own 16-colour xterm
		{"host", true, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | SSL},
		{"bogus", false, "XTERM-256COLOR", ANSI | VT100 | UTF8 | Color256 | TrueColor | SSL},
	}
	for _, c := range cases {
		e := Ceiling(c.setting, plain, c.headless)
		r := Replies(e)
		if r[1] != c.term || Bits(e) != c.bits {
			t.Errorf("%q headless=%v: %s, MTTS %d; want %s, %d", c.setting, c.headless, r[1], Bits(e), c.term, c.bits)
		}
		if Bits(e)&Mouse != 0 {
			t.Errorf("%q claims mouse reporting", c.setting)
		}
		if r[0] != "TINYFUGUE" || e.ClientName != "wpmu" {
			t.Errorf("%q changed the client name: %v", c.setting, r)
		}
	}
}
