// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// spool.go: the desktop's own history of relay sessions, kept on this computer so a relay tab shows
// its past lines after an app restart, or after a relay that no longer has them (waypointmu
// docs/design/37-history-and-durability.md, 23-persistent-scrollback.md). It is waypointmu's
// bufstore (one SQLite file, zstd records, batched async writes) with the client's own bounds
// around it. A spool is keyed by the tab (SessionView.TabKey: holder, local world id when linked,
// else the address, ordinal), never by the relay's session id, which changes at a reconnect; each
// record remembers the relay's session id and seq in bufstore's informational Session field
// ("<sid>#<seq>") so a resume can tell what it already holds.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/bufstore"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/line"
)

// SpoolFile is the spool's file name inside its folder (the client's data folder / SpoolDir).
const (
	SpoolDir  = "relay-history"
	SpoolFile = "relay-history.sqlite"
	// SpoolSettingsFile is where the app keeps the settings (JSON, beside client.json).
	SpoolSettingsFile = "relay-history.json"
)

// SpoolSettings are the spool's bounds. The defaults are safe and local: the spool is the owner's
// own file on the owner's own computer.
type SpoolSettings struct {
	Enabled bool `json:"enabled"`
	// TailLines is how many lines a tab keeps in memory (the window's scrollback); the spool holds
	// more. 5000, as before the spool.
	TailLines int `json:"tailLines"`
	// MaxLines per tab (bufstore's per-world cap), MaxBytesPerWorld per tab, MaxBytesTotal for the file.
	MaxLines         int   `json:"maxLines"`
	MaxBytesPerWorld int64 `json:"maxBytesPerWorld"`
	MaxBytesTotal    int64 `json:"maxBytesTotal"`
	// RetentionDays: lines older than this are dropped (0: kept until a cap drops them).
	RetentionDays int `json:"retentionDays"`
	// KeepOnClose keeps a tab's history when its tab is closed (dismissed). The default (false) is
	// the owner's expectation: closing a world forgets everything this computer kept of it, so
	// opening it again starts clean. A restart, a crash, a detach or a plain disconnect never
	// clears anything either way.
	KeepOnClose bool `json:"keepOnClose"`
}

// DefaultSpoolSettings are on by default: 5000 lines in memory, 10 MiB per tab, 100 MiB in all, 30 days.
func DefaultSpoolSettings() SpoolSettings {
	return SpoolSettings{Enabled: true, TailLines: ringMax, MaxLines: bufstore.DefaultMaxLines,
		MaxBytesPerWorld: 10 << 20, MaxBytesTotal: 100 << 20, RetentionDays: 30}
}

// Normalized fills what is unset with the defaults.
func (s SpoolSettings) Normalized() SpoolSettings {
	d := DefaultSpoolSettings()
	if s.TailLines <= 0 {
		s.TailLines = d.TailLines
	}
	if s.MaxLines <= 0 {
		s.MaxLines = d.MaxLines
	}
	if s.MaxBytesPerWorld <= 0 {
		s.MaxBytesPerWorld = d.MaxBytesPerWorld
	}
	if s.MaxBytesTotal <= 0 {
		s.MaxBytesTotal = d.MaxBytesTotal
	}
	if s.RetentionDays < 0 {
		s.RetentionDays = 0
	}
	return s
}

// SpoolLine is a stored line with the relay session it came from.
type SpoolLine struct {
	Session string // the relay's session id when the line was kept
	Seq     uint64 // the relay's seq of the line in that session
	Time    time.Time
	Line    line.Line
	Kind    string // gui.KindGame, KindEcho or KindSystem
}

// Spool is the bufstore file with the client's bounds. Safe for concurrent use.
type Spool struct {
	dir string
	now func() time.Time

	mu   sync.Mutex
	set  SpoolSettings
	st   *bufstore.Store
	n    map[string]int // lines appended per tab since the last prune
	quar []string       // files set aside as corrupt
}

// OpenSpool opens (creating) the spool in dir. A file that will not open is set aside
// ("<name>.corrupt-<unix>") and a new one is made, so the tabs still work; if even that fails the
// spool is left closed (every call is then a no-op) and the error is returned with it.
func OpenSpool(dir string, set SpoolSettings) (*Spool, error) {
	return openSpool(dir, set, time.Now)
}

