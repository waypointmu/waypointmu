// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func attLine(text string) line.Line {
	return line.Line{Session: "s1", Origin: line.Game, Spans: remote.SpansOf([]proto.Span{{S: text, Fg: func() *proto.Color { c := proto.Palette(1); return &c }()}})}
}

func TestProbeAttachedRecall(t *testing.T) {
	e, r := newEngine(t)
	tabs := &tabLines{}
	e.SetAttachedShow(tabs.show)
	run := e.AttachedRunner("home", func(rid string) string { return "@home/" + rid })
	run.SetLink(&attLink{})
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	_ = e.Do(func() {
		run.Line(attKeyT, attLine("first room line"), true)
		run.Line(attKeyT, attLine("second room line"), true)
	})
	_ = gui.Span{}
	ok := e.AttachedTyped(attTab, "/recall -q 5")
	var gl []string
	var wd bool
	_ = e.Do(func() { gl = e.in.HistoryLines("global", ""); _, wd = e.in.World(attKeyT) })
	t.Logf("typed=%v global=%q worlddefined=%v", ok, gl, wd)
	eventually(t, r, "x", func() bool { return len(tabs.lines) > 0 })
	t.Logf("%q", tabs.lines)
	_ = strings.Join
}
