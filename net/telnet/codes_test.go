// SPDX-License-Identifier: GPL-3.0-or-later

package telnet

import (
	"bytes"
	"testing"
)

func TestParseCodes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<T_IAC><T_SB><O_GMCP>Core.Ping<T_IAC><T_SE>", "\xff\xfa\xc9Core.Ping\xff\xf0"},
		{"a<<b>>c", "a<b>c"},
		{"<NOPE>x", "<NOPE>x"},
		{"lone < and > stay", "lone < and > stay"},
		{"<FF><0C><ESC>[0m", "\xff\x0c\x1b[0m"},
	} {
		if got := string(ParseCodes([]byte(c.in))); got != c.want {
			t.Errorf("%q: got %q want %q", c.in, got, c.want)
		}
	}
}

func TestSubnegMissingSE(t *testing.T) {
	var buf bytes.Buffer
	m := NewMachine(&buf, NewEnv(), []Handler{})
	var evs []Event
	// IAC NOP inside the subnegotiation: the IAC SE went missing
	if err := m.Feed([]byte("a\xff\xfa\x2a\x01;BIG5\xff\xf1b"), func(e Event) { evs = append(evs, e) }); err != nil {
		t.Fatal(err)
	}
	if len(evs) != 3 {
		t.Fatalf("events %#v", evs)
	}
	if sb, ok := evs[1].(Subneg); !ok || sb.Opt != 0x2a || string(sb.Data) != "\x01;BIG5" {
		t.Errorf("subneg %#v", evs[1])
	}
	if tx, ok := evs[2].(Text); !ok || string(tx.Data) != "b" {
		t.Errorf("text after %#v", evs[2])
	}
}
