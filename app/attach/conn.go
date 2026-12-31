// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/media"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	gnet "github.com/waypointmu/waypointmu/net"
	wsess "github.com/waypointmu/waypointmu/session"
)

// ringMax is how many lines a session keeps for the window's scrollback (the engine's ring holds
// the rest; a reattach replays from the last line held).
const ringMax = 5000

// rsess is one session of an attached engine.
type rsess struct {
	info   proto.SessionInfo
	lines  []gui.Line // the newest ringMax lines, by seq
	acked  uint64
	unread int
	gone   bool // dismissed in this window
	// the spool (history.go): seeded once; spoolKey is the tab's key there; hist the lines of the
	// tab's earlier relay sessions (seq 0); heldLast the newest seq the spool held of this session,
	// mergeOpen until the first line of the relay is merged after it (where a gap may be marked)
	seeded    bool
	spoolKey  string
	hist      []gui.Line
	heldLast  uint64
	mergeOpen bool
}

func (r *rsess) last() uint64 {
	if len(r.lines) == 0 {
		return 0
	}
	return r.lines[len(r.lines)-1].Seq
}

// conn is the link to one squatter: a remote.Link whose sink (the conn itself) renames what the
// engine sends into the window's ids and hands it to a front/gui Head.
type conn struct {
	s    *Service
	pre  prefixer
	link *remote.Link
	gh   *gui.Head
	// local runs the worlds' scripts on this computer (25 5.3): the link's sink, which hands the
	// conn what they leave to show (nil without Options.Scripts)
	local *remote.Local

	mu    sync.Mutex
	q     config.Squatter
	info  remote.Info
	sess  map[string]*rsess // the engine's session id ->
	order []string
	away  *awayRound
	// echoes are sends this window already showed (a Mudlet script's, echoed into the output):
	// the relay's echo of each is not shown again (localScripts.Echoed)
	echoes map[string][]sentEcho
	// pkgLeft is what each uninstalled package still had running on the engine (packages.go)
	closed bool
	// worlds is the relay's world book as the World manager shows it (worlds.go)
	worlds worldsBook
	// dismissed are the ended sessions closed for good (kept in config until the relay forgets
	// them); asked are those the relay was told to forget on this connection
	dismissed map[string]bool
	asked     map[string]bool
	// ords is each session's ordinal among its world's sessions on this relay (sessionview.go)
	ords map[string]int
	// ctl is the control bookkeeping (control.go)
	ctl      ctlState
	ctlState string // the link state the window last heard control for
	ctlEver  bool   // this relay has served the lock
}

func newConn(s *Service, q config.Squatter, key ed25519.PrivateKey, suspended bool) *conn {
	c := &conn{s: s, pre: prefixer(q.ID), q: q, sess: map[string]*rsess{}, info: remote.Info{State: remote.StateIdle},
		dismissed: map[string]bool{}, asked: map[string]bool{}}
	for _, id := range q.Dismissed {
		c.dismissed[id] = true
	}
	c.gh = gui.NewHead(gui.Options{ID: head.ID("gui:" + q.ID), Emit: gui.EmitFunc(c.emitGUI),
		Input:    func(in head.Input) { c.link.Input(in) },
		OnResync: func(string) { c.link.ModelGet() }})
	var sink head.Head = c
	if sc := s.o.Scripts; sc != nil {
		// the worlds' packages and scripts run here, fed by the relay's stream (25 5.3)
		r := sc.AttachedRunner(q.Name, c.pre.id)
		c.local = remote.NewLocal(remote.LocalConfig{Relay: q.Name, Sink: c, Runner: r, Post: sc.Post})
		r.SetLink(localScripts{c})
		sink = c.local
	}
	caps := display.GUICaps(120, 40, false)
	caps.Client.Name, caps.Client.Version = "WaypointMU Client", s.o.Version
	c.link = remote.NewLink(remote.LinkConfig{
		URL:           s.url(q),
		RootCAs:       s.o.RootCAs,
		Key:           key,
		DeviceName:    s.o.DeviceName,
		ClientName:    "WaypointMU Client",
		Label:         s.o.Config.Settings().ClientLabel, // the player's own name for this device, "" unless typed
		Fingerprint:   q.Fingerprint,
		Display:       &caps,
		Sink:          sink,
		AutoReconnect: s.o.Config.Settings().AutoReconnectSquatters,
		Zlink:         s.o.Config.Settings().RelayCompression,
		OnDevtools: func(m debug.Message) {
			if s.o.OnDevtools != nil {
				s.o.OnDevtools(q.ID, m)
			}
		},
	})
	if c.local != nil {
		c.local.SetLink(c.link)
	}
	if suspended {
		// the window is suspended: the link connects but attaches nothing until Resume
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		c.link.Suspend(ctx)
		cancel()
	}
	return c
}

