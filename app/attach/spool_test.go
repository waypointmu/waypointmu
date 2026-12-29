// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// spoolRig is a connection with a spool, as the app makes one, without a network: lines are
// delivered the way the link delivers a relay's.
type spoolRig struct {
	t   *testing.T
	sp  *Spool
	s   *Service
	c   *conn
	win *window
}

func newSpoolRig(t *testing.T, sp *Spool) *spoolRig {
	t.Helper()
	w := &window{}
	s := New(Options{Config: &memConfig{}, Secrets: newMemory(), Emit: w.emit, Spool: sp})
	c := &conn{s: s, pre: prefixer("sq1"), q: config.Squatter{ID: "sq1"}, sess: map[string]*rsess{}, dismissed: map[string]bool{}, asked: map[string]bool{}}
	c.gh = gui.NewHead(gui.Options{Emit: gui.EmitFunc(c.emitGUI)})
	return &spoolRig{t: t, sp: sp, s: s, c: c, win: w}
}

func (r *spoolRig) list(id string, mod func(*proto.SessionInfo)) {
	si := proto.SessionInfo{ID: id, Name: "Realm", Host: "game.example", Port: 4000, State: proto.StateConnected}
	if mod != nil {
		mod(&si)
	}
	r.c.sessionState(si)
}

func (r *spoolRig) send(id string, seq uint64, text string, origin line.Origin) {
	r.t.Helper()
	l := line.Line{Seq: seq, Session: id, Origin: origin, Time: time.Now(), Spans: []line.Span{{Text: text}}}
	if err := r.c.Deliver([]head.Message{{Class: head.Entry, Session: id, Seq: seq, Key: remote.KeyReplay, Payload: l}}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *spoolRig) texts(id string) []string {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	var out []string
	for _, l := range r.c.sess[id].lines {
		out = append(out, l.Text())
	}
	return out
}

func openTestSpool(t *testing.T, dir string, set SpoolSettings, now func() time.Time) *Spool {
	t.Helper()
	if now == nil {
		now = time.Now
	}
	sp, err := openSpool(dir, set, now)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSpoolSettingsDefaults(t *testing.T) {
	d := DefaultSpoolSettings()
	if !d.Enabled || d.TailLines != 5000 || d.MaxBytesPerWorld != 10<<20 || d.MaxBytesTotal != 100<<20 || d.RetentionDays != 30 {
		t.Fatalf("%+v", d)
	}
	if n := (SpoolSettings{Enabled: true}).Normalized(); n.TailLines != 5000 || n.MaxBytesTotal != 100<<20 {
		t.Fatalf("%+v", n)
	}
}

func TestSpoolWriteAndReloadAfterRestart(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "one", line.Game)
	r.send("g1", 2, "two", line.Game)
	r.send("g1", 3, "three", line.Script)
	r.s.Close() // flushes and closes the spool
	if fi, err := os.Stat(filepath.Join(dir, SpoolFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", fi, err)
	}

	// the app starts again; the relay has nothing of these lines any more (its ring begins at 4)
	r2 := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 4; s.LastSeq = 4 })
	eq(t, r2.texts("g1"), []string{"one", "two", "three"})
	r2.send("g1", 4, "four", line.Game)
	eq(t, r2.texts("g1"), []string{"one", "two", "three", "four"}) // 4 = 3+1: no gap
}

func TestSpoolEchoOffNotWritten(t *testing.T) {
	sp := openTestSpool(t, t.TempDir(), DefaultSpoolSettings(), nil)
	r := newSpoolRig(t, sp)
	r.list("g1", func(s *proto.SessionInfo) { s.RemoteEcho = true })
	r.send("g1", 1, "hunter2", line.Local) // typed while the game has echo off
	r.send("g1", 2, "Password accepted", line.Game)
	rows, err := sp.Load(r.c.tabKeyOf("g1"), 10)
	if err != nil || len(rows) != 1 || rows[0].Line.Text() != "Password accepted" {
		t.Fatalf("%v %+v", err, rows)
	}
	// with echo on, what was typed is kept
	r.list("g1", func(s *proto.SessionInfo) { s.RemoteEcho = false })
	r.send("g1", 3, "look", line.Local)
	rows, _ = sp.Load(r.c.tabKeyOf("g1"), 10)
	if len(rows) != 2 || rows[1].Kind != gui.KindEcho {
		t.Fatalf("%+v", rows)
	}
}

