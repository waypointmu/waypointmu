// SPDX-License-Identifier: GPL-3.0-or-later

package bufstore

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/itsnotyoutoday/waypointmu/store"
)

// File is the buffer's database file name inside the data folder's buffer/ folder.
const File = "buffer.sqlite"

// SchemaVersion is the version of the tables written by this build.
const SchemaVersion = 1

// Defaults.
const (
	DefaultMaxLines   = 20000     // per world (wpmu's scrollback)
	DefaultMaxBytes   = 256 << 20 // the whole file's records, compressed
	DefaultMaxInputs  = 1000      // per world
	DefaultFlushEvery = 250 * time.Millisecond
	DefaultBatchMax   = 512
	compressOver      = 160 // records shorter than this are stored uncompressed
)

// ErrClosed is returned after Close.
var ErrClosed = errors.New("bufstore: closed")

// ErrInUse is Open's answer, with Exclusive, when another process holds the file.
var ErrInUse = errors.New("bufstore: the buffer is in use by another process")

// Options bound and pace a Store.
type Options struct {
	MaxLines   int           // lines kept per world (default DefaultMaxLines)
	MaxBytes   int64         // bytes of records kept in all (default DefaultMaxBytes)
	MaxInputs  int           // input history lines kept per world (default DefaultMaxInputs)
	FlushEvery time.Duration // how long an append may wait before it is written (default 250 ms)
	BatchMax   int           // a batch this long is written at once (default 512)
	Now        func() time.Time
	// Exclusive holds the file for this process alone until Close (SQLite's exclusive locking
	// mode): a second process gets ErrInUse at once instead of numbering lines over the first's.
	// The lock goes with the process (a crash or an exec frees it).
	Exclusive bool
}

type opKind uint8

const (
	opLine opKind = iota
	opInput
	opMark
	opUnmark
	opClear
	opRename
)

type op struct {
	kind  opKind
	world string
	rec   Record
	text  string
	n     uint64 // input number or mark position
	name  string // mark name; the new name for opRename
	at    time.Time
}

// Store is one buffer file. See the package comment.
type Store struct {
	o   Options
	enc *zstd.Encoder
	dec *zstd.Decoder

	mu      sync.Mutex // pending, seq, inSeq, closed, err
	pending []op
	seq     map[string]uint64 // newest line number per world
	inSeq   map[string]uint64 // newest input number per world
	closed  bool
	err     error // the last write error (Status)

	dbmu  sync.Mutex // every use of db
	db    store.DB
	ids   map[string]int64 // world name -> id
	bytes int64            // stored record bytes in all

	wake chan struct{}
	stop chan struct{}
	done chan struct{}
}