func openSpool(dir string, set SpoolSettings, now func() time.Time) (*Spool, error) {
	s := &Spool{dir: dir, set: set.Normalized(), now: now, n: map[string]int{}}
	if err := s.open(); err != nil {
		return s, err
	}
	s.Prune()
	return s, nil
}

func (s *Spool) path() string { return filepath.Join(s.dir, SpoolFile) }

func (s *Spool) open() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	st, err := s.tryOpen()
	if err != nil {
		if q := s.quarantine(); q != "" {
			s.quar = append(s.quar, q)
		}
		if st, err = s.tryOpen(); err != nil {
			return fmt.Errorf("relay history: %w", err)
		}
	}
	s.st = st
	s.chmod()
	return nil
}

// tryOpen opens the file and proves it is readable.
func (s *Spool) tryOpen() (*bufstore.Store, error) {
	st, err := bufstore.Open(s.path(), bufstore.Options{MaxLines: s.set.MaxLines, MaxBytes: s.set.MaxBytesTotal, Now: s.now})
	if err != nil {
		return nil, err
	}
	if _, _, err := st.Status(); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

// quarantine moves the file (and its WAL files) aside; "" when there was none or it could not be.
func (s *Spool) quarantine() string {
	p := s.path()
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	dst := fmt.Sprintf("%s.corrupt-%d", p, s.now().UnixNano())
	if err := os.Rename(p, dst); err != nil {
		if os.Remove(p) != nil {
			return ""
		}
		dst = ""
	}
	for _, x := range []string{"-wal", "-shm"} {
		_ = os.Remove(p + x)
	}
	return dst
}

func (s *Spool) chmod() {
	for _, x := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(s.path()+x, 0o600)
	}
}

// Quarantined are the corrupt files set aside by this spool.
func (s *Spool) Quarantined() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.quar...)
}

