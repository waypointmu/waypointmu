// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// keep.go: how far each relay world has been seen, so that a relay is asked only for what came
// after. With Options.ResumeDir (a phone, whose application is killed while the game goes on) the
// place is kept on disk with the last lines shown up to it, and both come back on the next run;
// without it the place is remembered while the engine runs, where the lines are still in memory.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	gnet "github.com/waypointmu/waypointmu/net"
)

// resumeHolder is a relay Dialer that says which game it holds for a world ("" none).
type resumeHolder interface{ Held(world string) string }

const (
	keptLines = 2000 // Options.ResumeLines' default
	keptAfter = time.Second
)

// keptSession is one world's file.
type keptSession struct {
	World string        `json:"world"`
	Pos   gnet.Position `json:"pos"`
	Lines []gui.Line    `json:"lines"`
}

func (e *Engine) keptFile(world string) string {
	sum := sha256.Sum256([]byte(world))
	return filepath.Join(e.o.ResumeDir, hex.EncodeToString(sum[:12])+".json")
}

func (e *Engine) held(world string) (string, bool) {
	h, ok := e.o.Relay.(resumeHolder)
	if !ok {
		return "", false
	}
	return h.Held(world), true
}

// seenTo notes that s has taken the game in as far as p, and keeps it shortly.
func (e *Engine) seenTo(s *session, p gnet.Position) {
	s.relayPos, s.relaySeq = &p, s.out.seq
	if e.o.ResumeDir == "" || s.keepT != nil {
		return
	}
	s.keepT = time.AfterFunc(keptAfter, func() {
		e.post(func() {
			s.keepT = nil
			e.keep(s)
		})
	})
}

// keep writes s's place and the lines up to it, or forgets them when the relay no longer holds
// that game.
func (e *Engine) keep(s *session) {
	if e.o.ResumeDir == "" || s.noKeep || s.relayPos == nil || e.sessions[s.id()] != s {
		return
	}
	file := e.keptFile(s.id())
	if held, ok := e.held(s.id()); !ok || held != s.relayPos.Session {
		_ = os.Remove(file)
		return
	}
	most := e.o.ResumeLines
	if most <= 0 {
		most = keptLines
	}
	k := keptSession{World: s.id(), Pos: *s.relayPos, Lines: []gui.Line{}}
	all := s.out.lines
	for i := len(all) - 1; i >= 0 && len(k.Lines) < most; i-- {
		// only what the game said is written down: what the player typed is not, nor the client's
		// and scripts' own lines, which can repeat it (/recall). Lines after the place come again.
		if l := all[i]; l.Seq <= s.relaySeq && l.Kind == gui.KindGame {
			l.Session, l.Seq, l.A11y = "", 0, nil
			k.Lines = append(k.Lines, l)
		}
	}
	slices.Reverse(k.Lines)
	b, err := json.Marshal(k)
	if err != nil || os.MkdirAll(e.o.ResumeDir, 0o700) != nil {
		return
	}
	if os.WriteFile(file+".new", b, 0o600) == nil {
		_ = os.Rename(file+".new", file)
	}
}

// keepAll writes every relay world's place now (the engine is closing).
func (e *Engine) keepAll() {
	for _, s := range e.order {
		if s.keepT != nil {
			s.keepT.Stop()
			s.keepT = nil
		}
		e.keep(s)
	}
}

// takeKept puts back what was kept of a new session's relay world, before the window hears of it.
func (e *Engine) takeKept(s *session) {
	if e.o.ResumeDir == "" || len(s.out.lines) > 0 || !e.relayed(s.id()) {
		return
	}
	file := e.keptFile(s.id())
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var k keptSession
	held, ok := e.held(s.id())
	if json.Unmarshal(b, &k) != nil || k.World != s.id() || !ok || held == "" || held != k.Pos.Session {
		_ = os.Remove(file) // another game's, or another player's
		return
	}
	for _, l := range k.Lines {
		l.Session, l.Replay = s.id(), true
		l = s.out.add(l)
		if l.Kind == gui.KindGame {
			e.in.RecordWorldLineStyled(s.id(), l.Text(), "", slices.Clone(l.Spans))
		}
	}
	s.relayPos, s.relaySeq = &k.Pos, s.out.seq
}

// ForgetKeptWorld removes what was kept of a world that is deleted.
func (e *Engine) ForgetKeptWorld(world string) {
	_ = e.Do(func() {
		if s := e.sessions[world]; s != nil {
			s.relayPos, s.noKeep = nil, true
		}
		e.forgetHistory(world)
		if e.o.ResumeDir != "" {
			_ = os.Remove(e.keptFile(world))
		}
	})
}

// ForgetKept removes every kept place and its lines (the player signed out, or another signed in).
func (e *Engine) ForgetKept() {
	_ = e.Do(func() {
		for _, s := range e.order {
			s.relayPos = nil
			e.forgetHistory(s.id())
		}
		if e.o.ResumeDir != "" {
			_ = os.RemoveAll(e.o.ResumeDir)
		}
	})
}