// Open opens (creating) the buffer at path.
func Open(path string, o Options) (*Store, error) {
	if o.MaxLines <= 0 {
		o.MaxLines = DefaultMaxLines
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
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
	if o.Now == nil {
		o.Now = time.Now
	}
	busy := 5 * time.Second
	if o.Exclusive {
		busy = 50 * time.Millisecond // a held file is refused at once
	}
	db, err := store.OpenBusy(path, busy)
	if err != nil {
		if o.Exclusive && isBusy(err) {
			return nil, ErrInUse
		}
		return nil, err
	}
	s := &Store{o: o, db: db, seq: map[string]uint64{}, inSeq: map[string]uint64{}, ids: map[string]int64{},
		wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(f, 0o600) // the history is the person's alone (SQLite creates files 0644)
	}
	s.enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	s.dec, _ = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	go s.writer()
	return s, nil
}

var schema = []string{
	`PRAGMA synchronous=FULL`,
	`CREATE TABLE IF NOT EXISTS buf_meta (k TEXT PRIMARY KEY, v TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS buf_worlds (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE)`,
	`CREATE TABLE IF NOT EXISTS buf_lines (world INTEGER NOT NULL, seq INTEGER NOT NULL, ts INTEGER NOT NULL,
		kind INTEGER NOT NULL, z INTEGER NOT NULL, size INTEGER NOT NULL, data BLOB NOT NULL, PRIMARY KEY (world, seq)) WITHOUT ROWID`,
	`CREATE INDEX IF NOT EXISTS buf_lines_ts ON buf_lines (ts)`,
	`CREATE TABLE IF NOT EXISTS buf_input (world INTEGER NOT NULL, n INTEGER NOT NULL, ts INTEGER NOT NULL, text TEXT NOT NULL,
		PRIMARY KEY (world, n)) WITHOUT ROWID`,
	`CREATE TABLE IF NOT EXISTS buf_marks (world INTEGER NOT NULL, name TEXT NOT NULL, seq INTEGER NOT NULL, PRIMARY KEY (world, name)) WITHOUT ROWID`,
}

func (s *Store) init() error {
	if s.o.Exclusive {
		for _, q := range []string{`PRAGMA locking_mode=EXCLUSIVE`, `BEGIN IMMEDIATE`, `COMMIT`, `PRAGMA busy_timeout=5000`} {
			if _, err := s.db.Exec(q); err != nil {
				if isBusy(err) {
					return ErrInUse
				}
				return fmt.Errorf("bufstore: %w", err)
			}
		}
	}
	for _, q := range schema {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("bufstore: %w", err)
		}
	}
	_, rows, err := store.QueryAll(s.db, `SELECT v FROM buf_meta WHERE k = 'schema'`)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		if _, err := s.db.Exec(`INSERT INTO buf_meta (k, v) VALUES ('schema', ?)`, fmt.Sprint(SchemaVersion)); err != nil {
			return err
		}
	} else if v := fmt.Sprint(rows[0][0]); v != fmt.Sprint(SchemaVersion) {
		var n int
		fmt.Sscan(v, &n)
		if n > SchemaVersion {
			return fmt.Errorf("bufstore: the buffer was written by a newer version (schema %d)", n)
		}
	}
	_, rows, err = store.QueryAll(s.db, `SELECT id, name FROM buf_worlds`)
	if err != nil {
		return err
	}
	byID := map[int64]string{}
	for _, r := range rows {
		id, name := asInt(r[0]), asString(r[1])
		s.ids[name] = id
		byID[id] = name
	}
	_, rows, err = store.QueryAll(s.db, `SELECT world, MAX(seq) FROM buf_lines GROUP BY world`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		s.seq[byID[asInt(r[0])]] = uint64(asInt(r[1]))
	}
	_, rows, err = store.QueryAll(s.db, `SELECT world, MAX(n) FROM buf_input GROUP BY world`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		s.inSeq[byID[asInt(r[0])]] = uint64(asInt(r[1]))
	}
	// marks keep a world's numbering after its lines were cleared
	_, rows, err = store.QueryAll(s.db, `SELECT world, MAX(seq) FROM buf_marks GROUP BY world`)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if w := byID[asInt(r[0])]; uint64(asInt(r[1])) > s.seq[w] {
			s.seq[w] = uint64(asInt(r[1]))
		}
	}
	_, rows, err = store.QueryAll(s.db, `SELECT COALESCE(SUM(size), 0) FROM buf_lines`)
	if err != nil {
		return err
	}
	s.bytes = asInt(rows[0][0])
	return nil
}

func isBusy(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "locked") || strings.Contains(m, "busy")
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

func (s *Store) queue(o op) {
	n := len(s.pending)
	s.pending = append(s.pending, o)
	if n+1 >= s.o.BatchMax {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// Append queues r for its world and returns the number it was given (0 when r is private, has no
// world or the store is closed). It never touches the disk.
func (s *Store) Append(r Record) uint64 {
	if r.Private || r.World == "" {
		return 0
	}
	if r.Time.IsZero() {
		r.Time = s.o.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0
	}
	s.seq[r.World]++
	r.Seq = s.seq[r.World]
	s.queue(op{kind: opLine, world: r.World, rec: r})
	return r.Seq
}

// SetLimits changes the bounds (a value <= 0 keeps the current one); they apply from the next write.
func (s *Store) SetLimits(maxLines int, maxBytes int64) {
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	if maxLines > 0 {
		s.o.MaxLines = maxLines
	}
	if maxBytes > 0 {
		s.o.MaxBytes = maxBytes
	}
}

// LastSeq is the newest number given in world (0 for none).
func (s *Store) LastSeq(world string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seq[world]
}

// AddInput queues a line the player entered in world. A secret one (typed with the game's echo
// off) is dropped.
func (s *Store) AddInput(world, text string, secret bool) {
	if secret || world == "" || text == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.inSeq[world]++
	s.queue(op{kind: opInput, world: world, text: text, n: s.inSeq[world], at: s.o.Now()})
}

// SetMark names a position in world's buffer (conventions: "unread:<head>" is the first line a
// head has not seen, "bookmark:<name>" a bookmark).
func (s *Store) SetMark(world, name string, seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && world != "" && name != "" {
		s.queue(op{kind: opMark, world: world, name: name, n: seq})
	}
}

// DeleteMark removes a mark.
func (s *Store) DeleteMark(world, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.queue(op{kind: opUnmark, world: world, name: name})
	}
}

// Clear forgets world's lines, input history and marks ("" forgets every world). Numbers are not
// reused.
func (s *Store) Clear(world string) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	s.queue(op{kind: opClear, world: world})
	s.mu.Unlock()
	return s.Flush()
}

