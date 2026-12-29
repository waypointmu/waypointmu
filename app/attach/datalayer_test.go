// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

type fakeData struct {
	mu    sync.Mutex
	res   HistoryResult
	err   error
	reqs  []HistoryRequest
	reply chan struct{}
}

func (f *fakeData) Name() string { return "data-layer" }
func (f *fakeData) Fetch(q HistoryRequest) (HistoryResult, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, q)
	f.mu.Unlock()
	defer func() {
		if f.reply != nil {
			f.reply <- struct{}{}
		}
	}()
	return f.res, f.err
}

func dataRig(t *testing.T, sp *Spool, d HistorySource) *spoolRig {
	t.Helper()
	r := newSpoolRig(t, sp)
	r.s.o.Data = d
	return r
}

func dl(from, to int) []gui.Line {
	var out []gui.Line
	for i := from; i <= to; i++ {
		out = append(out, gui.Line{Seq: uint64(i), Kind: gui.KindGame, Spans: []gui.Span{{S: "d" + strconv.Itoa(i)}}})
	}
	return out
}

func hasNotice(w *window, sub string) bool {
	for _, d := range w.all("notice") {
		if m, ok := d.(map[string]string); ok && strings.Contains(m["text"], sub) {
			return true
		}
	}
	return false
}

func waitReply(t *testing.T, ch chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("the data layer was not asked")
	}
	time.Sleep(100 * time.Millisecond) // its answer is merged just after Fetch returns
}

func TestDataLayerFillsWhatTheRelayLacksAndClosesTheGap(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	r.send("g1", 2, "b", line.Game)
	r.s.Close()

	f := &fakeData{res: HistoryResult{Lines: dl(3, 9), First: 3, Complete: true}, reply: make(chan struct{}, 1)}
	r2 := dataRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil), f)
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 10; s.LastSeq = 12 })
	waitReply(t, f.reply)
	for _, n := range []uint64{10, 11, 12} {
		r2.send("g1", n, "r"+strconv.Itoa(int(n)), line.Game)
	}
	eq(t, r2.texts("g1"), []string{"a", "b", "d3", "d4", "d5", "d6", "d7", "d8", "d9", "r10", "r11", "r12"})
	if r2.gapsIn("g1") != 0 {
		t.Fatal("a gap was marked though the data layer filled it")
	}
	if len(f.reqs) != 1 || f.reqs[0].After != 2 || f.reqs[0].Session != "g1" {
		t.Fatalf("asked %+v", f.reqs)
	}
}

func TestDataLayerIncompleteKeepsTheRelaysGapAndItsOwn(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	r.s.Close()

	res := HistoryResult{Lines: append(append(dl(2, 3), gui.Line{Seq: 3, Kind: KindHistoryGap, Spans: []gui.Span{{S: "history gap: part of the stored history is missing"}}}), dl(6, 7)...)}
	f := &fakeData{res: res, reply: make(chan struct{}, 1)}
	r2 := dataRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil), f)
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 10 })
	waitReply(t, f.reply)
	r2.send("g1", 10, "r10", line.Game)
	eq(t, r2.texts("g1"), []string{"a", "d2", "d3", "history gap: part of the stored history is missing", "d6", "d7", HistoryGapText, "r10"})
}

func TestDataLayerNoKeyNoticeIsEarlierHistoryAndErrorIsANotice(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "a", line.Game)
	r.s.Close()

	nk := gui.Line{Kind: KindHistoryGap, Spans: []gui.Span{{S: "history is stored but this device does not have its key"}}}
	f := &fakeData{res: HistoryResult{Lines: []gui.Line{nk}}, reply: make(chan struct{}, 1)}
	r2 := dataRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil), f)
	r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 5 })
	waitReply(t, f.reply)
	lines, _ := r2.s.scrollbackOf(r2.c, "g1")
	if len(lines) != 3 || lines[0].Kind != KindHistoryGap || lines[0].Seq != 0 || lines[2].Text() != "a" || lines[1].Text() != HistorySepText(0) {
		t.Fatalf("%+v", lines)
	}

	f2 := &fakeData{err: errors.New("history is closed"), reply: make(chan struct{}, 1)}
	r3 := dataRig(t, r2.sp, f2)
	r3.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 5 })
	waitReply(t, f2.reply)
	if !hasNotice(r3.win, "history is closed") {
		t.Fatal("the refusal was not told")
	}
}

func TestNoDataLayerChangesNothing(t *testing.T) {
	for _, d := range []HistorySource{nil, NoDataLayer{}} {
		dir := t.TempDir()
		r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
		r.list("g1", nil)
		r.send("g1", 1, "a", line.Game)
		r.s.Close()
		r2 := dataRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil), d)
		if r2.s.dataLayerOn() {
			t.Fatal("on")
		}
		r2.list("g1", func(s *proto.SessionInfo) { s.FirstSeq = 10 })
		r2.send("g1", 10, "r", line.Game)
		eq(t, r2.texts("g1"), []string{"a", HistoryGapText, "r"})
	}
}
