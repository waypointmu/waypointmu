// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "testing"

// A client that gives Lua and JavaScript their own event buses still has one package channel.
func TestChannelAcrossBuses(t *testing.T) {
	c := NewChannel("x")
	a, b := NewLocalBus(), NewLocalBus()
	c.Hold()
	var got []any
	c.Listen(a, "ready", func(args ...any) { got = append(got, args...) })
	if err := c.Raise(b, "ready", []any{1}); err != nil {
		t.Fatal(err)
	}
	c.Ready()
	if err := c.Raise(b, "ready", []any{2}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatal(got)
	}
}
