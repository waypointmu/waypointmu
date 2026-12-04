// SPDX-License-Identifier: GPL-3.0-or-later

package devtools_test

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/devtools"
)

func TestLogSink(t *testing.T) {
	h := devtools.NewHub(devtools.Options{})
	var seen []devtools.LogEntry
	h.SetLogSink(func(e devtools.LogEntry) { seen = append(seen, e) })
	h.Log(devtools.LogEntry{Level: devtools.LevelError, Source: "lua", Text: "boom",
		Stack: []devtools.StackFrame{{Func: "f", File: "a.lua", Line: 3}, {File: "b.lua"}}})
	if len(seen) != 1 || seen[0].Text != "boom" || seen[0].Seq == 0 {
		t.Fatalf("sink %+v", seen)
	}
	if s := seen[0].Stack[0].String(); s != "f (a.lua:3)" {
		t.Fatalf("frame %q", s)
	}
	if s := seen[0].Stack[1].String(); s != "b.lua" {
		t.Fatalf("frame %q", s)
	}
	h.SetLogSink(nil)
	h.Log(devtools.LogEntry{Text: "no sink"})
	if len(seen) != 1 {
		t.Fatal("sink not removed")
	}
}
