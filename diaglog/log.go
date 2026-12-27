// SPDX-License-Identifier: GPL-3.0-or-later

// Package diaglog is the on-disk diagnostics log both clients keep (docs/design/20-bug-reports.md,
// "The diagnostics log"): a plain-text, timestamped, redacted record of errors, warnings,
// connection events, script errors with their stacks, library and start-up events, and crashes.
// Each front writes its own file per day (gui-YYYYMMDD.log, tui-YYYYMMDD.log) in the data
// folder's diagnostics folder; old files go after MaxDays, and the folder stays under MaxBytes.
//
// It never records what the user types or what the game sends: callers log events, not text. Every
// message still goes through Redact (passwords in connect lines, @password, GMCP logins, tokens,
// keys, credentials in addresses) and through the secrets registered with AddSecret (a world's
// password), so a script error that quotes a login line cannot put a password on disk.
//
// A *Log is safe from any goroutine, and a nil *Log discards everything. Writing is synchronous
// (one write call per entry, the file opened O_APPEND) so the last entries before a crash are on
// disk; the volume is small: this is not a trace of the session.
package diaglog

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Level is how much the log keeps, set by /set diaglog (or the recorded wpstate_diaglog).
type Level int32

const (
	Off     Level = iota // nothing is written
	Errors               // errors, crashes and warnings
	Normal               // and connection, library, start-up and other events (the default)
	Verbose              // and details: protocol negotiation, script messages, internal notes
)

var levelNames = [...]string{"off", "errors", "normal", "verbose"}

func (l Level) String() string {
	if l < Off || l > Verbose {
		return "normal"
	}
	return levelNames[l]
}

// ParseLevel reads off, errors, normal or verbose (any case; on and 1 mean normal, 0 means off).
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "off", "0", "none", "no":
		return Off, true
	case "errors", "error", "err":
		return Errors, true
	case "normal", "on", "1", "yes", "default":
		return Normal, true
	case "verbose", "debug", "all":
		return Verbose, true
	}
	return Normal, false
}

// Severity is one entry's importance; the level decides which are kept.
type Severity int

const (
	Debug Severity = iota // kept at verbose
	Info                  // kept at normal and verbose
	Warn                  // kept unless off
	Error                 // kept unless off
	Crash                 // a panic: kept unless off
)

var sevNames = [...]string{"DEBUG", "INFO", "WARN", "ERROR", "CRASH"}

func (s Severity) String() string {
	if s < Debug || s > Crash {
		return "INFO"
	}
	return sevNames[s]
}

// keeps reports whether lv records sev.
func (lv Level) keeps(sev Severity) bool {
	switch lv {
	case Off:
		return false
	case Errors:
		return sev >= Warn
	case Normal:
		return sev >= Info
	}
	return true
}

// Defaults of the shipped policy.
const (
	DefaultMaxDays  = 14
	DefaultMaxBytes = 50 << 20
	// maxMessage and maxStack bound one entry.
	maxMessage = 4 << 10
	maxStack   = 40
)

// Config sets up a Log. Zero values are the shipped policy.
type Config struct {
	Dir      string // the diagnostics folder: Dir(dataDir)
	Front    string // "gui" or "tui": the file name's prefix
	Level    Level  // the starting level (Bind and SetLevel change it)
	MaxDays  int    // files older than this many days are removed (default 14)
	MaxBytes int64  // the folder's total size, both fronts together (default 50 MB)
	Version  string // written in each run's first entry
	Now      func() time.Time
	Pid      int // 0: this process
}

// Dir is the diagnostics folder in a data folder (waypointmu/paths.DataDir()).
func Dir(dataDir string) string { return filepath.Join(dataDir, "diagnostics") }

// Log is one front's diagnostics log.
type Log struct {
	cfg   Config
	level atomic.Int32

	mu      sync.Mutex
	f       *os.File
	path    string
	day     string // YYYYMMDD of the open file
	size    int64
	written int64 // bytes since the last prune
	started bool  // the run's first entry is written
	lastErr string
	secrets []string
	perf    perf // perf.go

	redactions atomic.Int64
}

