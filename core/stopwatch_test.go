// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"testing"
	"time"
)

func TestStopWatches(t *testing.T) {
	now := time.Unix(1000, 0)
	s := NewStopWatches(func() time.Time { return now })
	a, _ := s.Create("")
	b, _ := s.Create("b")
	if a != 1 || b != 2 {
		t.Fatalf("ids %d %d", a, b)
	}
	if _, taken := s.Create("b"); taken != b {
		t.Fatal("a taken name is refused with the holder's id")
	}
	s.Delete(a)
	if c, _ := s.Create("c"); c != 1 {
		t.Fatal("the lowest free id is reused")
	}
	w := s.Get(b)
	if !s.Start(w) || s.Start(w) {
		t.Fatal("start once")
	}
	now = now.Add(1500 * time.Millisecond)
	if !s.Stop(w) || s.Elapsed(w) != 1500 || s.Stop(w) {
		t.Fatal("stop keeps the time")
	}
	s.Adjust(w, MaxStopWatchMillis)
	if s.Elapsed(w) != MaxStopWatchMillis {
		t.Fatal("clamped")
	}
	if !s.Reset(w) || s.Reset(w) || s.Elapsed(w) != 0 {
		t.Fatal("reset of a stopped one clears it once")
	}
	s.Start(w)
	s.Adjust(w, 10_000)
	now = now.Add(time.Second)
	if s.Elapsed(w) != 11_000 {
		t.Fatalf("running adjust: %d", s.Elapsed(w))
	}
	if s.Find("") != 0 || s.Find("c") != 1 {
		t.Fatal("find by name")
	}
}
