// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// seedScripts is the local engine as far as history goes: it records what the service seeds.
type seedScripts struct {
	mu    sync.Mutex
	calls []seedCall
}

type seedCall struct {
	window, sid string
	lines       []gui.Line
}

func (s *seedScripts) AttachedRunner(string, func(string) string) *engine.AttachedRunner { return nil }
func (s *seedScripts) Post(f func())                                                     { f() }
func (s *seedScripts) LocalWM(string) bool                                               { return false }
func (s *seedScripts) SeedAttachedHistory(window, sid string, lines []gui.Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, seedCall{window, sid, lines})
}

// A new relay session (an app start attaches a new one) that has sent nothing yet still has the
// tab's earlier lines in its scrollback, marked off from what follows, and the local engine is
// given them as the world's /recall history.
func TestNewSessionWithNoLinesYetHasEarlierHistory(t *testing.T) {
	dir := t.TempDir()
	r := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	r.list("g1", nil)
	r.send("g1", 1, "before1", line.Game)
	r.send("g1", 2, "before2", line.Game)
	r.s.Close()

	r2 := newSpoolRig(t, openTestSpool(t, dir, DefaultSpoolSettings(), nil))
	sc := &seedScripts{}
	r2.s.o.Scripts = sc
	r2.list("g2", func(s *proto.SessionInfo) { s.StartedAt = time.Now().Add(time.Second).Unix() }) // no line yet
	page, _ := r2.s.scrollbackOf(r2.c, "g2")
	var got []string
	for _, l := range page {
		got = append(got, l.Text())
	}
	if want := "before1|before2|" + HistorySepText(2); strings.Join(got, "|") != want {
		t.Fatalf("page %q, want %q", got, want)
	}
	if page[0].Seq != 0 || page[0].Session == "" {
		t.Fatalf("the earlier block must be seq 0 lines of the session: %+v", page[0])
	}
	if len(sc.calls) != 1 || sc.calls[0].window != "@sq1/g2" || sc.calls[0].sid != "g2" || len(sc.calls[0].lines) != 2 {
		t.Fatalf("seeded %+v", sc.calls)
	}

	// the relay's lines of the session that follow come after the separator, once
	r2.send("g2", 1, "now", line.Game)
	page, _ = r2.s.scrollbackOf(r2.c, "g2")
	got = nil
	for _, l := range page {
		got = append(got, l.Text())
	}
	if want := "before1|before2|" + HistorySepText(2) + "|now"; strings.Join(got, "|") != want {
		t.Fatalf("page %q, want %q", got, want)
	}
}
