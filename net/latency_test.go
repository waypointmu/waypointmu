// SPDX-License-Identifier: GPL-3.0-or-later

package net_test

import (
	"testing"
	"time"
)

func TestLatency(t *testing.T) {
	c, srv, _ := newConn(t)
	if c.Latency() != 0 {
		t.Fatal("latency before any measurement")
	}
	if err := c.SendLine("look"); err != nil {
		t.Fatal(err)
	}
	srv.Read(6)
	time.Sleep(5 * time.Millisecond)
	srv.Send([]byte("You see.\r\n"))
	collect(t, c, "see")
	if l := c.Latency(); l < 5*time.Millisecond || l > 5*time.Second {
		t.Errorf("latency %v", l)
	}
}
