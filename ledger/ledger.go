// SPDX-License-Identifier: GPL-3.0-or-later

// Package ledger is the state ledger both WaypointMU clients share: <data folder>/state.json
// (~/.wpmu/state.json; %APPDATA%\WaypointMU\state.json on Windows; $WPMU_HOME/state.json). It
// remembers decisions across sessions: each library's decision and update preference (section
// "shared"), and what one front end remembers (sections "tui" and "gui"). docs/design/08,
// "Startup: TF is the boot layer".
//
// Both clients may run at once. Every write takes a lock file (state.json.lock, created
// exclusively: portable to Windows), re-reads the file, changes only its own key and writes a
// temporary file renamed over state.json. A missing or corrupt file reads as empty, which every
// caller treats as "ask"; it never fails a start.
package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FileName is the ledger's name in the data folder.
const FileName = "state.json"

// Version is the schema version written.
const Version = 1

// Sections.
const (
	Shared = "shared"
	TUI    = "tui"
	GUI    = "gui"
)

// VarPrefix starts every TF variable the ledger is read into.
const VarPrefix = "wpstate_"

// Lock timing (variables for tests).
var (
	LockWait  = 2 * time.Second
	LockStale = 10 * time.Second
)

// Ledger is one data folder's state.json. Safe for concurrent use.
type Ledger struct {
	path string

	mu   sync.Mutex
	root map[string]any // the file as last read
	mod  time.Time
	size int64
	bad  bool // the file could not be parsed
}

// Open reads <dir>/state.json. A missing or corrupt file gives an empty ledger.
func Open(dir string) *Ledger {
	l := &Ledger{path: filepath.Join(dir, FileName)}
	l.mu.Lock()
	l.load()
	l.mu.Unlock()
	return l
}

// Path is the file's path.
func (l *Ledger) Path() string { return l.path }

// Exists reports whether the file was there when last read, holding more than the record of what
// ran (lastrun.go): that alone is no decision.
func (l *Ledger) Exists() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.mod.IsZero() {
		return false
	}
	record := false
	for k, v := range l.root {
		if k == "version" {
			continue
		}
		m, ok := v.(map[string]any)
		if _, has := m[lastRunField]; !ok || !has || len(m) != 1 {
			return true
		}
		record = true
	}
	return !record
}

// Corrupt reports whether the file could not be parsed when last read.
func (l *Ledger) Corrupt() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bad
}

// load reads the file (l.mu held).
func (l *Ledger) load() {
	l.root, l.bad = map[string]any{}, false
	st, err := os.Stat(l.path)
	if err != nil {
		l.mod, l.size = time.Time{}, 0
		return
	}
	l.mod, l.size = st.ModTime(), st.Size()
	b, err := os.ReadFile(l.path)
	if err != nil {
		return
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		l.bad = true
		return
	}
	l.root = m
}

// Changed reports, by modification time and size, whether the file changed since it was last
// read, and reads it again if so.
func (l *Ledger) Changed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, err := os.Stat(l.path)
	var mod time.Time
	var size int64
	if err == nil {
		mod, size = st.ModTime(), st.Size()
	}
	if mod.Equal(l.mod) && size == l.size {
		return false
	}
	l.load()
	return true
}

// Get returns the value at path in a section (nil, false when absent).
func (l *Ledger) Get(section string, path ...string) (any, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return lookup(l.root, append([]string{section}, path...))
}

// String returns the value at path as a string ("" when absent; numbers in decimal).
func (l *Ledger) String(section string, path ...string) string {
	v, ok := l.Get(section, path...)
	if !ok {
		return ""
	}
	return scalar(v)
}

// Int returns the value at path as an integer (0 when absent or not a number).
func (l *Ledger) Int(section string, path ...string) int64 {
	n, _ := strconv.ParseInt(l.String(section, path...), 10, 64)
	return n
}

// Section returns a deep copy of a section.
func (l *Ledger) Section(section string) map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	m, _ := l.root[section].(map[string]any)
	return clone(m)
}

// Set records v at path in a section, under the lock. A nil v removes the key.
func (l *Ledger) Set(section string, path []string, v any) error {
	if len(path) == 0 {
		return errors.New("ledger: empty path")
	}
	return l.Update(func(root map[string]any) {
		p := append([]string{section}, path...)
		if v == nil {
			remove(root, p)
		} else {
			put(root, p, v)
		}
	})
}

// Update runs fn on the freshly read file under the lock and writes the result atomically.
func (l *Ledger) Update(fn func(root map[string]any)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	unlock, err := l.lock()
	if err != nil {
		return err
	}
	defer unlock()
	l.load()
	if l.bad { // keep the unreadable file for a person to look at; start a new one
		_ = os.Rename(l.path, l.path+".bad")
		l.root, l.bad = map[string]any{}, false
	}
	fn(l.root)
	l.root["version"] = Version
	b, err := json.MarshalIndent(l.root, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", l.path, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, l.path); err != nil {
		os.Remove(tmp)
		return err
	}
	if st, err := os.Stat(l.path); err == nil {
		l.mod, l.size = st.ModTime(), st.Size()
	}
	return nil
}

// lock takes state.json.lock, waiting up to LockWait; a lock older than LockStale is removed.
func (l *Ledger) lock() (func(), error) { return LockFile(l.path) }