// Rename moves world's buffer (lines, input history, marks and numbering) to newName, as when a
// world is renamed while it is open: lines appended under the old name before the call stay with
// the buffer, lines appended under newName after it continue its numbering. A buffer newName had
// already (left by a world of that name that was deleted) is forgotten first. Renaming a world the
// store does not know is not an error.
func (s *Store) Rename(world, newName string) error {
	if world == "" || newName == "" || world == newName {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrClosed
	}
	delete(s.seq, newName)
	delete(s.inSeq, newName)
	if n, ok := s.seq[world]; ok {
		s.seq[newName] = n
		delete(s.seq, world)
	}
	if n, ok := s.inSeq[world]; ok {
		s.inSeq[newName] = n
		delete(s.inSeq, world)
	}
	s.queue(op{kind: opRename, world: world, name: newName})
	s.mu.Unlock()
	return s.Flush()
}

// renameLocked carries out Rename on the database. On dbmu, inside write's transaction.
func (s *Store) renameLocked(world, newName string) error {
	if stale, ok := s.ids[newName]; ok {
		for _, q := range []string{`DELETE FROM buf_lines WHERE world = ?`, `DELETE FROM buf_input WHERE world = ?`,
			`DELETE FROM buf_marks WHERE world = ?`, `DELETE FROM buf_worlds WHERE id = ?`} {
			if _, err := s.db.Exec(q, stale); err != nil {
				return err
			}
		}
		delete(s.ids, newName)
		s.reloadBytes()
	}
	id, ok := s.ids[world]
	if !ok {
		return nil
	}
	if _, err := s.db.Exec(`UPDATE buf_worlds SET name = ? WHERE id = ?`, newName, id); err != nil {
		return err
	}
	delete(s.ids, world)
	s.ids[newName] = id
	return nil
}

func (s *Store) writer() {
	defer close(s.done)
	t := time.NewTicker(s.o.FlushEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.wake:
		case <-s.stop:
			return
		}
		_ = s.Flush()
	}
}

// Flush writes everything queued so far and returns when it is committed.
func (s *Store) Flush() error {
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	s.mu.Lock()
	ops := s.pending
	s.pending = nil
	s.mu.Unlock()
	if len(ops) == 0 || s.db == nil {
		return nil
	}
	err := s.write(ops)
	s.mu.Lock()
	s.err = err
	s.mu.Unlock()
	return err
}

