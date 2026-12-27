// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/ledger"
)

// Where the level comes from, first match wins:
//
//  1. %diaglog: /set diaglog=verbose, for this session (a startup file can set it every time);
//  2. %wpstate_diaglog: the level recorded in state.json for this client (the GUI's Preferences
//     row, /diaglog level, /wpstate set diaglog);
//  3. normal.

// Var and StateVar are the variables Bind watches.
const (
	Var      = "diaglog"
	StateVar = "wpstate_diaglog"
	stateKey = "diaglog"
)

// RecordedLevel is the level state.json records for front ("" when none is).
func RecordedLevel(dataDir, front string) (Level, bool) {
	return ParseLevel(ledger.Open(dataDir).String(front, stateKey))
}

// RecordLevel writes lv into front's part of state.json (it becomes %wpstate_diaglog).
func RecordLevel(dataDir, front string, lv Level) error {
	return ledger.Open(dataDir).Set(front, []string{stateKey}, lv.String())
}

// StartLevel is the level a run starts with, before the interpreter is up: the recorded one, or
// normal. WPMU_DIAGLOG in env (when not "") wins, for a run that must log from its first moment.
func StartLevel(dataDir, front, env string) Level {
	if lv, ok := ParseLevel(env); ok && env != "" {
		return lv
	}
	if lv, ok := RecordedLevel(dataDir, front); ok {
		return lv
	}
	return Normal
}

// Bind keeps l's level following %diaglog and %wpstate_diaglog in the interpreter. Call it on the
// interpreter's goroutine; the fronts' PollVars after every task reports the changes. An invalid
// %diaglog is reported once through warn (may be nil) and ignored.
func Bind(in *gtfparser.Interp, l *Log, warn func(string)) {
	if in == nil || l == nil {
		return
	}
	warned := ""
	apply := func() {
		v := strings.TrimSpace(in.Var(Var))
		if v != "" {
			if lv, ok := ParseLevel(v); ok {
				l.SetLevel(lv)
				return
			}
			if v != warned && warn != nil {
				warned = v
				warn(fmt.Sprintf("diaglog: %q is not off, errors, normal or verbose; keeping %s", v, l.Level()))
			}
			return
		}
		if lv, ok := ParseLevel(in.Var(StateVar)); ok && strings.TrimSpace(in.Var(StateVar)) != "" {
			l.SetLevel(lv)
			return
		}
		l.SetLevel(l.cfg.Level) // neither is set: the level the run started with
	}
	in.WatchVar(Var)
	in.WatchVar(StateVar)
	in.PollVars() // the baseline: later polls report a change
	in.OnVarChange(func(name, _, _ string) {
		if name == Var || name == StateVar {
			apply()
		}
	})
	apply()
}

// Host is what /diaglog needs from a front.
type Host struct {
	Echo     func(string)              // print one line (a "% " prefix is added)
	Open     func(folder string) error // show the folder in the file manager; nil: print where it is
	SetLevel func(Level) error         // record the level (state.json) and set %diaglog for this session
}

// Command runs /diaglog [status|open|clear|tail [N]|level <level>]. It reports success.
func Command(l *Log, args string, h Host) bool {
	echo := func(f string, a ...any) { h.Echo("% " + fmt.Sprintf(f, a...)) }
	verb, rest, _ := strings.Cut(strings.TrimSpace(args), " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(verb) {
	case "", "status":
		st := l.Status()
		echo("diaglog: level %s; files kept %d days, up to %s for both clients together.", st.Level, st.MaxDays, Size(st.MaxBytes))
		echo("diaglog: folder %s", st.Folder)
		if len(st.Files) == 0 {
			echo("diaglog: no %s log on disk yet.", st.Front)
		}
		for _, f := range st.Files {
			mark := ""
			if f.Open {
				mark = "  (being written)"
			}
			echo("diaglog:   %-22s %9s%s", f.Name, Size(f.Bytes), mark)
		}
		if st.Total > st.Bytes {
			echo("diaglog: %s in the folder altogether (the other client's files too).", Size(st.Total))
		}
		echo("diaglog: %d secrets removed from what this run wrote.", st.Redactions)
		if st.Err != "" {
			echo("diaglog: the last write failed: %s", st.Err)
		}
		return true
	case "open":
		l.Summary()
		folder := l.Folder()
		if h.Open == nil {
			echo("diaglog: the log is in %s", folder)
			return true
		}
		if err := h.Open(folder); err != nil {
			echo("diaglog: could not open %s: %v", folder, err)
			return false
		}
		echo("diaglog: opened %s", folder)
		return true
	case "clear":
		if err := l.Clear(); err != nil {
			echo("diaglog: %v", err)
			return false
		}
		echo("diaglog: this client's diagnostics log was deleted.")
		return true
	case "tail":
		n := 20
		if rest != "" {
			v, err := strconv.Atoi(rest)
			if err != nil || v <= 0 {
				echo("diaglog: tail takes a number of lines")
				return false
			}
			n = min(v, 5000)
		}
		lines, err := l.Tail(n)
		if err != nil {
			echo("diaglog: %v", err)
			return false
		}
		if len(lines) == 0 {
			echo("diaglog: the log is empty.")
		}
		for _, s := range lines {
			h.Echo(s)
		}
		return true
	case "level":
		if rest == "" {
			echo("diaglog: level %s", l.Level())
			return true
		}
		lv, ok := ParseLevel(rest)
		if !ok {
			echo("diaglog: the level is off, errors, normal or verbose")
			return false
		}
		if h.SetLevel != nil {
			if err := h.SetLevel(lv); err != nil {
				echo("diaglog: %v", err)
				return false
			}
		}
		l.SetLevel(lv)
		echo("diaglog: level %s (recorded for this client).", lv)
		return true
	}
	echo("diaglog: usage: /diaglog [status|open|clear|tail [N]|level [off|errors|normal|verbose]]")
	return false
}

// Size is a byte count for people.
func Size(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
}

// ReportHours is how far back a bug report's diagnostics log reaches.
const ReportHours = 24

// ReportMaxBytes caps the diagnostics log a bug report carries (the newest part is kept).
const ReportMaxBytes = 2 << 20

// ReportText is the log a bug report attaches: the last ReportHours hours of this front's log,
// redacted again, with a one-line header. Empty when there is nothing.
func (l *Log) ReportText() string {
	if l == nil {
		return ""
	}
	body, _ := l.Since(ReportHours*time.Hour, ReportMaxBytes)
	if body == "" {
		return ""
	}
	return fmt.Sprintf("# WaypointMU diagnostics log (%s), the last %d hours; level %s; passwords and keys removed\n", l.Front(), ReportHours, l.Level()) + body
}
