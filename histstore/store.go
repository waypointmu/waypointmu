// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Defaults.
const (
	DefaultMaxLines      = 20000     // lines kept per world (bufstore's DefaultMaxLines)
	DefaultMaxBytes      = 100 << 20 // bytes kept per world on disk
	DefaultMaxTotalBytes = 100 << 20 // bytes kept in the whole history folder
	DefaultMaxAge        = 30 * 24 * time.Hour
	DefaultMaxInputs     = 1000
	DefaultFlushEvery    = 250 * time.Millisecond
	DefaultBatchMax      = 512
	DefaultSegmentBytes  = 1 << 20
	DefaultRingLines     = 5000
	DefaultIdleAfter     = 10 * time.Minute
	DefaultMaxPending    = 100000
	DefaultLimit         = 1000 // lines a Range returns when Query.Limit is 0
)

// Limits bound one world's history. A zero field keeps the value it had (SetLimits) or means the
// default (Options.Limits).
type Limits struct {
	MaxLines int           // lines kept: the newest MaxLines are visible exactly; the disk copy rounds to segments
	MaxBytes int64         // bytes on disk for this world
	MaxAge   time.Duration // lines older than this are dropped, a whole segment at a time
}

// Options bound and pace a Store. Zero values mean the defaults.
type Options struct {
	Limits        Limits        // defaults for every world without its own SetLimits
	MaxTotalBytes int64         // bytes on disk in all worlds; the biggest world loses its oldest segment first
	MaxInputs     int           // input history lines kept per world
	FlushEvery    time.Duration // group commit interval: queued lines are written and fsynced at least this often
	BatchMax      int           // ... or as soon as this many records are queued
	SegmentBytes  int           // a segment is sealed (compressed) at about this size
	RingLines     int           // lines kept in memory per world (at most Limits.MaxLines)
	IdleAfter     time.Duration // a world untouched this long gives up its in-memory ring
	MaxPending    int           // queued, unwritten lines per world before the oldest are dropped (a stuck disk)
	Now           func() time.Time
}

