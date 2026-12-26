// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"fmt"
	"strings"
	"testing"
)

func TestChannelHoldsWithinBounds(t *testing.T) {
	bus := NewLocalBus()
	c := NewChannel("x")
	c.Hold()
	for i := range MaxHeldRaises {
		if err := c.Raise(bus, "n", []any{float64(i)}); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := c.Raise(bus, "n", nil); err == nil {
		t.Error("one over the count was held")
	}
	c.Close()
	c.Hold()
	if err := c.Raise(bus, "big", []any{strings.Repeat("x", MaxHeldBytes)}); err == nil {
		t.Error("over the size was held")
	}

	// a listener that raises while the held ones are delivered does not overtake them, and is not held
	var got []any
	c.Listen(bus, "go", func(...any) {})
	for _, v := range []float64{1, 2} {
		_ = c.Raise(bus, "n", []any{v})
	}
	c.Listen(bus, "n", func(a ...any) {
		got = append(got, a[0])
		if a[0] == 1.0 {
			_ = c.Raise(bus, "n", []any{3.0})
		}
	})
	if len(got) != 0 {
		t.Fatal("delivered before Ready", got)
	}
	c.Ready()
	if fmt.Sprint(got) != "[1 2 3]" {
		t.Error(got)
	}
	_ = c.Raise(bus, "later", nil)
	if len(c.held) != 0 || c.size != 0 {
		t.Error("held after the start", c.held, c.size)
	}
}
