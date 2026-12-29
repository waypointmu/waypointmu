// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// history.go: resuming a relay tab's history (waypointmu docs/design/37-history-and-durability.md).
//
// Resume order. A tab's past lines come from, in this order: the relay (its seq ring, replayed at
// attach), the data layer (the platform's durable history; not built here, NoDataLayer), and the
// client's own spool (what this computer kept). On screen the order is the reverse, oldest first:
// spool, then what the relay has newer.
//
// The merge rule (MergeHistory, and the same decisions made live by conn.record):
//
//  1. The spool's lines of the same relay session are held as they were, keyed by the relay's seq.
//  2. A line from the relay is kept only if its seq is greater than the newest seq held for that
//     session: the same line never appears twice, however often the relay replays it.
//  3. If the spool held lines of the session and the relay's ring no longer reaches back to them
//     (the relay's first seq, or the first line it sent, is beyond the newest held seq + 1),
//     exactly one local "history gap" line (KindHistoryGap, never stored, never sent to the relay)
//     stands between the held lines and the relay's.
//  4. Lines the spool holds for the same tab from another relay session id (a reconnect made a new
//     session) are earlier history: they come first, with seq 0, and are not merged by seq.

import (
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// KindHistoryGap is the kind of the one client-only line that marks lines lost between what the
// spool holds and what the relay still has.
const KindHistoryGap = "history-gap"

// HistoryGapText is what that line says.
const HistoryGapText = "history gap: the relay no longer has the lines between here and the ones above"

// HistoryRequest asks a source for a tab's lines of one relay session newer than After.
type HistoryRequest struct {
	Tab     string // SessionView.TabKey
	Session string // the relay's session id
	After   uint64 // the newest seq already held (0: everything)
	Limit   int
}

// HistoryResult is what a source has: Lines ascending by seq (earlier-session lines first with
// seq 0); First is the seq of the oldest line of this session the source still holds (0: unknown),
// Complete that the source holds everything from After on.
type HistoryResult struct {
	Lines    []gui.Line
	First    uint64
	Complete bool
}

// HistorySource is one place a tab's history can come from.
type HistorySource interface {
	Name() string
	Fetch(HistoryRequest) (HistoryResult, error)
}

// NoDataLayer is the data-layer source: it has nothing yet (the platform side builds it). The seam
// is HistorySource; when it exists it is put between the relay and the spool in resume order.
type NoDataLayer struct{}

// Name implements HistorySource.
func (NoDataLayer) Name() string { return "data-layer" }

// Fetch implements HistorySource.
func (NoDataLayer) Fetch(HistoryRequest) (HistoryResult, error) { return HistoryResult{}, nil }

// spoolSource is the client's own spool as a source.
type spoolSource struct{ sp *Spool }

func (spoolSource) Name() string { return "spool" }

func (x spoolSource) Fetch(q HistoryRequest) (HistoryResult, error) {
	rows, err := x.sp.Load(q.Tab, max(q.Limit, ringMax))
	if err != nil {
		return HistoryResult{}, err
	}
	var out HistoryResult
	for _, r := range rows {
		l := gui.LineFrom(r.Line, r.Kind)
		l.Session, l.Seq = r.Session, r.Seq
		if r.Session != q.Session {
			l.Seq = 0
		} else if r.Seq <= q.After {
			continue
		} else if out.First == 0 {
			out.First = r.Seq
		}
		out.Lines = append(out.Lines, l)
	}
	out.Complete = true
	return out, nil
}

// relaySource is the lines the relay has delivered for a session, as the connection holds them.
type relaySource struct{ c *conn }

func (relaySource) Name() string { return "relay" }

func (x relaySource) Fetch(q HistoryRequest) (HistoryResult, error) {
	x.c.mu.Lock()
	defer x.c.mu.Unlock()
	r := x.c.sess[q.Session]
	if r == nil {
		return HistoryResult{}, nil
	}
	var out HistoryResult
	for _, l := range r.lines {
		if l.Seq > q.After && l.Kind != KindHistoryGap {
			out.Lines = append(out.Lines, l)
		}
	}
	if r.info.FirstSeq > 0 {
		out.First = r.info.FirstSeq
	}
	out.Complete = out.First == 0 || out.First <= q.After+1
	return out, nil
}

// gapBefore reports whether a gap stands before the relay's first line seq: lines were held
// (heldLast > 0), the first line is beyond the next seq, and the relay's own first seq (0:
// unknown) does not say it holds everything past heldLast.
func gapBefore(heldLast, firstLine, relayFirst uint64) bool {
	if heldLast == 0 || firstLine <= heldLast+1 {
		return false
	}
	return relayFirst == 0 || relayFirst > heldLast+1
}

func gapLine(session string, beforeSeq uint64, ts int64) gui.Line {
	return gui.Line{Session: session, Seq: beforeSeq - 1, Ts: ts, Kind: KindHistoryGap, Spans: []gui.Span{{S: HistoryGapText}}}
}

// MergeHistory is the merge rule on whole lists: held is what the spool has of the session
// (ascending), relay what the relay sent (ascending, any order of duplicates tolerated),
// relayFirst the relay's first seq (0: unknown). Earlier-session lines in held (seq 0) stay first.
func MergeHistory(held, relay []gui.Line, relayFirst uint64) []gui.Line {
	var heldLast uint64
	for _, l := range held {
		heldLast = max(heldLast, l.Seq)
	}
	out := slices.Clone(held)
	seen := map[uint64]bool{}
	var fresh []gui.Line
	for _, l := range relay {
		if l.Seq <= heldLast || seen[l.Seq] {
			continue
		}
		seen[l.Seq] = true
		fresh = append(fresh, l)
	}
	slices.SortStableFunc(fresh, func(a, b gui.Line) int {
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		}
		return 0
	})
	if len(fresh) > 0 && gapBefore(heldLast, fresh[0].Seq, relayFirst) {
		out = append(out, gapLine(fresh[0].Session, fresh[0].Seq, fresh[0].Ts))
	}
	return append(out, fresh...)
}

