// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"sync"
	"time"
)

// The line pipeline across contexts (24 section 2.1). Main is the sequencer of each world's
// lines: it receives and decodes, freezes a WorldState, pre-matches the world context's
// triggers, hands the line to the TF context, then (on a hit) to the world context, then
// displays. A world's next line starts only when the previous one is committed, so neither TF nor
// the world's handlers ever see lines out of order; different worlds interleave.

// LineJob is one game line on its way through the contexts.
type LineJob struct {
	World string
	Seq   uint64      // per world, from 1
	Line  any         // the decoded line, in the client's own type
	State *WorldState // frozen when the line was received (nil when the client freezes none)
	Hit   bool        // the pre-match: the world context has to see the line
	TF    any         // TF's verdict (Line message answered with TFVerdict)
	Final any         // the world context's verdict (Dispatch answered with Final); nil on a miss
	Recv  time.Time   // when Push received it
}

// LineStages are the steps of 24 section 2.1, supplied by the client. TF and World answer through
// done; done must be called exactly once, on the main loop (a context answers through its
// MainPort). While contexts are inline a stage may call done before it returns.
type LineStages struct {
	// PreMatch runs on main: whether the world context's published matchers hit the line (a pure
	// function of the line). Nil: every line is a hit when World is set.
	PreMatch func(j *LineJob) bool
	// TF runs in the TF context (ProcessText and CheckWatch) and answers TF's verdict. Nil: no TF.
	TF func(j *LineJob, done func(verdict any))
	// World runs in the world context on a hit (the trigger dispatch, Lua then JS) and answers the
	// world's verdict. Nil: every line is a miss.
	World func(j *LineJob, done func(final any))
	// Commit runs on main: merge and display (j.TF, and j.Final on a hit), then the display hooks.
	Commit func(j *LineJob)
}

// LineStats are a world's line counts and latency (receive to commit), for the measurements of
// 24 section 2.8.
type LineStats struct {
	Lines      int64
	Hits       int64
	Latency    time.Duration // total
	MaxLatency time.Duration
	Waited     time.Duration // total time lines spent queued behind an earlier line of their world
}

// LineSequencer runs each world's lines through LineStages in order. Its methods are called on
// the main loop.
type LineSequencer struct {
	cs    *Contexts // nil: stages run where they are called
	st    LineStages
	tf    func() *Context
	world func(world string) *Context
	clock Clock

	mu     sync.Mutex // guards stats only (read from anywhere)
	worlds map[string]*lineQueue
	stats  map[string]*LineStats
}

type lineQueue struct {
	seq     uint64
	pending []*LineJob
	busy    bool // a line is in flight
	inNext  bool // next is on the stack (an inline answer returns to its loop)
}

// LineSequencerOptions name the contexts the stages run in.
type LineSequencerOptions struct {
	Contexts *Contexts // the stages are dispatched into TF's and the world's contexts; nil: run in place
	// TF is the TF context (nil: TF's stage runs on main).
	TF func() *Context
	// World is the world's context (nil, or a nil answer: the world stage runs on main).
	World func(world string) *Context
	Clock Clock // default the main loop's clock, or RealClock
}

// NewLineSequencer returns a sequencer over st.
func NewLineSequencer(st LineStages, o LineSequencerOptions) *LineSequencer {
	clk := o.Clock
	if clk == nil {
		if o.Contexts != nil {
			clk = o.Contexts.main.Clock()
		} else {
			clk = RealClock{}
		}
	}
	return &LineSequencer{cs: o.Contexts, st: st, tf: o.TF, world: o.World, clock: clk,
		worlds: map[string]*lineQueue{}, stats: map[string]*LineStats{}}
}