func (s *Store) worldID(name string) (int64, error) {
	if id, ok := s.ids[name]; ok {
		return id, nil
	}
	r, err := s.db.Exec(`INSERT INTO buf_worlds (name) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return 0, err
	}
	s.ids[name] = id
	return id, nil
}

// write commits ops in one transaction, then applies the bounds. On dbmu.
func (s *Store) write(ops []op) (err error) {
	if _, err := s.db.Exec(`BEGIN IMMEDIATE`); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_, _ = s.db.Exec(`ROLLBACK`)
			s.reloadBytes()
		}
	}()
	touched := map[string]bool{}
	var added int64
	for _, o := range ops {
		if o.kind == opClear {
			if err := s.clearLocked(o.world); err != nil {
				return err
			}
			continue
		}
		if o.kind == opRename {
			if err := s.renameLocked(o.world, o.name); err != nil {
				return err
			}
			if touched[o.world] {
				delete(touched, o.world)
				touched[o.name] = true
			}
			continue
		}
		id, err := s.worldID(o.world)
		if err != nil {
			return err
		}
		switch o.kind {
		case opLine:
			b, err := encodeRecord(&o.rec)
			if err != nil {
				return err
			}
			z := 0
			if len(b) > compressOver {
				b, z = s.enc.EncodeAll(b, nil), 1
			}
			if _, err := s.db.Exec(`INSERT OR REPLACE INTO buf_lines (world, seq, ts, kind, z, size, data) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, int64(o.rec.Seq), o.rec.Time.UnixMicro(), int(o.rec.Kind), z, len(b), b); err != nil {
				return err
			}
			added += int64(len(b))
			touched[o.world] = true
		case opInput:
			if _, err := s.db.Exec(`INSERT OR REPLACE INTO buf_input (world, n, ts, text) VALUES (?, ?, ?, ?)`,
				id, int64(o.n), o.at.UnixMicro(), o.text); err != nil {
				return err
			}
			if o.n > uint64(s.o.MaxInputs) {
				if _, err := s.db.Exec(`DELETE FROM buf_input WHERE world = ? AND n <= ?`, id, int64(o.n)-int64(s.o.MaxInputs)); err != nil {
					return err
				}
			}
		case opMark:
			if _, err := s.db.Exec(`INSERT INTO buf_marks (world, name, seq) VALUES (?, ?, ?) ON CONFLICT(world, name) DO UPDATE SET seq = excluded.seq`,
				id, o.name, int64(o.n)); err != nil {
				return err
			}
		case opUnmark:
			if _, err := s.db.Exec(`DELETE FROM buf_marks WHERE world = ? AND name = ?`, id, o.name); err != nil {
				return err
			}
		}
	}
	s.bytes += added
	for w := range touched {
		if err := s.pruneWorld(w); err != nil {
			return err
		}
	}
	if err := s.pruneBytes(); err != nil {
		return err
	}
	_, err = s.db.Exec(`COMMIT`)
	return err
}

func (s *Store) reloadBytes() {
	if _, rows, err := store.QueryAll(s.db, `SELECT COALESCE(SUM(size), 0) FROM buf_lines`); err == nil && len(rows) == 1 {
		s.bytes = asInt(rows[0][0])
	}
}

func (s *Store) clearLocked(world string) error {
	if world == "" {
		for _, q := range []string{`DELETE FROM buf_lines`, `DELETE FROM buf_input`, `DELETE FROM buf_marks`} {
			if _, err := s.db.Exec(q); err != nil {
				return err
			}
		}
		s.bytes = 0
		return nil
	}
	id, ok := s.ids[world]
	if !ok {
		return nil
	}
	for _, q := range []string{`DELETE FROM buf_lines WHERE world = ?`, `DELETE FROM buf_input WHERE world = ?`, `DELETE FROM buf_marks WHERE world = ?`} {
		if _, err := s.db.Exec(q, id); err != nil {
			return err
		}
	}
	s.reloadBytes()
	return nil
}

// pruneWorld keeps the newest MaxLines lines of world.
func (s *Store) pruneWorld(world string) error {
	s.mu.Lock()
	last := s.seq[world]
	s.mu.Unlock()
	if last <= uint64(s.o.MaxLines) {
		return nil
	}
	id := s.ids[world]
	cut := int64(last) - int64(s.o.MaxLines)
	_, rows, err := store.QueryAll(s.db, `SELECT COALESCE(SUM(size), 0), COUNT(*) FROM buf_lines WHERE world = ? AND seq <= ?`, id, cut)
	if err != nil {
		return err
	}
	if asInt(rows[0][1]) == 0 {
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM buf_lines WHERE world = ? AND seq <= ?`, id, cut); err != nil {
		return err
	}
	s.bytes -= asInt(rows[0][0])
	return nil
}

// pruneBytes drops the oldest lines of any world until the records fit in MaxBytes.
func (s *Store) pruneBytes() error {
	for s.bytes > s.o.MaxBytes {
		_, rows, err := store.QueryAll(s.db, `SELECT world, seq, size FROM buf_lines ORDER BY ts, world, seq LIMIT 256`)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			s.bytes = 0
			return nil
		}
		for _, r := range rows {
			if s.bytes <= s.o.MaxBytes {
				break
			}
			if _, err := s.db.Exec(`DELETE FROM buf_lines WHERE world = ? AND seq = ?`, r[0], r[1]); err != nil {
				return err
			}
			s.bytes -= asInt(r[2])
		}
	}
	return nil
}

// Close writes what is queued, checkpoints the log into the file and closes it.
func (s *Store) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	close(s.stop)
	<-s.done
	err := s.Flush()
	s.dbmu.Lock()
	defer s.dbmu.Unlock()
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	if cerr := s.db.Close(); err == nil {
		err = cerr
	}
	s.db = nil
	s.enc.Close()
	s.dec.Close()
	return err
}