// startedAtTime reads a session's StartedAt (unix seconds or milliseconds).
func startedAtTime(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	if v > 1e11 {
		return time.UnixMilli(v)
	}
	return time.Unix(v, 0)
}

// ---- the connection's use of the spool ----

// tabKeyOf is the spool key of a session: its tab key.
func (c *conn) spoolKeyLocked(rid string, r *rsess) string {
	c.ordinalsLocked()
	return c.tabKeyLocked(rid, r)
}

// privateSession reports a session the relay marks private (never spooled). The relay's session
// record has no such field today (SessionInfo), so none is private; the check is here so the day
// it does, one line closes the spool for it.
func privateSession(r *rsess) bool { return false }

// seed makes sure a session exists and holds what the spool kept of its tab: the same session's
// lines as the ring's first lines (relay seqs), earlier sessions' as r.hist. Called before the
// first line of a session is recorded and when it is first listed.
func (c *conn) seed(rid string) {
	sp := c.s.o.Spool
	c.mu.Lock()
	r := c.sess[rid]
	if r == nil {
		r = &rsess{info: proto.SessionInfo{ID: rid, Name: rid, State: proto.StateConnected}}
		c.sess[rid] = r
		c.order = append(c.order, rid)
	}
	if r.seeded {
		c.mu.Unlock()
		return
	}
	r.seeded = true
	if !sp.On() || privateSession(r) {
		c.mu.Unlock()
		return
	}
	key := c.spoolKeyLocked(rid, r)
	started := startedAtTime(r.info.StartedAt)
	tail := sp.Settings().TailLines
	c.mu.Unlock()

	rows, err := spoolSource{sp}.Fetch(HistoryRequest{Tab: key, Session: rid, Limit: tail})
	if err != nil {
		c.s.emit("notice", map[string]string{"level": "warn", "session": c.pre.id(rid),
			"text": "this tab's saved history could not be read and was set aside; a new one is started"})
	}
	var seeded []gui.Line
	defer func() { c.seedScripts(rid, seeded) }()
	c.mu.Lock()
	defer c.mu.Unlock()
	r = c.sess[rid]
	if r == nil || len(r.lines) > 0 {
		return
	}
	r.spoolKey = key
	var own, earlier []gui.Line
	firstOwn := -1
	for i, l := range rows.Lines {
		if l.Seq != 0 {
			if firstOwn < 0 {
				firstOwn = i
			}
			own = append(own, l)
		}
	}
	for i, l := range rows.Lines {
		if l.Seq != 0 {
			continue
		}
		// another session's lines: before this session's own first line; with none of its own
		// (a new session), those that were kept before it started
		if firstOwn >= 0 && i > firstOwn {
			continue
		}
		if firstOwn < 0 && !started.IsZero() && l.Ts > 0 && time.UnixMilli(l.Ts).After(started) {
			continue
		}
		earlier = append(earlier, l)
	}
	for i := range own {
		own[i].Session = c.pre.id(rid)
	}
	for i := range earlier {
		earlier[i].Session = c.pre.id(rid)
	}
	r.hist = earlier
	r.lines = own
	seeded = append(slices.Clone(earlier), own...)
	if n := len(r.lines); n > 0 {
		r.heldLast = r.lines[n-1].Seq
		r.mergeOpen = true
	}
	if c.s.dataLayerOn() && (r.heldLast > 0 || r.info.FirstSeq > 1) {
		go c.fillFromDataLayer(rid, r.heldLast)
	}
}

