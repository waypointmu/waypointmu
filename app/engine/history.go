// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// history.go: command history, carried over from squatClient (internal/app/history.go): kept per
// WORLD, persisted, searchable. It is the engine's, so a reconnect or a restart keeps it.

import (
	"bufio"
	"bytes"
	"crypto/sha1" //nolint:gosec // file-name disambiguation only
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Command history is kept per WORLD (not per session) as
// <config>/history/<worldKey>.ndjson, one JSON object {id, ts, text} per line.
// Appends are single O_APPEND writes; deletes and cap compaction rewrite the
// file atomically (temp file + fsync + rename). A torn or corrupt line is
// skipped on load, never fatal.

const maxHistoryText = 256 << 10 // bytes per entry

// HistoryEntry is one remembered input. A multi-line editor block is ONE entry
// (Text contains newlines).
type HistoryEntry struct {
	ID   uint64 `json:"id"`
	TS   int64  `json:"ts"` // unix milliseconds
	Text string `json:"text"`
}

// HistoryOpts is `{regex?, caseSensitive?, limit?, offset?}`.
type HistoryOpts struct {
	Regex         bool `json:"regex,omitempty"`
	CaseSensitive bool `json:"caseSensitive,omitempty"`
	Limit         int  `json:"limit,omitempty"`
	Offset        int  `json:"offset,omitempty"`
}

// HistoryPage is a newest-first window onto the matching entries.
type HistoryPage struct {
	Entries []HistoryEntry `json:"entries"`
	Total   int            `json:"total"` // matches overall, not just this page
}

type historyList struct {
	path      string
	entries   []HistoryEntry // oldest first
	nextID    uint64
	fileLines int // lines currently in the file (drives compaction)
}

type historyStore struct {
	dir   string
	max   func() int
	now   func() time.Time
	mu    sync.Mutex
	lists map[string]*historyList

	mergeChecked map[string]bool // legacy merges settled in this process
}

func newHistoryStore(dir string, max func() int) *historyStore {
	return &historyStore{dir: dir, max: max, now: time.Now, lists: map[string]*historyList{}}
}

// historyFile maps a world key to a safe file name.
func historyFile(key string) string {
	var b strings.Builder
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.TrimLeft(b.String(), ".")
	if name != key || name == "" || len(name) > 80 || windowsReserved(name) {
		sum := sha1.Sum([]byte(key)) //nolint:gosec
		if len(name) > 60 {
			name = name[:60]
		}
		name += "-" + hex.EncodeToString(sum[:4])
	}
	if windowsReserved(name) { // "con.txt-1234" is still the device CON: a prefix is what makes it an ordinary file
		name = "_" + name
	}
	return name + ".ndjson"
}

// get loads (once) the list for key. Caller holds mu.
func (h *historyStore) get(key string) (*historyList, error) {
	if l, ok := h.lists[key]; ok {
		return l, nil
	}
	l := &historyList{path: filepath.Join(h.dir, historyFile(key))}
	f, err := os.Open(l.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("history: %w", err)
	default:
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 4*maxHistoryText)
		for sc.Scan() {
			l.fileLines++
			var e HistoryEntry
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.Text == "" {
				continue // torn / corrupt line
			}
			l.entries = append(l.entries, e)
			if e.ID >= l.nextID {
				l.nextID = e.ID + 1
			}
		}
	}
	if m := h.max(); len(l.entries) > m {
		l.entries = append([]HistoryEntry(nil), l.entries[len(l.entries)-m:]...)
		if err := l.rewrite(); err != nil {
			return nil, err
		}
	}
	h.lists[key] = l
	return l, nil
}

func marshalLine(e HistoryEntry) []byte {
	b, _ := json.Marshal(e) // cannot fail for this type
	return append(b, '\n')
}

