// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
)

// A password typed while the game has echo off is sent but never kept: not in TF's input history
// (the recall keys, /recall) and not in the persistent per-world history.
func TestEchoOffInputNotRecorded(t *testing.T) {
	g := newMultiGame(t, "\xff\xfb\x01Password: ") // IAC WILL ECHO
	dir := t.TempDir()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), NoRC: true, HistoryDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	if _, err := e.Connect(WorldSpec{ID: "w1", Name: "h", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "echo off", func() bool {
		var off bool
		_ = e.Do(func() { off = !e.in.LocalEcho("h") })
		return off
	})
	e.Head().SendLine("h", "hunter2secret")
	eventually(t, r, "sent", func() bool { return g.has("1:hunter2secret") })
	if err := e.RecordHistory("h", "hunter2secret"); err != nil { // the window never asks, but if it did
		t.Fatal(err)
	}
	var hist, recall []string
	_ = e.Do(func() {
		hist = e.in.InputHistory()
		recall = e.in.HistoryLines(gtfparser.HistInput, "")
	})
	if strings.Contains(strings.Join(append(hist, recall...), "\n"), "hunter2secret") {
		t.Fatalf("the password was recorded: %q %q", hist, recall)
	}
	p, err := e.History("h", "", HistoryOpts{})
	if err != nil || p.Total != 0 {
		t.Fatalf("persistent history: %+v %v", p, err)
	}
}