// LockFile takes path+".lock" the way the ledger does (other files written by both clients, such
// as panel-layouts/<world>.json, use it): it waits up to LockWait and removes a lock older than
// LockStale. Call the returned function to release it.
func LockFile(path string) (func(), error) {
	lp := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lp), 0o755); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(LockWait)
	for {
		f, err := os.OpenFile(lp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			return func() { os.Remove(lp) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if st, serr := os.Stat(lp); serr == nil && time.Since(st.ModTime()) > LockStale {
			os.Remove(lp)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("ledger: %s is locked by another program", lp)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ---- TF variables ----

// VarKey turns one path segment into a variable-name part: lowercased, every character outside
// a-z and 0-9 becomes "_".
func VarKey(s string) string {
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			b[i] = '_'
		}
	}
	return string(b)
}

// Var is one TF variable the ledger is read into.
type Var struct {
	Name, Value, Section string
	Path                 []string
}

// Vars flattens the shared section, then front's (which wins on a clash), into TF variables:
// wpstate_<path>, the path's keys passed through VarKey and joined by "_". Sorted by name.
func (l *Ledger) Vars(front string) []Var {
	l.mu.Lock()
	defer l.mu.Unlock()
	byName := map[string]Var{}
	for _, sec := range []string{Shared, front} {
		m, _ := l.root[sec].(map[string]any)
		flatten(m, nil, func(path []string, v string) {
			parts := make([]string, len(path))
			for i, p := range path {
				parts[i] = VarKey(p)
			}
			n := VarPrefix + strings.Join(parts, "_")
			byName[n] = Var{Name: n, Value: v, Section: sec, Path: append([]string(nil), path...)}
		})
	}
	out := make([]Var, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func flatten(m map[string]any, path []string, emit func([]string, string)) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p := append(append([]string(nil), path...), k)
		switch v := m[k].(type) {
		case map[string]any:
			flatten(v, p, emit)
		case []any:
			parts := make([]string, 0, len(v))
			for _, e := range v {
				parts = append(parts, scalar(e))
			}
			emit(p, strings.Join(parts, " "))
		default:
			emit(p, scalar(v))
		}
	}
}

// ---- libraries ----

// Library decisions.
const (
	Installed = "installed"
	Declined  = "declined"
	Ask       = "ask"
)

// Update preferences.
const (
	UpdateAsk = "ask"
	UpdateOn  = "on"
	UpdateOff = "off"
)

// Lib is what the ledger remembers about one library (shared.lib.<id>).
type Lib struct {
	Decision      string `json:"decision,omitempty"`      // installed | declined | ask ("" = ask)
	DeclinedRange string `json:"declinedRange,omitempty"` // a no to an installed version outside this range only
	AutoUpdate    string `json:"autoUpdate,omitempty"`    // ask | on | off ("" = the default)
	LastCheck     int64  `json:"lastCheck,omitempty"`     // Unix seconds
	LastOffered   int64  `json:"lastOffered,omitempty"`
	Latest        string `json:"latest,omitempty"` // newest release in range at the last check
	Skip          string `json:"skip,omitempty"`   // a version the person said no to updating to
}

// Lib reads shared.lib.<id>.
func (l *Ledger) Lib(id string) Lib {
	v, _ := l.Get(Shared, "lib", id)
	var out Lib
	if m, ok := v.(map[string]any); ok {
		b, _ := json.Marshal(m)
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// SetLib changes shared.lib.<id> under the lock: fn sees the current record.
func (l *Ledger) SetLib(id string, fn func(*Lib)) error {
	return l.Update(func(root map[string]any) {
		var cur Lib
		if v, ok := lookup(root, []string{Shared, "lib", id}); ok {
			b, _ := json.Marshal(v)
			_ = json.Unmarshal(b, &cur)
		}
		fn(&cur)
		b, _ := json.Marshal(cur)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		// keep fields a newer client wrote that this one does not know
		if old, ok := lookup(root, []string{Shared, "lib", id}); ok {
			if om, ok := old.(map[string]any); ok {
				for k, v := range om {
					if _, known := m[k]; !known && !knownLibField(k) {
						m[k] = v
					}
				}
			}
		}
		put(root, []string{Shared, "lib", id}, m)
	})
}

func knownLibField(k string) bool {
	switch k {
	case "decision", "declinedRange", "autoUpdate", "lastCheck", "lastOffered", "latest", "skip":
		return true
	}
	return false
}

// DefaultAutoUpdate is shared.libDefaults.autoUpdate ("ask" when unset).
func (l *Ledger) DefaultAutoUpdate() string {
	if v := l.String(Shared, "libDefaults", "autoUpdate"); v != "" {
		return v
	}
	return UpdateAsk
}

// ---- helpers ----

func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "1"
		}
		return "0"
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Value turns text into what is stored: an integer when it is one, else the string.
func Value(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && strconv.FormatInt(n, 10) == s {
		return n
	}
	return s
}

func lookup(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[p]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func put(m map[string]any, path []string, v any) {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[path[len(path)-1]] = v
}

func remove(m map[string]any, path []string) {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			return
		}
		m = next
	}
	delete(m, path[len(path)-1])
}

func clone(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	b, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}