func (c *conn) setSquatter(q config.Squatter) {
	c.mu.Lock()
	c.q = q
	c.mu.Unlock()
	c.emitState()
}

func (c *conn) connect(ctx context.Context, d time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return c.link.Connect(ctx)
}

func (c *conn) close() {
	c.mu.Lock()
	c.closed = true
	if c.away != nil {
		c.away.stop()
		c.away = nil
	}
	c.mu.Unlock()
	// let go of control this window holds, so the next start does not meet a lease that outlives it
	// (and is not told control "moved")
	if c.link.Has(remote.FeatLock) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		c.link.ReleaseAll(ctx)
		cancel()
	}
	c.link.Close()
}

// retryable is false when retrying cannot help (refused device, changed certificate).
func (c *conn) retryable() bool {
	in := c.link.Info()
	return in.Problem != remote.ProblemAuth && in.Problem != remote.ProblemFingerprint
}

// why is a sentence for a failed connect.
func (c *conn) why(err error) string {
	if in := c.link.Info(); in.Message != "" {
		return in.Message
	}
	return err.Error()
}

func (c *conn) suspend(ctx context.Context) int {
	c.markAway()
	return c.link.Suspend(ctx)
}

func (c *conn) resume(ctx context.Context) error { return c.link.Resume(ctx) }

// ---- head.Head: what the link delivers ----

// ID implements head.Head.
func (c *conn) ID() head.ID { return c.gh.ID() }

// Kind implements head.Head.
func (c *conn) Kind() head.Kind { return head.GUI }

// Close implements head.Head.
func (c *conn) Close(reason string) { c.gh.Close(reason) }

