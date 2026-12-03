// SPDX-License-Identifier: GPL-3.0-or-later

package line

import "testing"

// TestEscapes pins the TBuffer reading of escape sequences (Mudlet's TBufferOSC spec).
func TestEscapes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"A(\x1b_apc payload\x1b\\)B", "A()B"},
		{"A(\x1bP+q544e\x1b\\)B", "A()B"},
		{"A(\x1b^pm\x07)B", "A()B"},
		{"A(\x1b]8;;https://x\x1b\\link\x1b]8;;\x1b\\)B", "A(link)B"},
		{"A(\x1b7|\x1b8|\x1bc)B", "A(||)B"},
		{"A(\x1bM\x1bD)B", "A(MD)B"},
		{"A(\x1b(B)B", "A()B"},
		{"A(\x1b([31mred)B", "A(31mred)B"},
		{"A(\x1b(\x1b[31mred)B", "A(red)B"},
		{"A(\x1b(é)B", "A(é)B"},
		{"A(caf\x1bé)B", "A(café)B"},
		{"A(\x1b[?25l)B", "A()B"},
		{"A(\x1b[<0;10;10M)B", "A()B"},
		{"A(\x1b[0;37;4>mtext)B", "A(text)B"},
		{"A(\x1b[1é)B", "A(é)B"},
		{"A(\x1b[?5$pX)B", "A(X)B"},
		{"A(\x1b[1 pX)B", "A(X)B"},
		{"A(\x1b[3C)B", "A(   )B"},
		{"A(\x1b[?25", "A("},
	} {
		d := NewDecoder(Options{MXP: Off, Pueblo: Off})
		if got := d.Decode(c.in).Lines[0].Text(); got != c.want {
			t.Errorf("%q: got %q want %q", c.in, got, c.want)
		}
	}
	// a sequence with an intermediate byte is not acted on
	d := NewDecoder(Options{MXP: Off, Pueblo: Off})
	l := d.Decode("\x1b[1;31 mx").Lines[0]
	if l.Spans[0].Fg != (Color{}) || l.Spans[0].Attr != 0 {
		t.Errorf("acted on %+v", l.Spans[0])
	}
}
