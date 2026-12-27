// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

// What a beta needs to see what was slow and what failed (docs/design/20-bug-reports.md, "The
// diagnostics log"): script timings and overruns, package downloads and installs, and view changes.
// Names of code and packages only; the usual redaction and level apply.

const (
	// summaryEvery is how often, at most, the changed timings are written while scripts run.
	summaryEvery = 5 * time.Minute
	// summaryRows bounds one summary: the slowest steps that ran since the last.
	summaryRows = 20
)

type perf struct {
	wd     *core.Watchdog
	last   time.Time
	counts map[string]int // calls already in a summary, by step
	warned map[string]int // overruns so far, by step
	stages map[string]string
}

// Watch records w's calls: an overrun as it happens, the timings in summaries.
func (l *Log) Watch(w *core.Watchdog) {
	if l == nil || w == nil {
		return
	}
	l.mu.Lock()
	l.perf.wd, l.perf.last = w, l.cfg.Now()
	l.mu.Unlock()
	w.Observe(l.callDone)
}

func (l *Log) callDone(d core.CallDone) {
	if d.Soft || d.Hard {
		l.mu.Lock()
		if l.perf.warned == nil {
			l.perf.warned = map[string]int{}
		}
		kind := "soft"
		if d.Hard {
			kind = "hard"
		}
		k := kind + " " + d.Name + " " + d.Step
		l.perf.warned[k]++
		n := l.perf.warned[k]
		l.mu.Unlock()
		// a script that overruns in a loop must not fill the log: the first few, then each power of ten
		if n <= 3 || n == 10 || n == 100 || n%1000 == 0 {
			what := "over its soft limit"
			if d.Hard {
				what = "stopped at its hard limit (timeout)"
			}
			l.Warnf("timing", strings.TrimPrefix(d.Ctx, "world:"), "%s %s %s after %d ms (time %d)",
				d.Name, d.Step, what, d.Took.Milliseconds(), n)
		}
	}
	l.mu.Lock()
	due := l.cfg.Now().Sub(l.perf.last) >= summaryEvery
	l.mu.Unlock()
	if due {
		l.Summary()
	}
}

// Summary writes the timings of the steps that ran since the last one: at a disconnect and a close,
// before the log is read, and every few minutes while scripts run.
func (l *Log) Summary() {
	if !l.Keeps(Info) {
		return
	}
	l.mu.Lock()
	w := l.perf.wd
	l.mu.Unlock()
	if w == nil {
		return
	}
	all := w.Timing()
	var rows []string
	l.mu.Lock()
	l.perf.last = l.cfg.Now()
	if l.perf.counts == nil {
		l.perf.counts = map[string]int{}
	}
	more := 0
	for _, s := range all {
		k := s.Name + " " + s.Step
		if l.perf.counts[k] == s.Count {
			continue
		}
		l.perf.counts[k] = s.Count
		if len(rows) < summaryRows {
			rows = append(rows, s.String())
		} else {
			more++
		}
	}
	l.mu.Unlock()
	for _, r := range rows {
		l.Infof("timing", "", "%s", r)
	}
	if more > 0 {
		l.Infof("timing", "", "(%d faster steps left out)", more)
	}
}

// Package records what became of a package: a download's stage, a check, an install.
func (l *Log) Package(world string, failed bool, what string) {
	sev := Info
	if failed {
		sev = Warn
	}
	if l.Keeps(sev) {
		l.Write(sev, "pkg", world, what, nil)
	}
}

// View records what a world's tab now shows ("immersive mu/core/room"), when it changed.
func (l *Log) View(world, shows string) {
	if !l.Keeps(Info) {
		return
	}
	l.mu.Lock()
	if l.perf.stages == nil {
		l.perf.stages = map[string]string{}
	}
	same := l.perf.stages[world] == shows
	l.perf.stages[world] = shows
	l.mu.Unlock()
	if !same {
		l.Write(Info, "view", world, shows, nil)
	}
}
