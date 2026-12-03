// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

// A crash the program cannot recover from (a panic on any goroutine, a fatal runtime error) ends
// the process before anything of ours runs. CatchCrashes points Go's own crash report at a file of
// this run in the diagnostics folder (runtime/debug.SetCrashOutput); the next start of the same
// client moves it into the log as a CRASH entry (ImportCrashes) and removes the file.

// Begin is what a client calls once at start: earlier crashes are moved into the log, this run's
// crash report is caught, and (at normal and verbose) the run's first entry is written.
func (l *Log) Begin() {
	if l == nil || l.Level() == Off {
		return
	}
	l.ImportCrashes()
	if err := l.CatchCrashes(); err != nil {
		l.Warnf("diaglog", "", "crash reports will not be kept: %v", err)
	}
	if l.Keeps(Info) {
		t := l.cfg.Now()
		l.mu.Lock()
		if l.f == nil {
			if err := l.openLocked(t, t.Format("20060102")); err != nil {
				l.lastErr = err.Error()
			}
		}
		l.mu.Unlock()
	}
}

func (l *Log) crashFile() string {
	return filepath.Join(l.cfg.Dir, fmt.Sprintf("%s-%d.crash", l.cfg.Front, l.cfg.Pid))
}

// CatchCrashes makes this run's fatal crash report go to its crash file. Call it once, early in
// main. It does nothing when the level is off.
func (l *Log) CatchCrashes() error {
	if l == nil || l.Level() == Off {
		return nil
	}
	if err := os.MkdirAll(l.cfg.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(l.crashFile(), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // SetCrashOutput keeps its own duplicate of the descriptor
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}

// ReleaseCrashes is called on a clean exit: this run did not crash, so its empty crash file goes.
func (l *Log) ReleaseCrashes() {
	if l == nil {
		return
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	p := l.crashFile()
	if st, err := os.Stat(p); err == nil && st.Size() == 0 {
		_ = os.Remove(p)
	}
}

// ImportCrashes writes every crash report an earlier run of this front left (its first line as the
// message, the rest as the stack, redacted like any entry) and removes the files. It reports how
// many crashes it found. This run's own file is left alone.
func (l *Log) ImportCrashes() int {
	if l == nil {
		return 0
	}
	own := l.crashFile()
	matches, _ := filepath.Glob(filepath.Join(l.cfg.Dir, l.cfg.Front+"-*.crash"))
	n := 0
	for _, p := range matches {
		if p == own {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		st, _ := os.Stat(p)
		_ = os.Remove(p)
		text := strings.TrimSpace(string(b))
		if text == "" {
			continue
		}
		lines := strings.Split(text, "\n")
		var stack []string
		for _, s := range lines[1:] {
			if s = strings.TrimRight(s, "\r"); strings.TrimSpace(s) != "" {
				stack = append(stack, s)
			}
		}
		when := ""
		if st != nil {
			when = " (" + st.ModTime().Format("2006-01-02 15:04:05") + ")"
		}
		pid := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), l.cfg.Front+"-"), ".crash")
		// the crashing goroutine comes first: keep the report's first 200 lines
		l.writeStack(Crash, "crash", "", fmt.Sprintf("an earlier run (#%s%s) crashed: %s", pid, when, lines[0]), stack, 200)
		n++
	}
	return n
}