// historySeeder is what the local engine offers to take a tab's kept lines as its world's /recall
// history (engine.SeedAttachedHistory).
type historySeeder interface {
	SeedAttachedHistory(window, sid string, lines []gui.Line)
}

// seedScripts gives the local engine the lines the spool kept of a tab, once the seed has read them
// (on c.mu's release): they become the start of the world's /recall history. A world's TF history
// is not the relay's backlog alone: the relay's session may be new (a started game, a fresh
// attach) and hold none of what this computer saw before.
func (c *conn) seedScripts(rid string, lines []gui.Line) {
	if len(lines) == 0 || c.s.o.Scripts == nil {
		return
	}
	if hs, ok := c.s.o.Scripts.(historySeeder); ok {
		hs.SeedAttachedHistory(c.pre.id(rid), rid, lines)
	}
}

// dataLayerOn reports a data layer source that is not the empty one.
func (s *Service) dataLayerOn() bool {
	switch s.o.Data.(type) {
	case nil, NoDataLayer, *NoDataLayer:
		return false
	}
	return true
}

// fillFromDataLayer reads what the spool does not hold from the data layer, off the link's
// goroutine (it waits on the network), and puts it where the merge rule puts it (MergeHistory):
// lines newer than the newest the spool held and not held already come in by seq; a gap line the
// data layer reports stays a gap line; the no-key notice goes first, as earlier history. A gap the
// relay's replay marked is closed when the data layer's lines reach the relay's first line. The
// window is told with a "history" event naming the session, and reloads its scrollback.
func (c *conn) fillFromDataLayer(rid string, after uint64) {
	c.mu.Lock()
	r := c.sess[rid]
	if r == nil {
		c.mu.Unlock()
		return
	}
	key := r.spoolKey
	tail := c.tailMax()
	c.mu.Unlock()
	res, err := c.s.o.Data.Fetch(HistoryRequest{Tab: key, Session: rid, After: after, Limit: tail})
	if err != nil {
		c.s.emit("notice", map[string]string{"level": "warn", "session": c.pre.id(rid),
			"text": "this tab's stored history could not be read from the data layer: " + err.Error()})
		return
	}
	if len(res.Lines) == 0 {
		return
	}
	c.mu.Lock()
	r = c.sess[rid]
	if r == nil {
		c.mu.Unlock()
		return
	}
	pre := c.pre.id(rid)
	have := map[uint64]bool{}
	for _, l := range r.lines {
		if l.Seq != 0 {
			have[l.Seq] = true
		}
	}
	var add []gui.Line
	for _, l := range res.Lines {
		l.Session = pre
		switch {
		case l.Kind == KindHistoryGap && l.Seq == 0:
			r.hist = append([]gui.Line{l}, r.hist...)
		case l.Seq > after && !have[l.Seq]:
			add = append(add, l)
		}
	}
	if len(add) > 0 {
		merged := append(slices.Clone(r.lines), add...)
		slices.SortStableFunc(merged, func(a, b gui.Line) int {
			switch {
			case a.Seq < b.Seq:
				return -1
			case a.Seq > b.Seq:
				return 1
			}
			return 0
		})
		if res.Complete { // the relay's own gap line is bridged: the lines are all there
			merged = slices.DeleteFunc(merged, func(l gui.Line) bool { return l.Kind == KindHistoryGap && l.Text() == HistoryGapText })
		}
		if len(merged) > tail {
			merged = slices.Clone(merged[len(merged)-tail:])
		}
		r.lines = merged
		if r.mergeOpen { // the relay's first line is judged against what is held now
			for _, l := range add {
				if l.Kind != KindHistoryGap {
					r.heldLast = max(r.heldLast, l.Seq)
				}
			}
		}
	}
	c.mu.Unlock()
	c.s.emit("history", map[string]string{"session": pre})
}

