// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// "While you were away" (squatClient's summary after /resume): when a link stops being attached
// (Suspend, or the connection was lost) the newest line held of every session is noted; when it is
// attached again the engine replays what was missed, and once the replay is quiet the window is
// sent an "away" event listing the sessions that had game text or ended meanwhile.

// AwayItem is one entry of the summary (the frontend's AwayItem).
type AwayItem struct {
	Session   string `json:"session"`
	Name      string `json:"name"`
	Squatter  string `json:"squatter"`
	Unread    int    `json:"unread"`
	Ended     bool   `json:"ended"`
	EndReason string `json:"endReason,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	LastText  string `json:"lastText,omitempty"`
}

type awayRound struct {
	marks  map[string]uint64 // the engine's session id -> newest seq held when the link stopped
	ended  map[string]bool   // sessions already ended then
	since  time.Time
	active bool // attached again: collecting the replay
	quiet  *time.Timer
	limit  *time.Timer
}

func (a *awayRound) stop() {
	if a.quiet != nil {
		a.quiet.Stop()
	}
	if a.limit != nil {
		a.limit.Stop()
	}
	a.active = false
}

// markAway notes where every session stands; a round already open keeps its older marks.
func (c *conn) markAway() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	if c.away != nil {
		c.away.stop()
		return
	}
	a := &awayRound{marks: map[string]uint64{}, ended: map[string]bool{}, since: time.Now()}
	for rid, r := range c.sess {
		a.marks[rid] = r.last()
		a.ended[rid] = r.info.State == proto.StateEnded
	}
	c.away = a
}

// startAway starts collecting the replay of an open round.
func (c *conn) startAway() {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.away
	if a == nil || a.active || c.closed {
		return
	}
	a.active = true
	a.quiet = time.AfterFunc(c.s.o.AwayQuiet, c.flushAway)
	a.limit = time.AfterFunc(c.s.o.AwayMax, c.flushAway)
}

// awayActivity is replayed text arriving: the summary waits until it is quiet.
func (c *conn) awayActivity() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a := c.away; a != nil && a.active && a.quiet != nil {
		a.quiet.Reset(c.s.o.AwayQuiet)
	}
}

// flushAway sends the summary of the round and closes it.
func (c *conn) flushAway() {
	c.mu.Lock()
	a := c.away
	if a == nil || !a.active {
		c.mu.Unlock()
		return
	}
	a.stop()
	c.away = nil
	var items []AwayItem
	for _, rid := range c.order {
		r := c.sess[rid]
		if r == nil || c.dismissed[rid] {
			continue
		}
		mark := a.marks[rid]
		n := 0
		for _, l := range r.lines {
			if l.Seq > mark && l.Kind == gui.KindGame {
				n++
			}
		}
		ended := r.info.State == proto.StateEnded
		if n == 0 && (!ended || a.ended[rid]) {
			continue
		}
		in := c.infoLocked(rid, r)
		items = append(items, AwayItem{Session: in.ID, Name: in.Name, Squatter: c.q.ID, Unread: n, Ended: ended,
			EndReason: in.EndReason, EndedAt: in.EndedAt, LastText: in.LastText})
		r.gone = false
	}
	c.mu.Unlock()
	if len(items) > 0 {
		c.s.emit("away", map[string]any{"sessions": items})
	}
}