// Deliver implements head.Head (on the link's goroutine, one batch at a time; with local scripts,
// on the engine's loop after they ran).
func (c *conn) Deliver(batch []head.Message) error {
	var fwd []head.Message
	touched := map[string]bool{}
	gotLines := false
	for _, m := range batch {
		switch p := m.Payload.(type) {
		case remote.Info:
			c.linkState(p)
			c.controlLinkChanged(p.State)
		case remote.LockEvent:
			fwd = append(fwd, c.lockEvent(p)...)
		case remote.LockRequest:
			fwd = append(fwd, c.lockRequest(p)...)
		case remote.ControlEntry:
			fwd = append(fwd, c.controlRecord(p.ControlRecord)...)
		case proto.SessionInfo:
			c.sessionState(p)
		case remote.Removed:
			c.removed(p.Session)
		case remote.Lost:
			c.lostEvent(p)
		case remote.Gap:
			c.s.emit("notice", map[string]string{"level": "warn", "session": c.pre.id(p.Session),
				"text": fmt.Sprintf("%d lines were lost while this window was away: the engine no longer had them", p.Missed)})
		case line.Line:
			if p.Gagged {
				continue
			}
			if p.Origin == line.Local && c.takeEcho(m.Session, p.Text()) {
				continue // a send this window showed already (a Mudlet script's)
			}
			if p.Session == "" {
				p.Session = m.Session
			}
			gl := gui.LineFrom(p, "")
			if p.Seq == 0 || m.Class == head.Ephemeral {
				// the link's own notes ("not connected: resume first"): shown, never kept
				gl.Session = c.pre.id(gl.Session)
				fwd = append(fwd, head.Message{Class: m.Class, Session: gl.Session, Payload: gl})
				continue
			}
			c.seed(p.Session)
			ok, gap := c.record(&gl)
			if ok {
				c.persist(p.Session, p.Seq, p, gl.Kind)
				touched[p.Session] = true
				gotLines = true
				if gap != nil {
					fwd = append(fwd, head.Message{Class: m.Class, Session: gap.Session, Seq: gap.Seq, Payload: *gap})
				}
				if c.showsKind(p.Session, gl.Kind) {
					fwd = append(fwd, head.Message{Class: m.Class, Session: gl.Session, Seq: gl.Seq, Payload: gl})
				}
			}
		case gui.Lines: // lines with no session (ext.head head.lines: the engine's own text)
			ls := make(gui.Lines, 0, len(p))
			for _, l := range p {
				l.Session = c.pre.id(l.Session)
				ls = append(ls, l)
			}
			fwd = append(fwd, head.Message{Class: m.Class, Payload: ls})
		case proto.GmcpMsg:
			var data any
			_ = json.Unmarshal(p.Data, &data)
			c.s.emit("gmcp", map[string]any{"session": c.pre.id(m.Session), "package": p.Package, "data": data})
		case proto.MsdpMsg:
			c.s.emit("msdp", map[string]any{"session": c.pre.id(m.Session), "vars": p.Vars})
		case ui.Snapshot:
			trees := make([]ui.TreeSnapshot, len(p.Trees))
			for i, t := range p.Trees {
				t.Session = c.sessionID(t.Session)
				trees[i] = t
			}
			fwd = append(fwd, head.Message{Class: m.Class, Payload: c.pre.snapshot(ui.Snapshot{Trees: trees})})
		case ui.Update:
			ps := make([]ui.Patch, len(p.Patches))
			for i, x := range p.Patches {
				x.Session = c.sessionID(x.Session)
				ps[i] = x
			}
			p.Patches = ps
			fwd = append(fwd, head.Message{Class: m.Class, Payload: c.pre.update(p)})
		case gui.Layout:
			p.Session = c.sessionID(p.Session)
			if c.localWM(p.Session) {
				continue // this computer's scripts arrange the tab (25 5.3)
			}
			fwd = append(fwd, head.Message{Class: m.Class, Session: c.pre.id(p.Session), Payload: c.pre.layout(p)})
		case gui.Event:
			p.Data = c.pre.eventData(p.Data)
			fwd = append(fwd, head.Message{Class: m.Class, Session: c.pre.id(m.Session), Payload: p})
		case remote.Panels:
			// this window's own panel list of the world (ext.head wm): states, badges, attention
			sid := c.pre.id(c.sessionID(p.Session))
			if c.localWM(c.sessionID(p.Session)) {
				continue
			}
			panels := p.Panels
			if panels == nil {
				panels = []wm.PanelView{}
			}
			c.s.emit("model.panels", map[string]any{"session": sid, "panels": panels, "focus": p.Focus})
		case media.Cue:
			// a game sound for this window to play (ext.head media); stops are left to the sound's own end
			if p.Op == media.OpPlay && p.Event != "" {
				c.s.emit("sound", map[string]any{"session": c.pre.id(c.sessionID(p.Session)), "sound": p.Event})
			}
		case display.Caps:
			fwd = append(fwd, m)
		case remote.PkgAsk:
			c.s.asked(c, p) // an install this window asked for: the engine's question (packages.go)
		case remote.PkgChanged:
			sid := p.Session
			if sid == "" {
				sid = c.sessionID(p.World)
			}
			c.s.emit("packages", map[string]any{"world": c.pre.id(sid)})
		case remote.PkgProgress:
			c.s.emit("packages.progress", map[string]any{"world": c.pre.id(p.Session), "text": p.Text})
		case remote.WorldsChanged:
			c.worldsChanged(p.WorldsChange) // the relay's worlds, for the World manager (worlds.go)
		}
	}
	if len(fwd) > 0 {
		if err := c.gh.Deliver(fwd); err != nil && !errors.Is(err, gui.ErrClosed) {
			return err
		}
	}
	for rid := range touched {
		c.emitSession(rid)
	}
	if gotLines {
		c.awayActivity()
	}
	return nil
}