// rewrite atomically replaces the file with the in-memory entries.
func (l *historyList) rewrite() error {
	var buf bytes.Buffer
	for _, e := range l.entries {
		buf.Write(marshalLine(e))
	}
	if err := atomicWriteFile(l.path, buf.Bytes()); err != nil {
		return err
	}
	l.fileLines = len(l.entries)
	return nil
}

func atomicWriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	name := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(name)
		return fmt.Errorf("history: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("history: %w", err)
	}
	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("history: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

// record appends text. Blank text and an exact repeat of the newest entry are
// ignored (returns false).
func (h *historyStore) record(key, text string) (bool, error) {
	if strings.TrimSpace(text) == "" {
		return false, nil
	}
	if len(text) > maxHistoryText {
		return false, fmt.Errorf("history: entry too large (%d bytes, max %d)", len(text), maxHistoryText)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	l, err := h.get(key)
	if err != nil {
		return false, err
	}
	if n := len(l.entries); n > 0 && l.entries[n-1].Text == text {
		return false, nil
	}
	e := HistoryEntry{ID: l.nextID, TS: h.now().UnixMilli(), Text: text}
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		return false, fmt.Errorf("history: %w", err)
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return false, fmt.Errorf("history: %w", err)
	}
	_, werr := f.Write(marshalLine(e))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return false, fmt.Errorf("history: %w", werr)
	}
	l.nextID++
	l.fileLines++
	l.entries = append(l.entries, e)
	m := h.max()
	if len(l.entries) > m {
		l.entries = append([]HistoryEntry(nil), l.entries[len(l.entries)-m:]...)
	}
	// compact once the file holds a quarter more lines than the cap
	if l.fileLines > m+m/4+1 {
		if err := l.rewrite(); err != nil {
			return true, err
		}
	}
	return true, nil
}

// matcher builds the entry filter for a query ("" matches everything).
func matcher(query string, o HistoryOpts) (func(string) bool, error) {
	if query == "" {
		return func(string) bool { return true }, nil
	}
	if o.Regex {
		p := query
		if !o.CaseSensitive {
			p = "(?i)" + p
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("invalid regular expression: %w", err)
		}
		return re.MatchString, nil
	}
	if o.CaseSensitive {
		return func(s string) bool { return strings.Contains(s, query) }, nil
	}
	q := strings.ToLower(query)
	return func(s string) bool { return strings.Contains(strings.ToLower(s), q) }, nil
}

// query returns matching entries newest-first.
func (h *historyStore) query(key, q string, o HistoryOpts) (HistoryPage, error) {
	match, err := matcher(q, o)
	if err != nil {
		return HistoryPage{Entries: []HistoryEntry{}}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	l, err := h.get(key)
	if err != nil {
		return HistoryPage{Entries: []HistoryEntry{}}, err
	}
	limit := o.Limit
	if limit <= 0 || limit > 50000 {
		limit = 50000
	}
	off := max(o.Offset, 0)
	page := HistoryPage{Entries: []HistoryEntry{}}
	for i := len(l.entries) - 1; i >= 0; i-- {
		e := l.entries[i]
		if !match(e.Text) {
			continue
		}
		if page.Total >= off && len(page.Entries) < limit {
			page.Entries = append(page.Entries, e)
		}
		page.Total++
	}
	return page, nil
}

func (h *historyStore) remove(key string, id uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, err := h.get(key)
	if err != nil {
		return err
	}
	for i, e := range l.entries {
		if e.ID == id {
			next := make([]HistoryEntry, 0, len(l.entries)-1)
			next = append(append(next, l.entries[:i]...), l.entries[i+1:]...)
			old := l.entries
			l.entries = next
			if err := l.rewrite(); err != nil {
				l.entries = old
				return err
			}
			return nil
		}
	}
	return nil // already gone
}

func (h *historyStore) clear(key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, err := h.get(key)
	if err != nil {
		return err
	}
	if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("history: %w", err)
	}
	l.entries, l.fileLines = nil, 0
	return nil
}

