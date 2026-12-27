// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Timings of the calls a Watchdog times, per script (package) and step: for /scripts timing and the
// diagnostics log. They hold names of code only, never arguments or text.

// CallDone is one finished call.
type CallDone struct {
	Ctx  string // the execution context ("world:<name>", "" when not given)
	Name string // the script or package: "lua:pkg:mu/typhon/core", "js:<id>"
	Step string // what of it ran: a JavaScript handler's name, a Lua function's "file:line"
	Took time.Duration
	Soft bool // over the soft limit
	Hard bool // stopped at the hard limit
}

// CallStat is the calls of one step so far.
type CallStat struct {
	Name, Step string
	Count      int
	Total, Max time.Duration
	Soft, Hard int
}

// Avg is the mean length of a call.
func (s CallStat) Avg() time.Duration {
	if s.Count == 0 {
		return 0
	}
	return s.Total / time.Duration(s.Count)
}

// maxStats bounds the table; calls of further steps are counted together.
const maxStats = 500

type statKey struct{ name, step string }

// SetStep names what of the script this call runs.
func (c *Call) SetStep(step string) {
	if c != nil {
		c.step = step
	}
}

// Observe has fn told of every call that ends, on the goroutine that ended it. One observer.
func (w *Watchdog) Observe(fn func(CallDone)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.observer = fn
}

// Timing lists the steps timed so far, the slowest (by longest call) first.
func (w *Watchdog) Timing() []CallStat {
	w.mu.Lock()
	out := make([]CallStat, 0, len(w.stats))
	for _, s := range w.stats {
		out = append(out, *s)
	}
	w.mu.Unlock()
	slices.SortFunc(out, func(a, b CallStat) int {
		return cmp.Or(cmp.Compare(b.Max, a.Max), strings.Compare(a.Name, b.Name), strings.Compare(a.Step, b.Step))
	})
	return out
}

// record adds a finished call to the table and tells the observer.
func (w *Watchdog) record(c *Call) {
	took := w.clock.Now().Sub(c.started)
	name, step := c.name, c.step
	if step == "" { // "js:<id>: <handler>"
		name, step, _ = strings.Cut(name, ": ")
	} else {
		name, _, _ = strings.Cut(name, ": ")
	}
	d := CallDone{Ctx: c.ctx, Name: name, Step: step, Took: took, Hard: c.hard.Load()}
	// computed here too: where timers cannot run while a script does (js/wasm), the soft one is late
	d.Soft = c.softLim > 0 && took > c.softLim || c.soft.Load()
	w.mu.Lock()
	if w.stats == nil {
		w.stats = map[statKey]*CallStat{}
	}
	k := statKey{name, step}
	s := w.stats[k]
	if s == nil {
		if len(w.stats) >= maxStats {
			k = statKey{name: "(others)"}
			s = w.stats[k]
		}
		if s == nil {
			s = &CallStat{Name: k.name, Step: k.step}
			w.stats[k] = s
		}
	}
	s.Count++
	s.Total += took
	s.Max = max(s.Max, took)
	if d.Soft {
		s.Soft++
	}
	if d.Hard {
		s.Hard++
	}
	fn := w.observer
	w.mu.Unlock()
	if fn != nil {
		fn(d)
	}
}

// String is a step's line: "lua:pkg:x main.lua:12: 3 calls, average 2 ms, longest 5 ms".
func (s CallStat) String() string {
	out := s.Name
	if s.Step != "" {
		out += " " + s.Step
	}
	out += fmt.Sprintf(": %d calls, average %s, longest %s", s.Count, millis(s.Avg()), millis(s.Max))
	if s.Soft > 0 {
		out += fmt.Sprintf(", %d over the soft limit", s.Soft)
	}
	if s.Hard > 0 {
		out += fmt.Sprintf(", %d timed out", s.Hard)
	}
	return out
}

func millis(d time.Duration) string {
	if d < 10*time.Millisecond {
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

// TimingLines is /scripts timing: the slowest n steps.
func (w *Watchdog) TimingLines(n int) []string {
	all := w.Timing()
	if len(all) == 0 {
		return []string{"No script has run yet."}
	}
	out := []string{"Script timings since the client started, slowest first:"}
	for i, s := range all {
		if i == n {
			out = append(out, fmt.Sprintf("  (%d more steps)", len(all)-n))
			break
		}
		out = append(out, "  "+s.String())
	}
	return out
}