// Open prepares the log; nothing is created on disk until the first entry is kept.
func Open(cfg Config) *Log {
	if cfg.MaxDays <= 0 {
		cfg.MaxDays = DefaultMaxDays
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = DefaultMaxBytes
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Pid == 0 {
		cfg.Pid = os.Getpid()
	}
	if cfg.Front == "" {
		cfg.Front = "wpmu"
	}
	l := &Log{cfg: cfg}
	l.level.Store(int32(cfg.Level))
	return l
}

// Front is "gui" or "tui".
func (l *Log) Front() string {
	if l == nil {
		return ""
	}
	return l.cfg.Front
}

// Folder is the diagnostics folder.
func (l *Log) Folder() string {
	if l == nil {
		return ""
	}
	return l.cfg.Dir
}

// Level is what the log keeps now.
func (l *Log) Level() Level {
	if l == nil {
		return Off
	}
	return Level(l.level.Load())
}

// SetLevel changes what the log keeps; the change itself is recorded (unless the log goes off).
func (l *Log) SetLevel(lv Level) {
	if l == nil {
		return
	}
	old := Level(l.level.Swap(int32(lv)))
	if old != lv && lv != Off {
		l.Write(Info, "diaglog", "", "level "+old.String()+" -> "+lv.String(), nil)
	}
	if lv == Off {
		l.mu.Lock()
		l.closeFile()
		l.mu.Unlock()
	}
}

// Keeps reports whether an entry of sev would be written (to skip building an expensive message).
func (l *Log) Keeps(sev Severity) bool { return l != nil && l.Level().keeps(sev) }

// AddSecret registers a string that must never reach the disk (a world's password). Values shorter
// than 4 characters are ignored: replacing them everywhere would ruin the log, and the pattern
// rules still catch them in login lines.
func (l *Log) AddSecret(s string) {
	if l == nil || len(strings.TrimSpace(s)) < 4 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, x := range l.secrets {
		if x == s {
			return
		}
	}
	l.secrets = append(l.secrets, s)
}

// Errorf, Warnf, Infof and Debugf write one entry without a stack.
func (l *Log) Errorf(cat, session, format string, a ...any) {
	l.writef(Error, cat, session, format, a...)
}
func (l *Log) Warnf(cat, session, format string, a ...any) {
	l.writef(Warn, cat, session, format, a...)
}
func (l *Log) Infof(cat, session, format string, a ...any) {
	l.writef(Info, cat, session, format, a...)
}
func (l *Log) Debugf(cat, session, format string, a ...any) {
	l.writef(Debug, cat, session, format, a...)
}

func (l *Log) writef(sev Severity, cat, session, format string, a ...any) {
	if !l.Keeps(sev) {
		return
	}
	l.Write(sev, cat, session, fmt.Sprintf(format, a...), nil)
}

// Write records one entry: cat is the area (boot, lib, conn, script, crash, page, app...), session
// the world it concerns ("" for none), stack the frames of a script error or a crash, one per line.
func (l *Log) Write(sev Severity, cat, session, msg string, stack []string) {
	l.writeStack(sev, cat, session, msg, stack, maxStack)
}

func (l *Log) writeStack(sev Severity, cat, session, msg string, stack []string, maxStack int) {
	if !l.Keeps(sev) {
		return
	}
	t := l.cfg.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	secrets := l.secrets
	clean := func(s string) string {
		s, n := Redact(s)
		for _, x := range secrets {
			if strings.Contains(s, x) {
				s = strings.ReplaceAll(s, x, Hidden)
				n++
			}
		}
		if n > 0 {
			l.redactions.Add(int64(n))
		}
		return s
	}
	var b strings.Builder
	b.WriteString(t.Format("2006-01-02 15:04:05.000 -07:00"))
	b.WriteString(" #")
	b.WriteString(strconv.Itoa(l.cfg.Pid))
	b.WriteByte(' ')
	fmt.Fprintf(&b, "%-5s %-7s ", sev, oneWord(cat))
	if session != "" {
		b.WriteString(clean(oneLine(session, 80)))
		b.WriteString(": ")
	}
	b.WriteString(clean(oneLine(msg, maxMessage)))
	b.WriteByte('\n')
	if len(stack) > maxStack {
		more := len(stack) - maxStack
		stack = append(stack[:maxStack:maxStack], fmt.Sprintf("(%d more frames)", more))
	}
	for _, f := range stack {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		b.WriteString("    ")
		b.WriteString(clean(oneLine(f, 512)))
		b.WriteByte('\n')
	}
	l.appendLocked(t, b.String())
}

// Panic records a crash: the recovered value and the goroutine's stack.
func (l *Log) Panic(cat string, v any, stack []byte) {
	if l == nil {
		return
	}
	var frames []string
	for _, s := range strings.Split(strings.TrimSpace(string(stack)), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			frames = append(frames, s)
		}
	}
	l.Write(Crash, cat, "", fmt.Sprintf("panic: %v", v), frames)
}

// Recover is deferred at the top of a goroutine: a panic is recorded, then goes on (the program
// still crashes as it would have; the log has the reason).
//
//	defer log.Recover("loop")
func (l *Log) Recover(cat string) {
	if v := recover(); v != nil {
		l.Panic(cat, v, debug.Stack())
		panic(v)
	}
}

// Close closes the file; a later entry opens it again.
func (l *Log) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closeFile()
}

func (l *Log) closeFile() {
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
}

// Path is the file being written ("" before the first entry).
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path
}

// Redactions is how many secrets were removed from what this process wrote.
func (l *Log) Redactions() int64 {
	if l == nil {
		return 0
	}
	return l.redactions.Load()
}

func oneWord(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "-"
	}
	return strings.Map(func(r rune) rune {
		if r <= ' ' {
			return '_'
		}
		return r
	}, s)
}

// oneLine keeps an entry's message on its line: newlines become " | ", control characters go, and
// it is cut at max bytes (on a character boundary).
func oneLine(s string, max int) string {
	s = strings.TrimRight(s, "\r\n")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n", " | ")
	s = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > max {
		cut := max
		for cut > 0 && (s[cut]&0xC0) == 0x80 {
			cut--
		}
		s = s[:cut] + " (cut)"
	}
	return s
}

// Script records a script's message as the Console has it (devtools.Hub.SetLogSink): errors and
// warnings at every level but off, everything else (a script's own prints) only at verbose.
// source is lua, js, tf or engine; owner the package or script.
func (l *Log) Script(level, source, owner, session, text string, stack []string) {
	sev := Debug
	switch level {
	case "error":
		sev = Error
	case "warn":
		sev = Warn
	}
	if !l.Keeps(sev) {
		return
	}
	who := strings.TrimSpace(source + " " + owner)
	if who != "" {
		text = "[" + who + "] " + text
	}
	l.Write(sev, "script", session, text, stack)
}