// sessionID is the engine's session id for a session named in the model stream. wpmu names a
// world's trees and window-manager layout by the world ("live") while SWP names the session by its
// id: a name that is no session id but is a session's world name is that session.
func (c *conn) sessionID(s string) string {
	if s == "" {
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.sess[s]; ok {
		return s
	}
	// the world's live session: a world the engine connected again has a new session id, and the
	// old one, ended, may still be listed (the newest live one wins, else the newest ended one)
	found := ""
	for i := len(c.order) - 1; i >= 0; i-- {
		rid := c.order[i]
		if r := c.sess[rid]; r != nil && r.info.Name == s {
			if r.info.State != proto.StateEnded {
				return rid
			}
			if found == "" {
				found = rid
			}
		}
	}
	if found != "" {
		return found
	}
	return s
}

// emitGUI is the gui Head's output: every event goes to the window as it is, except the snapshot,
// which names its source so the window replaces only this engine's trees.
func (c *conn) emitGUI(name string, data any) {
	if s, ok := data.(ui.Snapshot); ok && name == gui.EvSnapshot {
		c.s.emit(name, sourced(string(c.pre), s)) // the id, fixed at creation (c.q changes under c.mu)
		return
	}
	c.s.emit(name, data)
}

// record keeps a line in its session's ring; false for one already held (a replay's seam). gap is
// the one "history gap" line to show before it, when the spool held lines of the session and the
// relay no longer has what lies between (history.go).
func (c *conn) record(l *gui.Line) (ok bool, gap *gui.Line) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rid := l.Session
	r := c.sess[rid]
	if r == nil {
		r = &rsess{info: proto.SessionInfo{ID: rid, Name: rid, State: proto.StateConnected}}
		c.sess[rid] = r
		c.order = append(c.order, rid)
	}
	if l.Seq != 0 && l.Seq <= r.last() {
		return false, nil
	}
	l.Session = c.pre.id(rid)
	if r.mergeOpen && l.Seq != 0 {
		r.mergeOpen = false
		if gapBefore(r.heldLast, l.Seq, r.info.FirstSeq) {
			g := gapLine(c.pre.id(rid), l.Seq, l.Ts)
			gap = &g
			r.lines = append(r.lines, g)
		}
	}
	r.lines = append(r.lines, *l)
	if tail := c.tailMax(); len(r.lines) > tail {
		r.lines = slices.Clone(r.lines[len(r.lines)-tail:])
	}
	if l.Kind == gui.KindGame && l.Seq > r.acked {
		r.unread++
	}
	if l.Kind == gui.KindGame {
		if t := l.Text(); t != "" {
			r.info.LastText = t
		}
	}
	r.gone = false
	show := !c.dismissed[rid] // a closed tab's replay is not sent to the window
	if !show {
		gap = nil
	}
	return show, gap
}

func (c *conn) linkState(in remote.Info) {
	if (in.State == remote.StateAttached || in.State == remote.StateDetached) && (in.HolderID != "" || in.Fingerprint != "") {
		c.s.links.note(string(c.pre), in.HolderID, in.Fingerprint, "")
	}
	c.mu.Lock()
	was := c.info.State
	c.info = in
	for _, s := range in.Sessions {
		if r := c.sess[s.ID]; r != nil {
			r.info = s
		}
	}
	pruned := false
	if in.State == remote.StateAttached && was != remote.StateAttached {
		clear(c.asked)
		held := map[string]bool{}
		for _, s := range in.Sessions {
			held[s.ID] = true
		}
		for id := range c.dismissed {
			if !held[id] {
				c.forgetLocked(id)
				pruned = true
			}
		}
	}
	ids := slices.Clone(c.order)
	c.mu.Unlock()
	if pruned {
		c.saveDismissed()
	}
	if up := func(st string) bool { return st == remote.StateAttached || st == remote.StateDetached }; up(was) && !up(in.State) && c.s.o.OnLinkDown != nil {
		c.s.o.OnLinkDown(c.q.ID) // DevTools commands waiting on this engine get their answer
	}
	if in.State == remote.StateUnreachable || in.State == remote.StateClosed {
		c.s.forgetConsents(c) // the engine declined them when the link went
		c.mu.Lock()
		lost := c.worlds.have
		c.worlds = worldsBook{book: RelayBook{Error: c.q.Name + " is not connected"}}
		book := c.bookLocked()
		c.mu.Unlock()
		if lost {
			c.s.emit("relay-worlds", book) // its worlds are listed again when it is back
		}
	}
	switch {
	case was == remote.StateAttached && in.State != remote.StateAttached:
		c.markAway() // detached or lost: what arrives from now is "while you were away"
	case in.State == remote.StateAttached && was != remote.StateAttached:
		c.startAway()
	}
	c.emitState()
	for _, rid := range ids {
		c.emitSession(rid)
	}
}

