// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"sort"
	"time"
)

// MaxStopWatchMillis is the most a stopwatch holds, either way: 1e12 seconds.
const MaxStopWatchMillis int64 = 1_000_000_000_000_000

// StopWatches are a world's stopwatches: numbered from 1 (a new one takes the lowest free
// number), optionally named, measured on a clock. Mudlet's stopwatch functions are hooks over it.
// Not safe for concurrent use: it belongs to its world's loop.
type StopWatches struct {
	now func() time.Time
	w   map[int]*StopWatch
}

// StopWatch is one stopwatch. A stopwatch that was never started (nor adjusted) holds no time.
type StopWatch struct {
	Name       string
	Persistent bool // kept with the profile (the host saves it)

	initialised bool
	running     bool
	start       int64 // effective start while running (Unix milliseconds)
	elapsed     int64 // milliseconds while stopped
}

// NewStopWatches makes an empty set measured on now.
func NewStopWatches(now func() time.Time) *StopWatches {
	return &StopWatches{now: now, w: map[int]*StopWatch{}}
}

func clampMillis(ms int64) int64 { return max(-MaxStopWatchMillis, min(ms, MaxStopWatchMillis)) }

// Create adds a stopwatch under the lowest free number; it answers the number (0 and the number
// of the one holding it when name is taken).
func (s *StopWatches) Create(name string) (id, taken int) {
	if name != "" {
		if t := s.Find(name); t != 0 {
			return 0, t
		}
	}
	id = 1
	for s.w[id] != nil {
		id++
	}
	s.w[id] = &StopWatch{Name: name}
	return id, 0
}

// Get is the stopwatch numbered id (nil when there is none).
func (s *StopWatches) Get(id int) *StopWatch { return s.w[id] }

// Find is the lowest number of a stopwatch called name ("" finds the first unnamed one), 0 when
// there is none.
func (s *StopWatches) Find(name string) int {
	for _, id := range s.IDs() {
		if s.w[id].Name == name {
			return id
		}
	}
	return 0
}

// IDs lists the numbers in use, in order.
func (s *StopWatches) IDs() []int {
	out := make([]int, 0, len(s.w))
	for id := range s.w {
		out = append(out, id)
	}
	sort.Ints(out)
	return out
}

// Delete removes a stopwatch; false when there was none.
func (s *StopWatches) Delete(id int) bool {
	if s.w[id] == nil {
		return false
	}
	delete(s.w, id)
	return true
}

// Running reports whether it is measuring.
func (w *StopWatch) Running() bool { return w.running }

// Start starts it (from where it stopped); false when it was already running.
func (s *StopWatches) Start(w *StopWatch) bool {
	now := s.now().UnixMilli()
	if !w.initialised {
		w.initialised, w.running, w.start = true, true, now
		return true
	}
	if w.running {
		return false
	}
	w.start = now - w.elapsed
	w.running = true
	return true
}

// Stop stops it; false when it was not running.
func (s *StopWatches) Stop(w *StopWatch) bool {
	if !w.initialised || !w.running {
		return false
	}
	w.elapsed = s.Elapsed(w)
	w.running = false
	return true
}

// Reset sets a stopped stopwatch back to holding no time, and a running one's time back to zero
// (it keeps running); false when it held no time already.
func (s *StopWatches) Reset(w *StopWatch) bool {
	if !w.initialised {
		return false
	}
	if !w.running {
		w.elapsed, w.initialised = 0, false
		return true
	}
	w.start = s.now().UnixMilli()
	return true
}

// Adjust adds ms to its time (clamped to the range it holds).
func (s *StopWatches) Adjust(w *StopWatch, ms int64) {
	w.initialised = true
	if !w.running {
		w.elapsed = clampMillis(w.elapsed + ms)
		return
	}
	now := s.now().UnixMilli()
	el := clampMillis(clampMillis(now-w.start) + ms)
	w.start = now - el
}

// Elapsed is its time in milliseconds.
func (s *StopWatches) Elapsed(w *StopWatch) int64 {
	if !w.initialised {
		return 0
	}
	if !w.running {
		return w.elapsed
	}
	return clampMillis(s.now().UnixMilli() - w.start)
}
