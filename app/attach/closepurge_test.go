// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// closeRig is a conn made the way ended_test makes one, with a spool and a line sent.
func closeRig(t *testing.T, dir string, set SpoolSettings) *spoolRig {
	t.Helper()
	cfg := &memConfig{}
	_, _ = cfg.SaveSquatter(config.Squatter{ID: "q", Name: "R", Host: "127.0.0.1", Port: 1, Paired: true})
	w := &window{}
	sp := openTestSpool(t, dir, set, nil)
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, Spool: sp})
	c := newConn(s, cfg.Squatters()[0], nil, false)
	t.Cleanup(c.close)
	return &spoolRig{t: t, sp: sp, s: s, c: c, win: w}
}

func (r *spoolRig) end(id string) {
	r.list(id, func(s *proto.SessionInfo) { s.State = proto.StateEnded })
}

func keptTabs(sp *Spool) int { ws, _ := sp.Tabs(); return len(ws) }

func TestDefaultClearsHistoryOnClose(t *testing.T) {
	if DefaultSpoolSettings().KeepOnClose {
		t.Fatal("default must clear on close")
	}
	if (SpoolSettings{}).Normalized().KeepOnClose {
		t.Fatal("an old settings file (no field) must clear on close")
	}
}

// /dc leaves the tab and its history; closing the tab forgets both, so the world opened again
// starts clean (no "history restored" line, nothing above the banner).
func TestCloseForgetsHistoryDisconnectDoesNot(t *testing.T) {
	dir := t.TempDir()
	r := closeRig(t, dir, DefaultSpoolSettings())
	r.list("g1", nil)
	r.send("g1", 1, "old1", line.Game)
	r.send("g1", 2, "old2", line.Game)
	r.sp.Flush()
	key := r.c.tabKeyOf("g1")

	r.end("g1") // /dc
	if keptTabs(r.sp) != 1 {
		t.Fatal("a disconnect must keep the history")
	}
	eq(t, r.texts("g1"), []string{"old1", "old2"})

	r.c.dismiss("g1") // close the tab
	if keptTabs(r.sp) != 0 {
		t.Fatal("history still on disk after close")
	}
	if got := r.c.sess["g1"]; got != nil && (len(got.lines) != 0 || len(got.hist) != 0) {
		t.Fatalf("memory kept: %d lines %d hist", len(got.lines), len(got.hist))
	}

	// the world is opened again: a new relay session on the same tab key
	r.list("g2", func(s *proto.SessionInfo) { s.StartedAt = time.Now().Add(time.Second).Unix() })
	if k := r.c.tabKeyOf("g2"); k != key {
		t.Fatalf("tab key %q %q", k, key)
	}
	page, _ := r.s.scrollbackOf(r.c, "g2")
	if len(page) != 0 {
		t.Fatalf("restored after close: %+v", page)
	}
	r.send("g2", 1, "banner", line.Game)
	page, _ = r.s.scrollbackOf(r.c, "g2")
	if len(page) != 1 || page[0].Text() != "banner" {
		t.Fatalf("page %+v", page)
	}
	// and after an app restart too (nothing on disk but the new line)
	r.s.Close()
	r2 := closeRig(t, dir, DefaultSpoolSettings())
	r2.list("g2", func(s *proto.SessionInfo) { s.FirstSeq = 2; s.LastSeq = 2 })
	eq(t, r2.texts("g2"), []string{"banner"})
}

// Closing one world leaves another world's history alone.
func TestCloseLeavesOtherWorldsAlone(t *testing.T) {
	r := closeRig(t, t.TempDir(), DefaultSpoolSettings())
	r.list("g1", nil)
	r.list("g2", func(s *proto.SessionInfo) { s.Host = "other.example"; s.Name = "Other" })
	r.send("g1", 1, "a", line.Game)
	r.send("g2", 1, "b", line.Game)
	r.sp.Flush()
	if keptTabs(r.sp) != 2 {
		t.Fatalf("tabs %d", keptTabs(r.sp))
	}
	r.end("g1")
	r.c.dismiss("g1")
	ws, _ := r.sp.Tabs()
	if len(ws) != 1 || ws[0].World != r.c.tabKeyOf("g2") {
		t.Fatalf("tabs left %+v", ws)
	}
}

// With "keep on close" a closed world's history comes back when it is opened again.
func TestKeepOnCloseRestores(t *testing.T) {
	set := DefaultSpoolSettings()
	set.KeepOnClose = true
	r := closeRig(t, t.TempDir(), set)
	r.list("g1", nil)
	r.send("g1", 1, "old1", line.Game)
	r.sp.Flush()
	r.end("g1")
	r.c.dismiss("g1")
	if keptTabs(r.sp) != 1 {
		t.Fatal("kept history was removed")
	}
	r.list("g2", func(s *proto.SessionInfo) { s.StartedAt = time.Now().Add(time.Second).Unix() })
	page, _ := r.s.scrollbackOf(r.c, "g2")
	if len(page) != 2 || page[0].Text() != "old1" {
		t.Fatalf("page %+v", page)
	}
}

// A line queued but not yet written when the tab is closed does not come back from the queue.
func TestCloseWithPendingWriteDoesNotResurrect(t *testing.T) {
	r := closeRig(t, t.TempDir(), DefaultSpoolSettings())
	r.list("g1", nil)
	for i := uint64(1); i <= 200; i++ {
		r.send("g1", i, "x", line.Game) // no Flush: still queued
	}
	r.end("g1")
	r.c.dismiss("g1")
	if keptTabs(r.sp) != 0 {
		t.Fatal("pending lines survived the close")
	}
	r.sp.Flush()
	if keptTabs(r.sp) != 0 {
		t.Fatal("pending lines landed after the close")
	}
}

// A live session closed (dismissed) loses what this computer kept of it as well.
func TestCloseLiveSessionForgetsSpool(t *testing.T) {
	r := closeRig(t, t.TempDir(), DefaultSpoolSettings())
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	r.sp.Flush()
	r.c.dismiss("g1")
	if keptTabs(r.sp) != 0 {
		t.Fatal("kept")
	}
}