func TestResumeMergesWithoutDuplicates(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	for i := 1; i <= 3; i++ {
		r.send("g1", uint64(i), "old"+strconv.Itoa(i), line.Game)
	}
	r.s.Close()

	r2 := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 1; s.LastSeq = 5 })
	// the relay replays its whole ring (1..5), twice at the seam
	for _, n := range []uint64{1, 2, 3, 4, 5, 4, 5} {
		r2.send("g1", n, "n"+strconv.Itoa(int(n)), line.Game)
	}
	eq(t, r2.texts("g1"), []string{"old1", "old2", "old3", "n4", "n5"})
	if g := r2.gapsIn("g1"); g != 0 {
		t.Fatalf("gaps %d", g)
	}
}

func (r *spoolRig) gapsIn(id string) int {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	n := 0
	for _, l := range r.c.sess[id].lines {
		if l.Kind == KindHistoryGap {
			n++
		}
	}
	return n
}

func TestResumeMarksOneGap(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	r.send("g1", 2, "b", line.Game)
	r.s.Close()

	r2 := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 10; s.LastSeq = 12 })
	for _, n := range []uint64{10, 11, 12} {
		r2.send("g1", n, "r"+strconv.Itoa(int(n)), line.Game)
	}
	eq(t, r2.texts("g1"), []string{"a", "b", HistoryGapText, "r10", "r11", "r12"})
	if r2.gapsIn("g1") != 1 {
		t.Fatal("want one gap")
	}
	// the gap is the window's to show once, in order, and is never stored
	rows, _ := r2.sp.Load(r2.c.tabKeyOf("g1"), 20)
	if len(rows) != 5 {
		t.Fatalf("stored %d", len(rows))
	}
	// and a relay whose ring still reaches the held lines is no gap, even with out-of-band seqs between
	r3 := newSpoolRig(t, r2.sp)
	r3.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 2; s.LastSeq = 14 })
	r3.send("g1", 14, "z", line.Game)
	if r3.gapsIn("g1") != 0 {
		t.Fatal("no gap when the relay's ring reaches back")
	}
}

func TestMergeHistoryRule(t *testing.T) {
	L := func(s uint64) gui.Line {
		return gui.Line{Session: "s", Seq: s, Spans: []gui.Span{{S: strconv.Itoa(int(s))}}}
	}
	got := MergeHistory([]gui.Line{L(1), L(2)}, []gui.Line{L(2), L(3), L(3), L(4)}, 1)
	if len(got) != 4 || got[2].Seq != 3 || got[3].Seq != 4 {
		t.Fatalf("%+v", got)
	}
	got = MergeHistory([]gui.Line{L(1), L(2)}, []gui.Line{L(7), L(8)}, 7)
	if len(got) != 5 || got[2].Kind != KindHistoryGap || got[2].Seq != 6 || got[3].Seq != 7 {
		t.Fatalf("%+v", got)
	}
	// nothing held: nothing is missing
	if got = MergeHistory(nil, []gui.Line{L(7)}, 7); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestReconnectNewSessionIdKeepsTheSpool(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "before1", line.Game)
	r.send("g1", 2, "before2", line.Game)
	key := r.c.tabKeyOf("g1")
	// the game connection was lost and made again: a new relay session id, the old one ended
	r.list("g1", func(s *proto.SessionInfo) { s.State = proto.StateEnded })
	r.list("g2", func(s *proto.SessionInfo) { s.StartedAt = time.Now().Add(time.Second).Unix() })
	if k2 := r.c.tabKeyOf("g2"); k2 != key {
		t.Fatalf("tab key changed: %q %q", k2, key)
	}
	r.send("g2", 1, "after1", line.Game) // seq restarts in the new session
	eq(t, r.texts("g2"), []string{"after1"})
	page, _ := r.s.scrollbackOf(r.c, "g2")
	if len(page) != 4 || page[0].Text() != "before1" || page[0].Seq != 0 || page[2].Text() != HistorySepText(2) || page[3].Text() != "after1" {
		t.Fatalf("page %+v", page)
	}
	r.s.Close()

	// after a restart only the new session is listed: its tab still has all three lines
	r2 := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r2.list("g2", func(s *proto.SessionInfo) { s.StartedAt = time.Now().Add(time.Second).Unix() })
	page, _ = r2.s.scrollbackOf(r2.c, "g2")
	if len(page) != 4 || page[0].Text() != "before1" || page[3].Text() != "after1" {
		t.Fatalf("page %+v", page)
	}
}

func (s *Service) scrollbackOf(c *conn, rid string) ([]gui.Line, error) {
	return c.scrollback(rid, 0, 100), nil
}

func (c *conn) tabKeyOf(rid string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spoolKeyLocked(rid, c.sess[rid])
}