// lostEvent tells the window the relay lost this session's game when it stopped (its `lost` frame, or the
// bare close 4410): the shared UI shows the tab's line (state/lost.ts, EngineEvents "lost").
func (c *conn) lostEvent(p remote.Lost) {
	ev := map[string]any{"session": c.pre.id(p.Session)}
	if len(p.Frame) > 0 {
		var f map[string]any
		if json.Unmarshal(p.Frame, &f) == nil {
			delete(f, "t")
			ev["frame"] = f
		}
	}
	c.s.emit("lost", ev)
}

func (c *conn) sessionState(s proto.SessionInfo) {
	c.mu.Lock()
	r := c.sess[s.ID]
	first := r == nil
	if r == nil {
		r = &rsess{}
		c.sess[s.ID] = r
		c.order = append(c.order, s.ID)
		// a session seen for the first time: what the engine counts unread for this device is
		// unread here; the rest of its backlog has been seen
		if s.LastSeq >= s.Unread {
			r.acked = s.LastSeq - s.Unread
		}
	}
	if s.State == proto.StateEnded && r.info.State != proto.StateEnded {
		r.gone = false // an end is news even for a dismissed tab
	}
	r.info = s
	seedNow := first && s.State != ""
	revived := c.dismissed[s.ID] && s.State != proto.StateEnded
	if revived {
		delete(c.dismissed, s.ID)
	}
	tell := c.dismissed[s.ID] && !c.asked[s.ID]
	if tell {
		c.asked[s.ID] = true
	}
	c.mu.Unlock()
	if seedNow {
		c.seed(s.ID)
	} else {
		c.rekey(s.ID)
	}
	if revived {
		c.saveDismissed()
	}
	if tell {
		go c.tellDismiss(s.ID) // closed while the relay could not be told
	}
	c.emitSession(s.ID)
	if first && s.WorldID != "" && s.State != proto.StateEnded && c.s.o.OnRecordSession != nil {
		go c.s.o.OnRecordSession(c.pre.id(s.ID)) // a session of a relay record: the app may offer a link
	}
	c.emitState()
}

// forgetLocked drops everything held of a session (c.mu held).
func (c *conn) forgetLocked(rid string) {
	delete(c.sess, rid)
	delete(c.dismissed, rid)
	delete(c.asked, rid)
	delete(c.ords, rid)
	c.order = slices.DeleteFunc(c.order, func(id string) bool { return id == rid })
}

func (c *conn) removed(rid string) {
	c.s.links.untie(c.pre.id(rid))
	c.mu.Lock()
	was := c.dismissed[rid]
	c.forgetLocked(rid)
	c.mu.Unlock()
	if was {
		c.saveDismissed()
	}
	c.s.emit("session-removed", map[string]string{"id": c.pre.id(rid)})
	c.emitState()
}

// removeAll takes every session of this link off the window (the squatter was removed).
func (c *conn) removeAll() {
	c.mu.Lock()
	ids := slices.Clone(c.order)
	c.sess, c.order = map[string]*rsess{}, nil
	c.mu.Unlock()
	for _, rid := range ids {
		c.s.emit("session-removed", map[string]string{"id": c.pre.id(rid)})
	}
}