// ---- the engine's API ----

// HistoryRef names the world a history belongs to, for a session this engine does not hold itself
// (a relay's world shown in a tab of this client). The window's keystrokes are this machine's, so
// they are kept here, in the same store and under the same keys as a direct session's.
type HistoryRef struct {
	Name       string // the tab's world name (matched against the saved worlds when WorldID is empty)
	Host       string
	Port       int
	WorldID    string // the saved world, when the caller knows it
	RemoteEcho bool   // the game turned echo off: a password is being typed, nothing is recorded
}

// histTarget is where one session's history lives: the key it records under, and the older
// "h-host:port" file that belongs to the same world once it is a saved one (merged in once).
type histTarget struct {
	key, legacy string
	remoteEcho  bool
}

func addrKey(host string, port int) string {
	return fmt.Sprintf("h-%s:%d", strings.ToLower(host), port)
}

// addrUnique reports whether at most one saved world has this address: only then is an address's
// history certain to be that world's.
func (e *Engine) addrUnique(host string, port int) bool {
	if e.o.Worlds == nil {
		return true
	}
	n := 0
	for _, w := range e.o.Worlds() {
		if strings.EqualFold(w.Host, host) && w.Port == strconv.Itoa(port) {
			n++
		}
	}
	return n <= 1
}

// targetOf is the history target of a world known by name, address and (maybe) saved id.
func (e *Engine) targetOf(r HistoryRef) histTarget {
	if r.WorldID == "" && e.o.SavedWorldID != nil {
		r.WorldID = e.o.SavedWorldID(r.Name, r.Host, r.Port)
	}
	t := histTarget{key: addrKey(r.Host, r.Port), remoteEcho: r.RemoteEcho}
	if r.WorldID != "" {
		t.legacy, t.key = t.key, "w-"+r.WorldID
		if !e.addrUnique(r.Host, r.Port) {
			t.legacy = ""
		}
	}
	return t
}

// historyKey is the world key of a session: "w-"+the saved world id when it was opened from a
// world, else "h-host:port" (squatClient's keys, so its history files carry over).
func (s *session) historyKey() string {
	if s.worldID != "" {
		return "w-" + s.worldID
	}
	return addrKey(s.world.Host, s.port())
}

func (e *Engine) histStore() *historyStore {
	e.histOnce.Do(func() {
		max := e.o.HistoryMax
		if max == nil {
			max = func() int { return 20000 }
		}
		e.hist = newHistoryStore(e.o.HistoryDir, max)
	})
	return e.hist
}

// historyTargetOf resolves a session id to its world's history target: a direct session, an
// attached relay world (by its key or tab), else an error saying why there is none.
func (e *Engine) historyTargetOf(id string) (t histTarget, err error) {
	if id == "" {
		return histTarget{key: "console"}, nil // the Home tab's command line
	}
	_ = e.Do(func() {
		if s := e.sessions[id]; s != nil {
			t = e.targetOf(HistoryRef{Name: s.world.Name, Host: s.world.Host, Port: s.port(), WorldID: s.worldID, RemoteEcho: s.remoteEcho})
			if s.worldID == "" {
				t.legacy = ""
			}
			return
		}
		if aw := e.attached(id); aw != nil {
			if host, port, _, ok := mpkg.ParseRelayWorld(aw.key); ok {
				t = e.targetOf(HistoryRef{Name: id, Host: host, Port: port})
				return
			}
		}
		err = errors.New("no session " + id)
	})
	return
}

// RecordHistory remembers text (a line, or an editor block as one entry) in the session's
// world's history. Nothing is recorded while the game has echo off (a password is being typed)
// or when a line carries a password (connect name password, @password): such entries are
// skipped, not stored masked.
func (e *Engine) RecordHistory(id, text string) error {
	if e.o.HistoryDir == "" {
		return nil
	}
	t, err := e.historyTargetOf(id)
	if err != nil {
		return err
	}
	return e.recordTarget(id, t, text)
}