func TestSpoolCapsAndRetention(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	set := DefaultSpoolSettings()
	set.MaxBytesPerWorld = 2000
	sp := openTestSpool(t, t.TempDir(), set, clock)
	add := func(tab string, n int, at time.Time) {
		for i := 1; i <= n; i++ {
			sp.Append(tab, "s", uint64(i), line.Line{Time: at, Spans: []line.Span{{Text: "line " + strconv.Itoa(i) + " of " + tab}}}, gui.KindGame)
		}
	}
	add("old", 5, now.Add(-45*24*time.Hour))
	add("fresh", 5, now.Add(-time.Hour))
	add("big", 400, now.Add(-time.Hour))
	sp.Prune()
	if rows, _ := sp.Load("old", 10); len(rows) != 0 {
		t.Fatalf("retention kept %d", len(rows))
	}
	if rows, _ := sp.Load("fresh", 10); len(rows) != 5 {
		t.Fatalf("fresh %d", len(rows))
	}
	ws, _ := sp.Tabs()
	for _, w := range ws {
		if w.World == "big" && (w.Bytes > 2000 || w.Lines < 5 || w.Lines >= 400) {
			t.Fatalf("big %+v", w)
		}
	}
	rows, _ := sp.Load("big", 1000)
	if last := rows[len(rows)-1]; last.Seq != 400 { // the newest are the ones kept
		t.Fatalf("last %d", last.Seq)
	}
	// a mixed tab: only the old part goes
	add("mix", 3, now.Add(-40*24*time.Hour))
	sp.Append("mix", "s", 99, line.Line{Time: now, Spans: []line.Span{{Text: "new"}}}, gui.KindGame)
	sp.Prune()
	if rows, _ := sp.Load("mix", 10); len(rows) != 1 || rows[0].Seq != 99 {
		t.Fatalf("mix %+v", rows)
	}
	// a smaller cap for the whole file is bufstore's own: the settings reach it
	sp.SetSettings(SpoolSettings{Enabled: true, MaxLines: 3})
	sp.Append("lines", "s", 1, line.Line{Spans: []line.Span{{Text: "x"}}}, gui.KindGame)
	if sp.Settings().MaxLines != 3 {
		t.Fatal("settings")
	}
	sp.Close()
}

func TestClearHistoryWorldAndAll(t *testing.T) {
	sp := openTestSpool(t, t.TempDir(), DefaultSpoolSettings(), nil)
	r := newSpoolRig(t, sp)
	r.list("g1", nil)
	r.send("g1", 1, "x", line.Game)
	r.c.mu.Lock()
	r.c.sess["g1"].hist = []gui.Line{{Seq: 0}}
	r.c.mu.Unlock()
	r.s.mu.Lock()
	r.s.conns = map[string]*conn{"sq1": r.c}
	r.s.mu.Unlock()
	sp.Append("sq1|w:other|1", "s", 1, line.Line{Spans: []line.Span{{Text: "y"}}}, gui.KindGame)
	sp.Append("sq1|w:mine|1", "s", 1, line.Line{Spans: []line.Span{{Text: "z"}}}, gui.KindGame)
	if n := r.s.ClearHistory(func(k string) bool { return TabMatches(k, "mine") }); n != 1 {
		t.Fatalf("cleared %d", n)
	}
	if rows, _ := sp.Load("sq1|w:mine|1", 5); len(rows) != 0 {
		t.Fatal("mine kept")
	}
	if rows, _ := sp.Load("sq1|w:other|1", 5); len(rows) != 1 {
		t.Fatal("other lost")
	}
	if n := r.s.ClearHistory(nil); n != 2 {
		t.Fatalf("all cleared %d", n)
	}
	if ws, _ := sp.Tabs(); len(ws) != 0 {
		t.Fatalf("%+v", ws)
	}
	r.c.mu.Lock()
	h := len(r.c.sess["g1"].hist)
	r.c.mu.Unlock()
	if h != 0 {
		t.Fatal("hist kept in memory")
	}
}

func TestCorruptSpoolIsSetAsideAndTheTabStillWorks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, SpoolFile), []byte("this is not a database, not even close, at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	sp := openTestSpool(t, dir, DefaultSpoolSettings(), nil)
	if q := sp.Quarantined(); len(q) != 1 || !strings.Contains(q[0], ".corrupt-") {
		t.Fatalf("quarantine %v", q)
	}
	if _, err := os.Stat(sp.Quarantined()[0]); err != nil {
		t.Fatal(err)
	}
	r := newSpoolRig(t, sp)
	r.list("g1", nil)
	r.send("g1", 1, "still works", line.Game)
	eq(t, r.texts("g1"), []string{"still works"})
	if rows, err := sp.Load(r.c.tabKeyOf("g1"), 5); err != nil || len(rows) != 1 {
		t.Fatalf("%v %+v", err, rows)
	}
}

func TestNoSpoolIsTheOldBehaviour(t *testing.T) {
	r := newSpoolRig(t, nil)
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	eq(t, r.texts("g1"), []string{"a"})
}