// persist keeps a recorded line in the spool unless it must not be: input typed with the game's echo
// off, a private session, a session being spooled nowhere.
func (c *conn) persist(rid string, seq uint64, l line.Line, kind string) {
	sp := c.s.o.Spool
	if !sp.On() {
		return
	}
	c.mu.Lock()
	r := c.sess[rid]
	if r == nil || privateSession(r) || (l.Origin == line.Local && r.info.RemoteEcho) {
		c.mu.Unlock()
		return
	}
	key := c.spoolKeyLocked(rid, r)
	if r.spoolKey != "" && r.spoolKey != key {
		sp.Rename(r.spoolKey, key) // the tab got linked (or unlinked): its history goes with it
	}
	r.spoolKey = key
	c.mu.Unlock()
	sp.Append(key, rid, seq, l, kind)
}

// purgeLocked is what closing a tab forgets of it (c.mu held): the lines and earlier-session lines
// held in memory (an ended session's whole ring; a live session keeps its ring, which mirrors the
// relay's own, and loses what came from this computer's spool) and the tab's spool key, which the
// caller forgets in the file once c.mu is released ("" when the spool keeps its history: the
// Keep on close setting, or the spool off or unopened). The spool key is the same for the tab's
// next session, so without this a world opened again would be seeded with the closed one's lines.
func (c *conn) purgeLocked(rid string, ended bool) string {
	sp := c.s.o.Spool
	if sp == nil || sp.Settings().KeepOnClose {
		return ""
	}
	r := c.sess[rid]
	if r == nil {
		return ""
	}
	key := r.spoolKey
	if key == "" {
		key = c.spoolKeyLocked(rid, r)
	}
	r.hist = nil
	if ended {
		r.lines = nil
		r.unread = 0
		r.heldLast = 0
		r.mergeOpen = false
	}
	return key
}

// rekey follows a tab whose identity changed (linked to a local world) with its spool.
func (c *conn) rekey(rid string) {
	sp := c.s.o.Spool
	if !sp.On() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil || r.spoolKey == "" {
		return
	}
	if key := c.spoolKeyLocked(rid, r); key != r.spoolKey {
		sp.Rename(r.spoolKey, key)
		r.spoolKey = key
	}
}

// ClearHistory forgets the spooled history of the tabs match names (all when nil) and the lines
// shown from it; it returns how many tabs it cleared.
func (s *Service) ClearHistory(match func(tabKey string) bool) int {
	n := s.o.Spool.Clear(match)
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	for _, c := range cs {
		c.mu.Lock()
		for _, r := range c.sess {
			if r.spoolKey != "" && (match == nil || match(r.spoolKey)) {
				r.hist = nil
			}
		}
		c.mu.Unlock()
	}
	return n
}

// TabMatches reports whether a spool key belongs to what name picks: the key itself, a local
// world id ("|w:<id>|"), a relay record id or an address ("|r:"/"|a:" parts).
func TabMatches(key, name string) bool {
	if name == "" {
		return false
	}
	if key == name {
		return true
	}
	for _, p := range []string{"|w:", "|r:", "|a:"} {
		if strings.Contains(key, p+name+"|") {
			return true
		}
	}
	return false
}

// SetSpoolSettings applies new bounds to the open spool (nil spool: nothing).
func (s *Service) SetSpoolSettings(set SpoolSettings) { s.o.Spool.SetSettings(set) }