// RecordHistoryRef is RecordHistory for a session another holder keeps (see HistoryRef); id is the
// window's id for it.
func (e *Engine) RecordHistoryRef(id string, r HistoryRef, text string) error {
	if e.o.HistoryDir == "" {
		return nil
	}
	return e.recordTarget(id, e.targetOf(r), text)
}

func (e *Engine) recordTarget(id string, t histTarget, text string) error {
	if t.remoteEcho {
		return nil
	}
	if _, secret := MaskSecret(text); secret {
		return nil
	}
	if e.SetsSecretSetting(id, text) { // /package settings with a secret's value (pkgsettings.go)
		return nil
	}
	h := e.histStore()
	if err := h.mergeLegacy(t.key, t.legacy); err != nil {
		return err
	}
	_, err := h.record(t.key, text)
	return err
}

// History returns the session's world's history newest-first, filtered by query.
func (e *Engine) History(id, query string, o HistoryOpts) (HistoryPage, error) {
	t, err := e.historyTargetOf(id)
	if err != nil {
		return HistoryPage{Entries: []HistoryEntry{}}, err
	}
	return e.historyTarget(t, query, o)
}

// HistoryOf is History for a session another holder keeps.
func (e *Engine) HistoryOf(r HistoryRef, query string, o HistoryOpts) (HistoryPage, error) {
	return e.historyTarget(e.targetOf(r), query, o)
}

func (e *Engine) historyTarget(t histTarget, query string, o HistoryOpts) (HistoryPage, error) {
	if e.o.HistoryDir == "" {
		return HistoryPage{Entries: []HistoryEntry{}}, errors.New("history is not kept (no data folder)")
	}
	h := e.histStore()
	if err := h.mergeLegacy(t.key, t.legacy); err != nil {
		return HistoryPage{Entries: []HistoryEntry{}}, err
	}
	return h.query(t.key, query, o)
}

// DeleteHistory removes one entry.
func (e *Engine) DeleteHistory(id string, entry uint64) error {
	t, err := e.historyTargetOf(id)
	if err != nil || e.o.HistoryDir == "" {
		return err
	}
	return e.mutateTarget(t, func(h *historyStore) error { return h.remove(t.key, entry) })
}

// ClearHistory removes the world's whole history.
func (e *Engine) ClearHistory(id string) error {
	t, err := e.historyTargetOf(id)
	if err != nil || e.o.HistoryDir == "" {
		return err
	}
	return e.mutateTarget(t, func(h *historyStore) error { return h.clear(t.key) })
}

// DeleteHistoryRef and ClearHistoryRef are the same for a session another holder keeps.
func (e *Engine) DeleteHistoryRef(r HistoryRef, entry uint64) error {
	t := e.targetOf(r)
	return e.mutateTarget(t, func(h *historyStore) error { return h.remove(t.key, entry) })
}

func (e *Engine) ClearHistoryRef(r HistoryRef) error {
	t := e.targetOf(r)
	return e.mutateTarget(t, func(h *historyStore) error { return h.clear(t.key) })
}

func (e *Engine) mutateTarget(t histTarget, f func(*historyStore) error) error {
	if e.o.HistoryDir == "" {
		return nil
	}
	h := e.histStore()
	if err := h.mergeLegacy(t.key, t.legacy); err != nil {
		return err
	}
	return f(h)
}

