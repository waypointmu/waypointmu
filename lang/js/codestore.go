// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

// CodeStore is a persistent store of compiled module code, engine neutral. The go-quickjs engine
// keeps a process-wide store (quickjs.SetCodeStore) that its module loader asks after its in-memory
// cache and before parsing and compiling, and writes after a compile, so a package that was loaded
// once is loaded without compiling in the next process. Keys are opaque, file-name safe strings
// (hex); Get and Put may be called from several goroutines, and Put may be dropped (best effort).
//
// The engine checks every entry it gets back (format, engine fingerprint, source hash, checksum)
// and compiles again when it is stale or damaged, which then overwrites it. It does not
// authenticate entries: the stored code is run as it is. A store must therefore be a place only the
// host process can write.
//
// Only modules are stored (a package's entry and the modules it imports); scripts, the prelude
// and eval code are compiled every time.
//
// The store is process-wide because the engine's is: installing one in Options.CodeStore (or the
// directory store derived from Options.Cache.Root) replaces the one an earlier Runtimes installed,
// except that installing a directory store for a folder that is already installed keeps the
// installed one. A process that makes several Runtimes with different stores gets the last.
type CodeStore interface {
	Get(key string) ([]byte, bool)
	Put(key string, data []byte)
}

// codeStoreEngine is implemented by engines that can use a CodeStore (go-quickjs).
type codeStoreEngine interface {
	setCodeStore(CodeStore)
}

const (
	// CodeStoreDir is the sub-folder of the cache root a DirCodeStore uses.
	CodeStoreDir = "jscode"
	codeExt      = ".qjc"
	// DefaultCodeStoreBytes is a DirCodeStore's size cap when none is given.
	DefaultCodeStoreBytes int64 = 64 << 20
	// codePruneEvery is the number of Puts between two prunes.
	codePruneEvery = 32
	// codeTouchAfter: a hit refreshes the file's mtime (its use time for pruning) when it is older.
	codeTouchAfter = time.Hour
	codeTmpPrefix  = ".tmp-"
)

// DirCodeStore keeps compiled modules as files <root>/jscode/<key>.qjc. A file is written to a
// temporary file in the same folder and renamed over its name, so a reader sees a whole file or
// none and two processes never see a torn one. The folder is made 0700 and the files 0600. Its
// total size is capped: the least recently used files (by mtime, which a hit refreshes) are removed
// at startup and every 32 puts. Unreadable files are ignored (a miss).
//
// Trust: the folder must be writable only by the host process (the engine trusts what it loads once
// the checksum matches). Several processes may share a folder: writes are atomic, and the worst a
// race does is a duplicate compile or a pruned file that is compiled again.
type DirCodeStore struct {
	dir string
	max int64

	mu    sync.Mutex // serializes prunes
	puts  atomic.Int64
	Hits  atomic.Int64 // statistics, for tests and diagnostics
	Miss  atomic.Int64
	Wrote atomic.Int64
}

// NewDirCodeStore returns the store for <root>/jscode, capped at maxBytes (0 = 64 MiB), and prunes
// it in the background. root is the cache root a client already has (Cache.Root).
func NewDirCodeStore(root string, maxBytes int64) *DirCodeStore {
	s := newDirCodeStore(root, maxBytes)
	go s.Prune()
	return s
}

func newDirCodeStore(root string, maxBytes int64) *DirCodeStore {
	if maxBytes <= 0 {
		maxBytes = DefaultCodeStoreBytes
	}
	return &DirCodeStore{dir: filepath.Join(root, CodeStoreDir), max: maxBytes}
}

// Dir is the folder the files are in.
func (s *DirCodeStore) Dir() string { return s.dir }

func safeKey(k string) bool {
	if k == "" || len(k) > 128 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *DirCodeStore) path(key string) string { return filepath.Join(s.dir, key+codeExt) }

// Get returns the file for key. Nothing is verified here: the engine checks what it gets.
func (s *DirCodeStore) Get(key string) ([]byte, bool) {
	if !safeKey(key) {
		return nil, false
	}
	p := s.path(key)
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		s.Miss.Add(1)
		return nil, false
	}
	s.Hits.Add(1)
	if st, err := os.Stat(p); err == nil && nowReal().Sub(st.ModTime()) > codeTouchAfter {
		now := nowReal()
		_ = os.Chtimes(p, now, now)
	}
	return b, true
}

// Put writes the file for key atomically. Errors are dropped: the store is only a cache.
func (s *DirCodeStore) Put(key string, data []byte) {
	if !safeKey(key) || int64(len(data)) > s.max {
		return
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(s.dir, codeTmpPrefix+"*")
	if err != nil {
		return
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Chmod(name, 0o600) != nil || os.Rename(name, s.path(key)) != nil {
		os.Remove(name)
		return
	}
	s.Wrote.Add(1)
	if s.puts.Add(1)%codePruneEvery == 0 {
		s.Prune()
	}
}

// Prune removes stale temporary files and then the least recently used files until the total is
// within the cap. It returns the number of files removed.
func (s *DirCodeStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return 0
	}
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	removed := 0
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(s.dir, e.Name())
		if strings.HasPrefix(e.Name(), codeTmpPrefix) {
			if nowReal().Sub(info.ModTime()) > time.Hour && os.Remove(p) == nil { // a crashed writer's
				removed++
			}
			continue
		}
		if !strings.HasSuffix(e.Name(), codeExt) {
			continue
		}
		files = append(files, file{p, info.Size(), info.ModTime()})
		total += info.Size()
	}
	if total <= s.max {
		return removed
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= s.max {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
			removed++
		}
	}
	return removed
}

// nowReal reads the wall clock for file times (the files' own mtimes are real time, whatever clock the loop has).
func nowReal() time.Time { return core.RealClock{}.Now() }

var installedCodeStores struct {
	sync.Mutex
	dirs map[string]*DirCodeStore
}

// sharedDirCodeStore is the DirCodeStore for root, the same one for the same folder, so repeated
// installs (several Runtimes in one process) share its counters and prune schedule.
func sharedDirCodeStore(root string) *DirCodeStore {
	installedCodeStores.Lock()
	defer installedCodeStores.Unlock()
	if s := installedCodeStores.dirs[root]; s != nil {
		return s
	}
	if installedCodeStores.dirs == nil {
		installedCodeStores.dirs = map[string]*DirCodeStore{}
	}
	s := NewDirCodeStore(root, 0)
	installedCodeStores.dirs[root] = s
	return s
}

// installCodeStore gives the engine the store this Options asks for: Options.CodeStore, or else a
// DirCodeStore in the bytecode cache's root for an engine that has no bytecode of its own (an
// engine whose Compile output the Cache keeps does not need it).
func (rs *Runtimes) installCodeStore() {
	ce, ok := rs.eng.(codeStoreEngine)
	if !ok {
		return
	}
	cs := rs.o.CodeStore
	if cs == nil && rs.o.Cache != nil && rs.o.Cache.Root != "" && !rs.eng.bytecode() {
		cs = sharedDirCodeStore(rs.o.Cache.Root)
	}
	if cs != nil {
		ce.setCodeStore(cs)
	}
}
