// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// forgetRig is a conn whose service reports the packages' forget calls.
func forgetRig(t *testing.T, set SpoolSettings, forgot *[]string) *spoolRig {
	t.Helper()
	cfg := &memConfig{}
	_, _ = cfg.SaveSquatter(config.Squatter{ID: "q", Name: "R", Host: "127.0.0.1", Port: 1, Paired: true})
	w := &window{}
	sp := openTestSpool(t, t.TempDir(), set, nil)
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, Spool: sp,
		ForgetHistory: func(world string) { *forgot = append(*forgot, world) }})
	c := newConn(s, cfg.Squatters()[0], nil, false)
	t.Cleanup(c.close)
	return &spoolRig{t: t, sp: sp, s: s, c: c, win: w}
}

// Closing a relay tab (a live or an ended session) tells the local engine to have the world's
// packages drop their history; /dc (the session ends) does not.
func TestCloseTellsPackagesToForgetDisconnectDoesNot(t *testing.T) {
	var forgot []string
	r := forgetRig(t, DefaultSpoolSettings(), &forgot)
	r.list("g1", nil)
	r.end("g1") // /dc
	if len(forgot) != 0 {
		t.Fatalf("a disconnect forgot %v", forgot)
	}
	r.c.dismiss("g1")
	if len(forgot) != 1 || forgot[0] != "game.example:4000 @R" {
		t.Fatalf("closing the ended tab told %v", forgot)
	}
	r.list("g2", func(s *proto.SessionInfo) { s.Host = "other.example"; s.Port = 5 })
	r.c.dismiss("g2") // a live session: it keeps running on the relay, its tab goes
	if len(forgot) != 2 || forgot[1] != "other.example:5 @R" {
		t.Fatalf("closing the live tab told %v", forgot)
	}
}

// Keep on close keeps the packages' history as it keeps the spool's.
func TestKeepOnCloseKeepsPackageHistory(t *testing.T) {
	var forgot []string
	set := DefaultSpoolSettings()
	set.KeepOnClose = true
	r := forgetRig(t, set, &forgot)
	r.list("g1", nil)
	r.end("g1")
	r.c.dismiss("g1")
	if len(forgot) != 0 {
		t.Fatalf("kept on close, but told %v", forgot)
	}
}