// mergeLegacy folds the "h-host:port" history of a world into its "w-<id>" history, once. The
// world was a quick connect when those commands were typed, and became a saved world (or a relay
// world matched to one) afterwards: its history follows it. Nothing is deleted: the old file stays
// as it is, and a copy of the target's file made before the first merge is kept beside it as
// <file>.premerge. merged.json remembers what was merged, so a later delete or clear is not undone.
func (h *historyStore) mergeLegacy(key, legacy string) error {
	if legacy == "" || legacy == key {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	pair := key + "<-" + legacy
	if h.mergeChecked[pair] {
		return nil
	}
	marker := filepath.Join(h.dir, "merged.json")
	done := map[string][]string{}
	if b, err := os.ReadFile(marker); err == nil {
		_ = json.Unmarshal(b, &done)
	}
	for _, k := range done[key] {
		if k == legacy {
			h.markChecked(pair)
			return nil
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, historyFile(legacy))); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			h.markChecked(pair)
			return nil
		}
		return fmt.Errorf("history: %w", err)
	}
	old, err := h.get(legacy)
	if err != nil {
		return err
	}
	l, err := h.get(key)
	if err != nil {
		return err
	}
	if len(old.entries) > 0 {
		if _, serr := os.Stat(l.path); serr == nil {
			bak := l.path + ".premerge"
			if _, berr := os.Stat(bak); errors.Is(berr, os.ErrNotExist) {
				b, rerr := os.ReadFile(l.path)
				if rerr != nil {
					return fmt.Errorf("history: %w", rerr)
				}
				if werr := atomicWriteFile(bak, b); werr != nil {
					return werr
				}
			}
		}
		all := append(append([]HistoryEntry(nil), old.entries...), l.entries...)
		sort.SliceStable(all, func(i, j int) bool { return all[i].TS < all[j].TS })
		type seen struct {
			ts   int64
			text string
		}
		got := map[seen]bool{}
		merged := make([]HistoryEntry, 0, len(all))
		for _, e := range all {
			k := seen{e.TS, e.Text}
			if got[k] {
				continue
			}
			got[k] = true
			e.ID = uint64(len(merged))
			merged = append(merged, e)
		}
		if m := h.max(); len(merged) > m {
			merged = merged[len(merged)-m:]
		}
		prev, prevNext := l.entries, l.nextID
		l.entries, l.nextID = merged, uint64(len(merged))
		if err := l.rewrite(); err != nil {
			l.entries, l.nextID = prev, prevNext
			return err
		}
	}
	done[key] = append(done[key], legacy)
	b, _ := json.Marshal(done)
	if err := atomicWriteFile(marker, b); err != nil {
		return err
	}
	h.markChecked(pair)
	return nil
}

func (h *historyStore) markChecked(pair string) {
	if h.mergeChecked == nil {
		h.mergeChecked = map[string]bool{}
	}
	h.mergeChecked[pair] = true
}

// secretPatterns recognise input lines that carry a password (squatClientDaemon's secret.go).
// Group 1 is the harmless prefix; group 2 the secret.
//
//	connect <name> <password>     (also co/con/conn/create/cr..., name may be "quoted")
//	@password <old>=<new>, @newpassword <player>=<password>
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(\s*(?:co|con|conn|conne|connec|connect|cr|cre|crea|creat|create)\s+(?:"[^"]*"|\S+)\s+)(\S.*)$`),
	regexp.MustCompile(`(?i)^(\s*@(?:pass|password|newpass|newpassword)\s+)(\S.*)$`),
}

// MaskSecret reports whether text (possibly several lines) has a password line, and returns it
// with the secret parts replaced by "********".
func MaskSecret(text string) (masked string, secret bool) {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		for _, re := range secretPatterns {
			if m := re.FindStringSubmatch(strings.TrimRight(l, "\r")); m != nil {
				lines[i] = m[1] + "********"
				secret = true
				break
			}
		}
	}
	if !secret {
		return text, false
	}
	return strings.Join(lines, "\n"), true
}

// windowsReserved reports names Windows refuses as file names, with or without an extension
// ("con", "nul", "com1"...). They get a hash suffix like any other awkward name.
func windowsReserved(name string) bool {
	base := strings.ToLower(name)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch base {
	case "con", "prn", "aux", "nul":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '1' && base[3] <= '9' {
		return true
	}
	return false
}