func (o *Options) fill() {
	if o.Limits.MaxLines <= 0 {
		o.Limits.MaxLines = DefaultMaxLines
	}
	if o.Limits.MaxBytes <= 0 {
		o.Limits.MaxBytes = DefaultMaxBytes
	}
	if o.Limits.MaxAge <= 0 {
		o.Limits.MaxAge = DefaultMaxAge
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if o.MaxInputs <= 0 {
		o.MaxInputs = DefaultMaxInputs
	}
	if o.FlushEvery <= 0 {
		o.FlushEvery = DefaultFlushEvery
	}
	if o.BatchMax <= 0 {
		o.BatchMax = DefaultBatchMax
	}
	if o.SegmentBytes <= 0 {
		o.SegmentBytes = DefaultSegmentBytes
	}
	if o.RingLines <= 0 {
		o.RingLines = DefaultRingLines
	}
	if o.IdleAfter <= 0 {
		o.IdleAfter = DefaultIdleAfter
	}
	if o.MaxPending <= 0 {
		o.MaxPending = DefaultMaxPending
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// Query selects lines of one world. Before and After are line numbers (exclusive; 0 means no
// bound). Limit caps the count (DefaultLimit when 0). Newest says which end to keep when more
// lines match than Limit: the newest (a Tail, a page backwards) or, when false, the oldest (a page
// forwards). The result is always oldest first.
type Query struct {
	Before, After uint64
	Limit         int
	Newest        bool
}

// Store is the history folder: one directory per world. See the package comment.
type Store struct {
	o   Options
	fs  FS
	enc *zstd.Encoder
	dec *zstd.Decoder

	lock io.Closer

	wmu     sync.RWMutex
	worlds  map[string]*world
	frozen  *FormatError // the whole folder is a newer format
	limMu   sync.Mutex
	defs    Limits
	closed  atomic.Bool
	sealed  atomic.Bool
	dropped atomic.Uint64

	errMu sync.Mutex
	err   error

	wake chan struct{}
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// OpenFS opens (creating) the history folder on fsys: it takes the single-writer lock, reads the
// format marker, indexes every world's segments from their headers (truncating a torn end of each
// tail) and starts the group-commit writer. ErrInUse when another Store holds the folder.
func OpenFS(fsys FS, o Options) (*Store, error) {
	o.fill()
	if err := fsys.MkdirAll("."); err != nil {
		return nil, err
	}
	lk, err := fsys.Lock("LOCK")
	if err != nil {
		return nil, err
	}
	s := &Store{o: o, fs: fsys, lock: lk, worlds: map[string]*world{}, defs: o.Limits,
		wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	fail := func(err error) (*Store, error) { lk.Close(); return nil, err }
	if b, err := fsys.ReadFile("FORMAT"); err == nil {
		var v int
		if f := strings.Fields(string(b)); len(f) == 2 && f[0] == "wphs" {
			v, _ = strconv.Atoi(f[1])
		}
		if v > FormatVersion {
			s.frozen = &FormatError{Found: v, Known: FormatVersion}
		}
	} else if err := fsys.WriteFileAtomic("FORMAT", []byte(fmt.Sprintf("wphs %d\n", FormatVersion))); err != nil {
		return fail(err)
	}
	s.enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	s.dec, _ = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(256<<20))
	ents, err := fsys.ReadDir(".")
	if err != nil {
		return fail(err)
	}
	for _, e := range ents {
		if !e.IsDir || !ValidKey(e.Name) {
			continue
		}
		w := newWorld(s, e.Name)
		if s.frozen != nil {
			f := *s.frozen
			f.World = e.Name
			w.newer = &f
		} else {
			w.load()
		}
		s.worlds[e.Name] = w
	}
	go s.writer()
	return s, nil
}

func (s *Store) defaultLimits() Limits {
	s.limMu.Lock()
	defer s.limMu.Unlock()
	return s.defs
}

func (s *Store) wakeWriter() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Store) setErr(err error) {
	s.errMu.Lock()
	s.err = err
	s.errMu.Unlock()
}

// Err is the last write error (nil once a write succeeds again).
func (s *Store) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *Store) lookup(k string) *world {
	s.wmu.RLock()
	defer s.wmu.RUnlock()
	return s.worlds[k]
}

// get returns the world for k, creating an empty one when create is set; nil for a bad key.
func (s *Store) get(k string, create bool) *world {
	if !ValidKey(k) {
		return nil
	}
	if w := s.lookup(k); w != nil || !create {
		return w
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if w := s.worlds[k]; w != nil {
		return w
	}
	w := newWorld(s, k)
	if s.frozen != nil {
		f := *s.frozen
		f.World = k
		w.newer = &f
	}
	s.worlds[k] = w
	return w
}

// Append numbers r and queues it for its world (r.World, a valid world id); it returns the number
// it was given, or 0 when r is private, the id is invalid, the world is a newer format (see Err)
// or the store is closed. It never touches the disk.
func (s *Store) Append(r Record) uint64 {
	if r.Private || s.closed.Load() {
		return 0
	}
	if !ValidKey(r.World) {
		s.setErr(ErrBadKey)
		return 0
	}
	if r.Time.IsZero() {
		r.Time = s.o.Now()
	}
	for {
		w := s.get(r.World, true)
		if n := w.append(r); n >= 0 {
			return uint64(n)
		}
	}
}

// Range returns the lines of world matching q, oldest first. A world the store does not know is
// empty. A *GapError may accompany valid records (a damaged segment inside the range); a
// *FormatError (ErrNewerFormat) means the world is skipped. The returned records share their span
// slices with the store: do not modify them.
func (s *Store) Range(world string, q Query) ([]Record, error) {
	if s.closed.Load() {
		return nil, ErrClosed
	}
	if !ValidKey(world) {
		return nil, ErrBadKey
	}
	w := s.lookup(world)
	if w == nil {
		if s.frozen != nil {
			f := *s.frozen
			f.World = world
			return nil, &f
		}
		return nil, nil
	}
	return w.rangeQ(q)
}

// Tail is the newest n lines.
func (s *Store) Tail(world string, n int) ([]Record, error) {
	return s.Range(world, Query{Limit: n, Newest: true})
}

// Before is the newest n lines numbered below seq.
func (s *Store) Before(world string, seq uint64, n int) ([]Record, error) {
	return s.Range(world, Query{Before: seq, Limit: n, Newest: true})
}

// After is the oldest n lines numbered above seq.
func (s *Store) After(world string, seq uint64, n int) ([]Record, error) {
	return s.Range(world, Query{After: seq, Limit: n})
}

// LastSeq is the newest number given in world (0 for none; numbers survive Clear).
func (s *Store) LastSeq(world string) uint64 {
	w := s.lookup(world)
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.next - 1
}

// AddInput queues a line the player entered in world. A secret one (typed with the game's echo
// off) is dropped.
func (s *Store) AddInput(world, text string, secret bool) {
	if secret || text == "" || s.closed.Load() {
		return
	}
	for {
		w := s.get(world, true)
		if w == nil {
			return
		}
		w.mu.Lock()
		if w.dead {
			w.mu.Unlock()
			continue
		}
		if w.newer == nil {
			w.inNum++
			e := inputEntry{n: w.inNum, t: s.o.Now().UnixMicro(), text: text}
			w.inputs = append(w.inputs, e)
			if over := len(w.inputs) - s.o.MaxInputs; over > 0 {
				w.inputs = slices.Clone(w.inputs[over:])
			}
			w.pendInputs = append(w.pendInputs, e)
		}
		w.mu.Unlock()
		return
	}
}

// Inputs is the newest n input lines of world, oldest first.
func (s *Store) Inputs(world string, n int) ([]string, error) {
	if s.closed.Load() {
		return nil, ErrClosed
	}
	w := s.lookup(world)
	if w == nil {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.newer != nil {
		return nil, w.newer
	}
	in := w.inputs
	if n > 0 && len(in) > n {
		in = in[len(in)-n:]
	}
	out := make([]string, len(in))
	for i, e := range in {
		out[i] = e.text
	}
	return out, nil
}

// SetMark names a position in world's history (conventions: "unread:<head>" is the first line a
// head has not seen, "bookmark:<name>" a bookmark).
func (s *Store) SetMark(world, name string, seq uint64) {
	if name == "" || s.closed.Load() {
		return
	}
	for {
		w := s.get(world, true)
		if w == nil {
			return
		}
		w.mu.Lock()
		if w.dead {
			w.mu.Unlock()
			continue
		}
		if w.newer == nil {
			w.marks[name] = seq
			w.marksDirty = true
		}
		w.mu.Unlock()
		return
	}
}

// DeleteMark removes a mark.
func (s *Store) DeleteMark(world, name string) {
	w := s.lookup(world)
	if w == nil || s.closed.Load() {
		return
	}
	w.mu.Lock()
	if _, ok := w.marks[name]; ok && w.newer == nil {
		delete(w.marks, name)
		w.marksDirty = true
	}
	w.mu.Unlock()
}

// Marks is a copy of world's marks.
func (s *Store) Marks(world string) (map[string]uint64, error) {
	if s.closed.Load() {
		return nil, ErrClosed
	}
	w := s.lookup(world)
	out := map[string]uint64{}
	if w == nil {
		return out, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.newer != nil {
		return out, w.newer
	}
	for k, v := range w.marks {
		out[k] = v
	}
	return out, nil
}

// SetLimits sets one world's bounds (a field <= 0 keeps its current value); world "" sets the
// defaults for every world without limits of its own. The newest MaxLines lines are visible
// exactly, at once; the files shrink by whole segments, so the disk may keep up to one segment
// (about 1 MiB) more than MaxLines, and MaxAge likewise acts on whole segments.
func (s *Store) SetLimits(world string, maxLines int, maxBytes int64, maxAge time.Duration) {
	l := Limits{MaxLines: maxLines, MaxBytes: maxBytes, MaxAge: maxAge}
	if world == "" {
		s.limMu.Lock()
		if l.MaxLines > 0 {
			s.defs.MaxLines = l.MaxLines
		}
		if l.MaxBytes > 0 {
			s.defs.MaxBytes = l.MaxBytes
		}
		if l.MaxAge > 0 {
			s.defs.MaxAge = l.MaxAge
		}
		s.limMu.Unlock()
		for _, w := range s.snapshot() {
			if !w.hasLimSafe() {
				w.setLimits(Limits{})
				w.mu.Lock()
				w.hasLim = false
				w.mu.Unlock()
			}
		}
		return
	}
	if w := s.get(world, true); w != nil {
		w.setLimits(l)
	}
}

func (w *world) hasLimSafe() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hasLim
}

func (s *Store) snapshot() []*world {
	s.wmu.RLock()
	defer s.wmu.RUnlock()
	out := make([]*world, 0, len(s.worlds))
	for _, w := range s.worlds {
		out = append(out, w)
	}
	return out
}

// Clear forgets world's lines, input history and marks: the files are deleted (the bytes are gone,
// not hidden), and numbering continues where it was so a number is never reused. ErrNewerFormat
// worlds are refused.
func (s *Store) Clear(world string) error {
	if s.closed.Load() {
		return ErrClosed
	}
	if !ValidKey(world) {
		return ErrBadKey
	}
	w := s.lookup(world)
	if w == nil {
		if s.frozen != nil {
			return s.frozen
		}
		return nil
	}
	return w.clear()
}

// Purge removes world entirely: its directory and everything in it, numbering included (a world
// reopened under the same id starts at line 1). It is what closing a world does to its history.
// ErrNewerFormat worlds are refused.
func (s *Store) Purge(world string) error {
	if s.closed.Load() {
		return ErrClosed
	}
	if !ValidKey(world) {
		return ErrBadKey
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	w := s.worlds[world]
	if w == nil {
		if s.frozen != nil {
			return s.frozen
		}
		return s.fs.RemoveAll(world)
	}
	if w.newer != nil {
		return w.newer
	}
	delete(s.worlds, world)
	return w.purge()
}

// Flush writes every queued line, input and mark and forces them to disk before it returns.
func (s *Store) Flush() error {
	if s.closed.Load() {
		return ErrClosed
	}
	return s.flushAll()
}

func (s *Store) flushAll() error {
	var first error
	for _, w := range s.snapshot() {
		w.io.Lock()
		err := w.writeLocked(true)
		w.io.Unlock()
		if err != nil && first == nil {
			first = err
		}
	}
	s.setErr(first)
	return first
}

// writer is the group-commit goroutine: every FlushEvery, or as soon as BatchMax records are
// queued, it writes and fsyncs what the worlds hold; about once a minute it applies age limits and
// lets idle worlds drop their rings.
func (s *Store) writer() {
	defer close(s.done)
	t := time.NewTicker(s.o.FlushEvery)
	defer t.Stop()
	lastMaint := s.o.Now()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
		case <-s.wake:
		}
		s.flushDirty()
		if s.sealed.Swap(false) {
			s.enforceTotal()
		}
		if now := s.o.Now(); now.Sub(lastMaint) >= time.Minute {
			lastMaint = now
			s.maintain(now)
		}
	}
}

func (s *Store) flushDirty() {
	var first error
	ran := false
	for _, w := range s.snapshot() {
		w.mu.Lock()
		work := len(w.pending) > 0 || len(w.pendInputs) > 0 || w.marksDirty
		w.mu.Unlock()
		if !work {
			w.io.Lock()
			work = w.needSync || w.inDirty
			w.io.Unlock()
		}
		if !work {
			continue
		}
		ran = true
		w.io.Lock()
		if err := w.writeLocked(true); err != nil && first == nil {
			first = err
		}
		w.io.Unlock()
	}
	if ran {
		s.setErr(first)
	}
}

func (s *Store) maintain(now time.Time) {
	for _, w := range s.snapshot() {
		w.io.Lock()
		w.enforceLocked()
		w.io.Unlock()
		w.mu.Lock()
		if len(w.pending) == 0 && now.Sub(w.lastUse) > s.o.IdleAfter {
			w.ring = nil
		}
		w.mu.Unlock()
	}
	s.enforceTotal()
}

// enforceTotal trims the biggest worlds until the folder fits MaxTotalBytes.
func (s *Store) enforceTotal() {
	for i := 0; i < 100000; i++ {
		ws := s.snapshot()
		var total int64
		var big *world
		var bigBytes int64
		for _, w := range ws {
			b := w.bytes.Load()
			total += b
			if w.nsegs.Load() > 1 && b > bigBytes {
				big, bigBytes = w, b
			}
		}
		if total <= s.o.MaxTotalBytes || big == nil {
			return
		}
		if big.dropOldest() == 0 {
			return
		}
	}
}

// WorldStat describes one world's history.
type WorldStat struct {
	World     string
	Lines     int   // visible lines (at most the world's MaxLines)
	DiskLines int   // lines in the files (up to one segment more)
	Bytes     int64 // bytes on disk (segments)
	Segments  int
	Inputs    int
	First     time.Time // when the oldest kept segment began (a lower bound for its first line)
	Last      time.Time // the newest line's time
	Gaps      []Gap     // unreadable ranges found this session
	Damaged   int       // segment files set aside as .bad
	Newer     *FormatError
}

// Status is the store's state.
type Status struct {
	Worlds     []WorldStat // sorted by id; worlds with no lines, input or marks are left out
	TotalBytes int64
	Dropped    uint64 // lines dropped unwritten (a disk that stayed unwritable)
	Err        error  // the last write error
}

// Status reports every world.
func (s *Store) Status() Status {
	st := Status{Dropped: s.dropped.Load(), Err: s.Err()}
	for _, w := range s.snapshot() {
		w.io.Lock()
		w.mu.Lock()
		ws := WorldStat{World: w.id, Inputs: len(w.inputs), Newer: w.newer, Bytes: w.bytes.Load(), Segments: len(w.segs),
			Gaps: slices.Clone(w.gaps), Damaged: w.bad}
		for _, g := range w.segs {
			ws.DiskLines += g.lines
		}
		ws.DiskLines += len(w.pending)
		ws.Lines = min(ws.DiskLines, w.limits().MaxLines)
		if len(w.segs) > 0 {
			ws.First = time.UnixMicro(w.segs[0].baseT)
			if t := w.segs[len(w.segs)-1].lastT; t != 0 {
				ws.Last = time.UnixMicro(t)
			}
		}
		if n := len(w.pending); n > 0 {
			ws.Last = w.pending[n-1].Time
			if ws.First.IsZero() {
				ws.First = w.pending[0].Time
			}
		}
		keep := ws.DiskLines > 0 || ws.Inputs > 0 || len(w.marks) > 0 || w.newer != nil
		w.mu.Unlock()
		w.io.Unlock()
		if keep {
			st.Worlds = append(st.Worlds, ws)
			st.TotalBytes += ws.Bytes
		}
	}
	sort.Slice(st.Worlds, func(i, j int) bool { return st.Worlds[i].World < st.Worlds[j].World })
	return st
}

// Close writes and syncs everything queued, closes the files and releases the folder lock. It is
// safe to call twice.
func (s *Store) Close() error {
	var err error
	s.once.Do(func() {
		s.closed.Store(true)
		close(s.stop)
		<-s.done
		err = s.flushAll()
		for _, w := range s.snapshot() {
			w.closeFiles()
		}
		if cerr := s.lock.Close(); err == nil {
			err = cerr
		}
	})
	return err
}