// Push queues a line of world and runs it as soon as the world's earlier lines are committed
// (at once when none is pending). It returns the line's sequence number.
func (s *LineSequencer) Push(world string, line any, state *WorldState) uint64 {
	q := s.worlds[world]
	if q == nil {
		q = &lineQueue{}
		s.worlds[world] = q
	}
	q.seq++
	j := &LineJob{World: world, Seq: q.seq, Line: line, State: state, Recv: s.clock.Now()}
	q.pending = append(q.pending, j)
	if !q.busy {
		s.next(q)
	}
	return j.Seq
}

// Pending is how many lines of world are queued or in flight.
func (s *LineSequencer) Pending(world string) int {
	if q := s.worlds[world]; q != nil {
		return len(q.pending)
	}
	return 0
}

// Forget drops a world's queue (its session closed); lines in flight are still committed.
func (s *LineSequencer) Forget(world string) {
	if q := s.worlds[world]; q != nil && !q.busy {
		delete(s.worlds, world)
	}
}

// Stats are world's line statistics.
func (s *LineSequencer) Stats(world string) LineStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.stats[world]; st != nil {
		return *st
	}
	return LineStats{}
}

// next starts the line at the head of q, and the ones after it as each commits. Inline stages
// answer before they return, so this loops instead of recursing.
func (s *LineSequencer) next(q *lineQueue) {
	q.inNext = true
	defer func() { q.inNext = false }()
	for len(q.pending) > 0 && !q.busy {
		j := q.pending[0]
		q.busy = true
		wait := s.clock.Now().Sub(j.Recv)
		j.Hit = s.st.World != nil && (s.st.PreMatch == nil || s.st.PreMatch(j))
		s.runTF(j, func() {
			if j.Hit {
				s.runWorld(j, func() { s.commit(q, j, wait) })
				return
			}
			s.commit(q, j, wait)
		})
	}
}

func (s *LineSequencer) commit(q *lineQueue, j *LineJob, wait time.Duration) {
	if s.st.Commit != nil {
		s.st.Commit(j)
	}
	lat := s.clock.Now().Sub(j.Recv)
	s.mu.Lock()
	st := s.stats[j.World]
	if st == nil {
		st = &LineStats{}
		s.stats[j.World] = st
	}
	st.Lines++
	if j.Hit {
		st.Hits++
	}
	st.Latency += lat
	st.MaxLatency = max(st.MaxLatency, lat)
	st.Waited += wait
	s.mu.Unlock()
	q.pending = q.pending[1:]
	q.busy = false
	if len(q.pending) == 0 {
		q.pending = nil
	}
	// an asynchronous answer resumes the world's queue here; an inline one returns to next's loop
	if !q.inNext {
		s.next(q)
	}
}

func (s *LineSequencer) runTF(j *LineJob, then func()) {
	if s.st.TF == nil {
		then()
		return
	}
	var c *Context
	if s.tf != nil {
		c = s.tf()
	}
	s.stage(c, func(done func(any)) { s.st.TF(j, done) }, func(v any) { j.TF = v; then() })
}

func (s *LineSequencer) runWorld(j *LineJob, then func()) {
	var c *Context
	if s.world != nil {
		c = s.world(j.World)
	}
	s.stage(c, func(done func(any)) { s.st.World(j, done) }, func(v any) { j.Final = v; then() })
}

// stage runs f in c (or in place) and continues with then on main, outside the context: an
// answer given before f returns (inline) continues after it, a later one when it comes. Only the
// first answer counts.
func (s *LineSequencer) stage(c *Context, f func(done func(any)), then func(any)) {
	var answered, returned bool
	var val any
	done := once(func(v any) {
		if returned {
			then(v)
			return
		}
		answered, val = true, v
	})
	if c != nil {
		c.Dispatch(func() { f(done) })
	} else {
		f(done)
	}
	returned = true
	if answered {
		then(val)
	}
}

// once makes done answer only the first time.
func once(f func(any)) func(any) {
	var called bool
	return func(v any) {
		if called {
			return
		}
		called = true
		f(v)
	}
}