// dismiss closes a session's tab. An ended session is closed for good: the relay is told to forget
// it, and until it has (unreachable, or this device may not) the id is remembered here. A live one
// only leaves this window; it keeps running on the relay.
func (c *conn) dismiss(rid string) {
	c.mu.Lock()
	ended := false
	if r := c.sess[rid]; r != nil {
		r.gone = true
		ended = r.info.State == proto.StateEnded
	}
	purge := c.purgeLocked(rid, ended)
	forget := ""
	if r := c.sess[rid]; r != nil && r.info.Host != "" && r.info.Port > 0 && !c.keepOnCloseLocked() {
		forget = mpkg.RelayWorld(r.info.Host, r.info.Port, c.q.Name)
	}
	if ended {
		c.dismissed[rid] = true
		c.asked[rid] = true
	}
	c.mu.Unlock()
	c.s.o.Spool.Forget(purge) // after the unlock: it waits for the file
	c.s.forgetPackages(forget)
	if !ended {
		c.releaseOnClose(rid) // the tab leaves: control it held goes back to the relay
	}
	c.s.emit("session-removed", map[string]string{"id": c.pre.id(rid)})
	if ended {
		c.saveDismissed()
		c.tellDismiss(rid)
		c.emitState()
	}
}

// tellDismiss asks the relay to forget an ended session. Its answer is session.removed; a link
// that is down tells it at the next attach.
func (c *conn) tellDismiss(rid string) {
	if c.link.Info().Role == wire.RoleViewer {
		return // a viewer may not: it stays closed on this device only
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.link.Dismiss(ctx, rid)
}

// saveDismissed keeps the closed sessions with the relay's record.
func (c *conn) saveDismissed() {
	c.s.dmu.Lock()
	defer c.s.dmu.Unlock()
	c.mu.Lock()
	var ids []string
	for id := range c.dismissed {
		ids = append(ids, id)
	}
	qid := c.q.ID
	c.mu.Unlock()
	slices.Sort(ids)
	for _, q := range c.s.o.Config.Squatters() {
		if q.ID == qid && !slices.Equal(q.Dismissed, ids) {
			q.Dismissed = ids
			if _, err := c.s.o.Config.SaveSquatter(q); err != nil {
				c.s.emit("notice", map[string]string{"level": "warn", "text": "could not remember the closed tab: " + err.Error()})
			}
		}
	}
}

// ended reports whether rid's game connection is over (its tab stays until dismissed).
func (c *conn) ended(rid string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	return r != nil && r.info.State == proto.StateEnded
}

func (c *conn) remoteEcho(rid string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	return r != nil && r.info.RemoteEcho
}

func (c *conn) scrollback(rid string, before uint64, limit int) []gui.Line {
	echoes := c.showsKind(rid, gui.KindEcho)
	hidden := func(l gui.Line) bool { return !echoes && l.Kind == gui.KindEcho }
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil {
		return nil
	}
	if limit <= 0 {
		limit = 2000
	}
	lines := r.lines
	if !echoes {
		lines = slices.DeleteFunc(slices.Clone(lines), hidden)
	}
	end := len(lines)
	if before > 0 {
		end = 0
		for end < len(lines) && lines[end].Seq < before {
			end++
		}
	}
	start := max(0, end-limit)
	out := slices.Clone(lines[start:end])
	if start == 0 && len(r.hist) > 0 && len(out) < limit {
		// the ring's start is reached: the tab's earlier sessions' lines (seq 0) come first; a page
		// that begins with seq 0 is the start of the history (history.go)
		h := r.hist
		if !echoes {
			h = slices.DeleteFunc(slices.Clone(h), hidden)
		}
		if len(h) == 0 {
			return out
		}
		if need := limit - len(out) - 1; len(h) > need { // one line of the page is the separator
			h = h[max(len(h)-need, 0):]
		}
		out = append(slices.Clone(h), out...)
		// where the lines kept on this computer end and this session's begin
		out = append(slices.Clone(out[:len(h)]), append([]gui.Line{c.historySep(rid, h)}, out[len(h):]...)...)
	}
	return out
}

// HistorySepText is the line between the lines this computer kept of a tab and the session's own.
func HistorySepText(n int) string {
	return fmt.Sprintf("--- history restored from this computer (%d lines) ---", n)
}

// historySep is that line, a client-only one (never stored, never sent).
func (c *conn) historySep(rid string, h []gui.Line) gui.Line {
	n := 0
	for _, l := range h {
		if l.Kind != KindHistoryGap {
			n++
		}
	}
	return gui.Line{Session: c.pre.id(rid), Kind: gui.KindSystem, Ts: time.Now().UnixMilli(),
		Spans: []gui.Span{{S: HistorySepText(n)}}}
}

// tailMax is how many lines a session keeps in memory.
func (c *conn) tailMax() int {
	if t := c.s.o.Spool.Settings().TailLines; t > 0 {
		return t
	}
	return ringMax
}

func (c *conn) ack(rid string, seq uint64) {
	c.mu.Lock()
	r := c.sess[rid]
	changed, sent := false, false
	if r != nil && seq > r.acked {
		sent = true
		r.acked = seq
		n := 0
		for _, l := range r.lines {
			if l.Kind == gui.KindGame && l.Seq > seq {
				n++
			}
		}
		changed = n != r.unread
		r.unread = n
	}
	c.mu.Unlock()
	if sent {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.link.Ack(ctx, rid, seq) // else everything is unread again at the next launch
	}
	if changed {
		c.emitSession(rid)
	}
}

// ---- the window's view ----

func (c *conn) linkName() string {
	switch c.info.State {
	case remote.StateAttached:
		return "attached"
	case remote.StateUnreachable:
		return "unreachable"
	case remote.StateConnecting, remote.StateIdle:
		if !c.info.Suspended {
			return "unreachable" // not attached yet: nothing live arrives
		}
	}
	return "detached"
}

// infoLocked is a session as the window shows it (c.mu held).
func (c *conn) infoLocked(rid string, r *rsess) engine.SessionInfo {
	s := r.info
	if s.ID == "" {
		s.ID = rid
	}
	name := s.Name
	if name == "" {
		name = rid
	}
	state := s.State
	if state == "" {
		state = proto.StateConnected
	}
	if s.Name != "" || s.Host != "" {
		name = RelayLabel(s.Name, s.Host, s.Port, c.q.Name) // "(unnamed1)": host:port @relay
	}
	in := engine.SessionInfo{ID: c.pre.id(rid), Name: name, Host: s.Host, Port: s.Port, TLS: s.TLS, State: state,
		StartedAt: s.StartedAt, LastSeq: r.last(), Unread: r.unread, Attached: s.Attached, RemoteEcho: s.RemoteEcho,
		Via: c.q.ID, ViaName: c.q.Name, Link: c.linkName(), EndedAt: s.EndedAt, EndReason: s.EndReason, EndDetail: s.EndDetail,
		LastText: s.LastText}
	if len(r.lines) > 0 {
		in.FirstSeq = r.lines[0].Seq
	}
	// the relay's session carries no encoding (its world record does); its game type is the record's own
	// setting first, else what the relay detected for the connection
	in.UTF8, in.Charset = true, "UTF-8"
	var recGame, recTF string
	if w, ok := c.recordLocked(rid, s); ok {
		if !gnet.CharsetIsUTF8(w.Charset) {
			in.UTF8, in.Charset = false, w.Charset
		}
		recGame, recTF = w.GameType, w.Type
	}
	// the player's own saved world (the one this tab is linked to, else the one at its address)
	// says what the game is when the relay's record does not
	if recGame == "" || recGame == "auto" {
		if g := SavedGameType(c.s.savedWorlds(), c.localWorldLocked(rid, r), s.Host, s.Port); g != "" {
			recGame = g
		}
	}
	g := relayGameType(recGame, recTF, s)
	in.GameType, in.GameFamily, in.GameTypeName, in.GameTypeSource = g.Type, g.Family, g.Name, g.Source
	if r.info.LastText != "" && in.LastText == "" {
		in.LastText = r.info.LastText
	}
	return in
}

// SetSavedWorlds tells the service the player's saved worlds, which say what kind of game a relay's
// session is when the relay does not. The app calls it at start and each time the window lists them.
func (s *Service) SetSavedWorlds(worlds []config.World) { s.saved.Store(&worlds) }

func (s *Service) savedWorlds() []config.World {
	if w := s.saved.Load(); w != nil {
		return *w
	}
	return nil
}

// SavedGameType is the game type the player saved for a world: the one with id, else the one at
// host and port; "" when neither names one.
func SavedGameType(worlds []config.World, id, host string, port int) string {
	at := ""
	for _, w := range worlds {
		if w.GameType == "" || w.GameType == "auto" {
			continue
		}
		if id != "" && w.ID == id {
			return w.GameType
		}
		if at == "" && host != "" && w.Port == port && strings.EqualFold(w.Host, host) {
			at = w.GameType
		}
	}
	return at
}

// relayGameType is the game type of a relayed connection: the world record's setting (an override the player
// made, or a TF type hint) when it names one, else the type the relay detected and sent with the session. The
// relay sends the type, not the family; the family and the menu name come from the engine's own table.
func relayGameType(recordGameType, recordTFType string, s proto.SessionInfo) wsess.GameType {
	g := wsess.NewDetector(recordGameType, recordTFType).Result()
	if g.Type == "" && s.GameType != "" {
		g = wsess.GameType{Type: s.GameType, Family: wsess.GameTypeFamily(s.GameType), Name: wsess.GameTypeName(s.GameType), Source: s.GameTypeSource, Confidence: 1}
		if g.Source == "" {
			g.Source = "relay"
		}
	}
	return g
}

// recordLocked is the world record a relay's session was opened from (c.mu held).
func (c *conn) recordLocked(rid string, s proto.SessionInfo) (wire.RelayWorld, bool) {
	for _, w := range c.worlds.book.Worlds {
		if w.Session == rid {
			return w, true
		}
	}
	for _, w := range c.worlds.book.Worlds {
		if strings.EqualFold(w.Name, s.Name) && strings.EqualFold(w.Host, s.Host) {
			return w, true
		}
	}
	return wire.RelayWorld{}, false
}

// emitSessions tells the window every session again: their world records changed.
func (c *conn) emitSessions() {
	c.mu.Lock()
	vs := c.viewsLocked()
	c.mu.Unlock()
	for _, v := range vs {
		c.s.emit("session", v)
	}
}

func (c *conn) sessionInfos() []engine.SessionInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []engine.SessionInfo
	for _, rid := range c.order {
		if r := c.sess[rid]; r != nil && !r.gone && !c.dismissed[rid] {
			out = append(out, c.infoLocked(rid, r))
		}
	}
	return out
}