// Settings are the bounds in force.
func (s *Spool) Settings() SpoolSettings {
	if s == nil {
		return SpoolSettings{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set
}

// SetSettings changes the bounds; they apply from the next write and prune.
func (s *Spool) SetSettings(set SpoolSettings) {
	if s == nil {
		return
	}
	set = set.Normalized()
	s.mu.Lock()
	s.set = set
	st := s.st
	s.mu.Unlock()
	if st != nil {
		st.SetLimits(set.MaxLines, set.MaxBytesTotal)
	}
	s.Prune()
}

// On reports whether lines are being kept.
func (s *Spool) On() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set.Enabled && s.st != nil
}

func packSession(sid string, seq uint64) string { return sid + "#" + strconv.FormatUint(seq, 10) }

func unpackSession(v string) (string, uint64) {
	i := strings.LastIndexByte(v, '#')
	if i < 0 {
		return v, 0
	}
	n, _ := strconv.ParseUint(v[i+1:], 10, 64)
	return v[:i], n
}

// Append queues a line of a tab (it never waits for the disk). Gagged lines, lines with no seq
// and lines of a private tab are not written; the caller leaves out what was typed with echo off.
func (s *Spool) Append(tab, sid string, seq uint64, l line.Line, kind string) {
	if !s.On() || tab == "" || seq == 0 || l.Gagged {
		return
	}
	k := bufstore.Game
	switch {
	case kind == gui.KindEcho:
		k = bufstore.Echo
	case kind == gui.KindSystem:
		k = bufstore.Script
	case l.Prompt:
		k = bufstore.Prompt
	}
	t := l.Time
	if t.IsZero() {
		t = s.now()
	}
	s.mu.Lock()
	st := s.st
	s.n[tab]++
	due := s.n[tab] >= 2000
	if due {
		s.n[tab] = 0
	}
	s.mu.Unlock()
	if st == nil {
		return
	}
	st.Append(bufstore.Record{World: tab, Time: t, Kind: k, Spans: l.Spans, Session: packSession(sid, seq)})
	if due {
		go s.Prune()
	}
}

// Load is the newest n lines of a tab, oldest first. A read that fails sets the file aside and
// starts a new one (the error is returned, the tab goes on without history).
func (s *Spool) Load(tab string, n int) ([]SpoolLine, error) {
	if s == nil || tab == "" {
		return nil, nil
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st == nil {
		return nil, nil
	}
	_ = st.Flush()
	recs, err := st.Tail(tab, n)
	if err != nil {
		s.recoverFrom(st)
		return nil, err
	}
	out := make([]SpoolLine, 0, len(recs))
	for _, r := range recs {
		sid, seq := unpackSession(r.Session)
		kind := gui.KindGame
		switch r.Kind {
		case bufstore.Echo:
			kind = gui.KindEcho
		case bufstore.Script, bufstore.System:
			kind = gui.KindSystem
		}
		l := r.Line()
		l.Session, l.Seq = sid, seq
		out = append(out, SpoolLine{Session: sid, Seq: seq, Time: r.Time, Line: l, Kind: kind})
	}
	return out, nil
}

// recoverFrom replaces a store that failed with a fresh file (the old one is kept aside).
func (s *Spool) recoverFrom(bad *bufstore.Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st != bad {
		return
	}
	_ = bad.Close()
	s.st = nil
	if q := s.quarantine(); q != "" {
		s.quar = append(s.quar, q)
	}
	if st, err := s.tryOpen(); err == nil {
		s.st = st
		s.chmod()
	}
}

// Rename moves a tab's history to a new key (a tab that got linked to a local world, say). A
// history the new key already has is dropped, as the tab's own is the newer.
func (s *Spool) Rename(oldTab, newTab string) {
	if s == nil || oldTab == newTab || oldTab == "" || newTab == "" {
		return
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st != nil {
		_ = st.Rename(oldTab, newTab)
	}
}

// Tabs are the tabs that have lines kept, with the bytes they take.
func (s *Spool) Tabs() ([]bufstore.WorldStat, int64) {
	if s == nil {
		return nil, 0
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st == nil {
		return nil, 0
	}
	_ = st.Flush()
	ws, total, _ := st.Status()
	return ws, total
}

// Clear forgets the tabs match names (all of them when match is nil); it returns how many.
func (s *Spool) Clear(match func(tab string) bool) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st == nil {
		return 0
	}
	if match == nil {
		ws, _ := s.Tabs()
		_ = st.Clear("")
		return len(ws)
	}
	n := 0
	ws, _ := s.Tabs()
	for _, w := range ws {
		if match(w.World) {
			_ = st.Clear(w.World)
			n++
		}
	}
	return n
}

// Forget removes everything kept of one tab (lines, input history, marks) and returns once it is
// gone from the file: it is queued behind every earlier write of the tab and flushed, so no
// pending write brings it back. It reports whether the tab had anything.
func (s *Spool) Forget(tab string) bool {
	if s == nil || tab == "" {
		return false
	}
	return s.Clear(func(t string) bool { return t == tab }) > 0
}

// Flush writes what is queued.
func (s *Spool) Flush() {
	if s == nil {
		return
	}
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	if st != nil {
		_ = st.Flush()
		s.chmod()
	}
}

// Close writes what is queued and closes the file.
func (s *Spool) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	st := s.st
	s.st = nil
	s.mu.Unlock()
	if st != nil {
		_ = st.Close()
	}
}

// Prune applies the retention and the per-tab byte cap (bufstore bounds lines per tab and the
// whole file itself). A tab over a bound is rewritten with its newest lines that fit.
func (s *Spool) Prune() {
	if s == nil {
		return
	}
	s.mu.Lock()
	st, set := s.st, s.set
	s.mu.Unlock()
	if st == nil {
		return
	}
	_ = st.Flush()
	ws, _, err := st.Status()
	if err != nil {
		return
	}
	var cutoff time.Time
	if set.RetentionDays > 0 {
		cutoff = s.now().Add(-time.Duration(set.RetentionDays) * 24 * time.Hour)
	}
	for _, w := range ws {
		old := !cutoff.IsZero() && w.First.Before(cutoff)
		if !old && w.Bytes <= set.MaxBytesPerWorld {
			continue
		}
		recs, err := st.Tail(w.World, w.Lines)
		if err != nil {
			continue
		}
		var per int64 = 1
		if w.Lines > 0 && w.Bytes > 0 {
			per = max(w.Bytes/int64(w.Lines), 1)
		}
		keep := recs
		if w.Bytes > set.MaxBytesPerWorld {
			if n := int(set.MaxBytesPerWorld / per); n < len(keep) {
				keep = keep[len(keep)-n:]
			}
		}
		if !cutoff.IsZero() {
			i := sort.Search(len(keep), func(i int) bool { return !keep[i].Time.Before(cutoff) })
			keep = keep[i:]
		}
		if len(keep) == len(recs) {
			continue
		}
		_ = st.Clear(w.World)
		for _, r := range keep {
			r.Seq = 0
			st.Append(r)
		}
	}
	_ = st.Flush()
}
