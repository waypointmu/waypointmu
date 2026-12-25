// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"sync/atomic"
	"testing"
)

// The width rule an attached (relay-held) world is told under is this client's own: /wrap N, /set
// wrapsize, /set wrap=off and /set emulation=raw move it and the link is told at once; commands that
// leave the width alone tell nobody.
func TestAttachedNAWSRuleFollowsWrap(t *testing.T) {
	e, r := newEngine(t)
	run := e.AttachedRunner("relay", func(string) string { return "" })
	var told atomic.Int32
	run.OnNAWSChange(func() { told.Add(1) })
	if got := run.NAWSWidth(100); got != 100 {
		t.Fatalf("default: %d", got)
	}
	e.Head().SendLine("", "/wrap 70")
	eventually(t, r, "/wrap 70", func() bool { return run.NAWSWidth(100) == 70 })
	n := told.Load()
	if n < 1 {
		t.Fatal("subscriber not told of /wrap 70")
	}
	e.Head().SendLine("", "/set wrapsize=60")
	eventually(t, r, "wrapsize 60", func() bool { return run.NAWSWidth(100) == 60 })
	e.Head().SendLine("", "/set wrapspace=3")
	e.Head().SendLine("", "/set wrap=off")
	eventually(t, r, "wrap off", func() bool { return run.NAWSWidth(100) == 100 })
	e.Head().SendLine("", "/set wrap=on")
	eventually(t, r, "wrap on", func() bool { return run.NAWSWidth(100) == 60 })
	e.Head().SendLine("", "/set emulation=raw")
	eventually(t, r, "raw emulation", func() bool { return run.NAWSWidth(100) == 100 })
	if told.Load() < n+4 {
		t.Fatalf("told %d times", told.Load())
	}
}