func (c *conn) emitSession(rid string) {
	c.mu.Lock()
	r := c.sess[rid]
	if r == nil || r.gone || c.dismissed[rid] {
		c.mu.Unlock()
		return
	}
	in := c.viewLocked(rid, r)
	c.mu.Unlock()
	c.s.emit("session", in)
}

func (c *conn) state() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := State{ID: c.q.ID, Name: c.q.Name, Host: c.q.Host, Port: c.q.Port, Problem: c.info.Problem,
		Message: c.info.Message, Sessions: len(c.order), Suspended: c.info.Suspended}
	for _, rid := range c.order {
		if c.dismissed[rid] {
			st.Sessions--
		}
	}
	switch c.info.State {
	case remote.StateIdle:
		st.State = SqIdle
	case remote.StateConnecting:
		st.State = SqConnecting
	case remote.StateAttached, remote.StateDetached:
		st.State = SqConnected
	case remote.StateClosed:
		st.State = SqDisconnected
	default:
		st.State = SqUnreachable
		if c.info.Problem == remote.ProblemAuth || c.info.Problem == remote.ProblemFingerprint {
			st.State = SqRefused
		}
	}
	return st
}

func (c *conn) emitState() { c.s.emit("squatter", c.state()) }

// keepOnCloseLocked is the Keep on close setting: a closed tab then keeps the history the packages
// hold too (the chat window's lines), as it keeps the spool's.
func (c *conn) keepOnCloseLocked() bool {
	sp := c.s.o.Spool
	return sp != nil && sp.Settings().KeepOnClose
}

// forgetPackages tells the local engine the world's tab was closed (not disconnected): the
// packages of that world drop what they kept of its history, so the world opened again starts empty.
func (s *Service) forgetPackages(world string) {
	if world == "" {
		return
	}
	if s.o.ForgetHistory != nil {
		s.o.ForgetHistory(world)
		return
	}
	if f, ok := s.o.Scripts.(interface{ ForgetWorldHistory(world string) }); ok {
		f.ForgetWorldHistory(world)
	}
}
