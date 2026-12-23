// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"errors"
	"io/fs"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// seg is the in-memory index entry of one segment file, rebuilt on open from headers (sealed
// segments: header and footer only; the open tail: a scan to its last valid record).
type seg struct {
	first, last  uint64 // last = first-1 while empty
	lines        int
	baseT, lastT int64 // microseconds
	size         int64
	sealed       bool
}

func (g seg) name() string { return segName(g.first, g.sealed) }

type inputEntry struct {
	n    uint64
	t    int64
	text string
}

// world is one world's history. mu guards the in-memory state (numbering, ring, queues, marks);
// io guards the files (segment list, open file, caches). Lock order: io then mu.
type world struct {
	s  *Store
	id string

	mu         sync.Mutex
	next       uint64 // the number the next line gets
	oldest     uint64 // the oldest number held on disk or queued
	ring       []Record
	pending    []Record
	pendInputs []inputEntry
	inputs     []inputEntry
	inNum      uint64
	marks      map[string]uint64
	marksDirty bool
	lim        Limits
	hasLim     bool
	dead       bool
	newer      *FormatError
	lastUse    time.Time

	io       sync.Mutex
	segs     []seg
	cur      File // the open tail segment, when segs ends with an unsealed one
	curOff   int64
	needSync bool
	inFile   File
	inCount  int
	inSize   int64
	inDirty  bool
	cache    map[uint64][]byte
	gaps     []Gap
	bad      int
	scratch  []byte
	pl       []byte

	bytes atomic.Int64
	nsegs atomic.Int32
}

func newWorld(s *Store, id string) *world {
	return &world{s: s, id: id, next: 1, oldest: 1, marks: map[string]uint64{}, lastUse: s.o.Now()}
}

func (w *world) limits() Limits {
	if w.hasLim {
		return w.lim
	}
	return w.s.defaultLimits()
}

func (w *world) ringCap() int {
	n := w.limits().MaxLines
	if r := w.s.o.RingLines; r < n {
		n = r
	}
	return n
}

func (w *world) counters() {
	var b int64
	for _, g := range w.segs {
		b += g.size
	}
	w.bytes.Store(b)
	w.nsegs.Store(int32(len(w.segs)))
}

// ---- loading -------------------------------------------------------------------------------

type cand struct{ raw, sealed bool }

// load rebuilds the world from its directory: the index from segment headers, the tail by a scan
// (truncating a torn end), marks and input history. A world whose files declare a newer format is
// flagged and left exactly as found. Called once, before the world is shared.
func (w *world) load() {
	fsys := w.s.fs
	ents, err := fsys.ReadDir(w.id)
	if err != nil {
		return // no directory: an empty world
	}
	cands := map[uint64]*cand{}
	var haveMarks, haveInput bool
	for _, e := range ents {
		if e.IsDir {
			continue
		}
		switch e.Name {
		case "marks":
			haveMarks = true
			continue
		case "input":
			haveInput = true
			continue
		}
		first, suf, ok := parseSegName(e.Name)
		if !ok {
			continue
		}
		switch suf {
		case segSealedExt + ".tmp":
			fsys.Remove(w.id + "/" + e.Name) // a seal that never finished: the raw segment is still there
		case segRawExt + ".bad", segSealedExt + ".bad":
			w.bad++
		default:
			c := cands[first]
			if c == nil {
				c = &cand{}
				cands[first] = c
			}
			if suf == segSealedExt {
				c.sealed = true
			} else {
				c.raw = true
			}
		}
	}
	firsts := make([]uint64, 0, len(cands))
	for f := range cands {
		firsts = append(firsts, f)
	}
	slices.Sort(firsts)
	if len(firsts) > 0 {
		w.oldest = firsts[0]
	}
	lastFirst := uint64(0)
	if len(firsts) > 0 {
		lastFirst = firsts[len(firsts)-1]
	}
	for _, first := range firsts {
		c := cands[first]
		var g seg
		ok := false
		if c.sealed {
			var newer *FormatError
			g, newer, ok = w.probeSealed(first)
			if newer != nil {
				w.newer = newer
				return
			}
			if ok && c.raw {
				fsys.Remove(w.id + "/" + segName(first, false)) // the seal finished, the delete did not
				c.raw = false
			}
			if !ok {
				fsys.Rename(w.id+"/"+segName(first, true), w.id+"/"+segName(first, true)+".bad")
				w.bad++
			}
		}
		if !ok && c.raw {
			var newer *FormatError
			g, newer, ok = w.probeRaw(first, first == lastFirst)
			if newer != nil {
				w.newer = newer
				return
			}
		}
		if !ok {
			w.addGap(Gap{First: first, Last: first})
			continue
		}
		w.segs = append(w.segs, g)
	}
	// the open tail is the last segment when it is raw
	if n := len(w.segs); n > 0 && !w.segs[n-1].sealed {
		tail := w.segs[n-1]
		f, err := fsys.OpenFile(w.id+"/"+tail.name(), false)
		if err == nil {
			if sz, _ := f.Size(); sz > tail.size {
				if f.Truncate(tail.size) == nil {
					f.Sync()
				}
			}
			w.cur, w.curOff = f, tail.size
		} else {
			w.segs = w.segs[:len(w.segs)-1]
		}
	}
	// a hole before a surviving segment is a gap
	for i := 1; i < len(w.segs); i++ {
		if w.segs[i].first > w.segs[i-1].last+1 && !w.gapCovers(w.segs[i-1].last+1) {
			w.addGap(Gap{First: w.segs[i-1].last + 1, Last: w.segs[i].first - 1})
		}
	}
	if n := len(w.segs); n > 0 {
		g := w.segs[n-1]
		w.next = g.last + 1
		w.oldest = w.segs[0].first
	} else {
		w.oldest = w.next
	}
	if haveMarks {
		if b, err := fsys.ReadFile(w.id + "/marks"); err == nil {
			v, ok := checkSide(b, marksMagic)
			if ok && v > FormatVersion {
				w.newer = &FormatError{World: w.id, Found: v, Known: FormatVersion}
				return
			}
			if ok {
				scanFrames(b[sideHdrSize:], func(f frame) bool {
					if f.typ == typeMark {
						r := reader{b: f.payload}
						name := r.str()
						seq := r.uvarint()
						if r.err == nil {
							w.marks[name] = seq
						}
					}
					return true
				})
			}
		}
	}
	if haveInput {
		if b, err := fsys.ReadFile(w.id + "/input"); err == nil {
			v, ok := checkSide(b, inputMagic)
			if ok && v > FormatVersion {
				w.newer = &FormatError{World: w.id, Found: v, Known: FormatVersion}
				return
			}
			if ok {
				valid := sideHdrSize + scanFrames(b[sideHdrSize:], func(f frame) bool {
					if f.typ == typeInput {
						w.inputs = append(w.inputs, inputEntry{n: f.seq, t: f.tdelta, text: string(f.payload)})
						w.inCount++
					}
					return true
				})
				w.inSize = int64(valid)
				if valid < len(b) { // a torn end: cut it off now so appends continue cleanly
					if f, err := fsys.OpenFile(w.id+"/input", false); err == nil {
						f.Truncate(int64(valid))
						f.Sync()
						f.Close()
					}
				}
				if n := len(w.inputs); n > 0 {
					w.inNum = w.inputs[n-1].n
				}
				if over := len(w.inputs) - w.s.o.MaxInputs; over > 0 {
					w.inputs = slices.Clone(w.inputs[over:])
				}
			}
		}
	}
	w.counters()
}

func (w *world) gapCovers(seq uint64) bool {
	for _, g := range w.gaps {
		if g.First <= seq && seq <= g.Last {
			return true
		}
	}
	return false
}

func (w *world) addGap(g Gap) {
	w.gaps = append(w.gaps, g)
	if len(w.gaps) > 64 {
		w.gaps = w.gaps[len(w.gaps)-64:]
	}
}

// probeSealed reads a sealed segment's header and footer.
func (w *world) probeSealed(first uint64) (g seg, newer *FormatError, ok bool) {
	f, err := w.s.fs.OpenFile(w.id+"/"+segName(first, true), false)
	if err != nil {
		return g, nil, false
	}
	defer f.Close()
	size, err := f.Size()
	if err != nil || size < headerSize+footerSize {
		return g, nil, false
	}
	hb := make([]byte, headerSize)
	fb := make([]byte, footerSize)
	if _, err := f.ReadAt(hb, 0); err != nil {
		return g, nil, false
	}
	h, err := parseHeader(hb)
	if err != nil {
		return g, nil, false
	}
	if h.version > FormatVersion {
		return g, &FormatError{World: w.id, Found: h.version, Known: FormatVersion}, false
	}
	if _, err := f.ReadAt(fb, size-footerSize); err != nil {
		return g, nil, false
	}
	ft, err := parseFooter(fb)
	if err != nil || h.first != first || h.flags&hdrCompress == 0 || ft.last+1 < h.first {
		return g, nil, false
	}
	return seg{first: first, last: ft.last, lines: int(ft.lines), baseT: h.baseTime, lastT: ft.lastT, size: size, sealed: true}, nil, true
}

// probeRaw scans an unsealed segment. For the tail (last) it recreates a torn or empty header; the
// returned size is the length of the valid prefix.
func (w *world) probeRaw(first uint64, tail bool) (g seg, newer *FormatError, ok bool) {
	fsys := w.s.fs
	name := w.id + "/" + segName(first, false)
	data, err := fsys.ReadFile(name)
	if err != nil {
		return g, nil, false
	}
	h, herr := parseHeader(data)
	if herr != nil {
		if tail && len(data) < headerSize {
			// zero-length or torn header: nothing was ever committed in it. Start the segment over
			// with the number the file name promises.
			base := w.s.o.Now().UnixMicro()
			if err := w.rewriteHeader(name, first, base); err != nil {
				return g, nil, false
			}
			return seg{first: first, last: first - 1, baseT: base, size: headerSize}, nil, true
		}
		fsys.Rename(name, name+".bad")
		w.bad++
		return g, nil, false
	}
	if h.version > FormatVersion {
		return g, &FormatError{World: w.id, Found: h.version, Known: FormatVersion}, false
	}
	if h.first != first || h.flags&hdrCompress != 0 {
		fsys.Rename(name, name+".bad")
		w.bad++
		return g, nil, false
	}
	g = seg{first: first, last: first - 1, baseT: h.baseTime}
	next := first
	valid := scanFrames(data[headerSize:], func(f frame) bool {
		if f.typ != typeLine {
			return true
		}
		if f.seq < next {
			return false // numbers only go up: anything else is corruption
		}
		next = f.seq + 1
		g.last, g.lines, g.lastT = f.seq, g.lines+1, h.baseTime+f.tdelta
		return true
	})
	g.size = int64(headerSize + valid)
	return g, nil, true
}

func (w *world) rewriteHeader(name string, first uint64, base int64) error {
	f, err := w.s.fs.OpenFile(name, true)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.WriteAt(putHeader(segHeader{version: FormatVersion, baseTime: base, first: first}), 0); err != nil {
		return err
	}
	return f.Sync()
}

// ---- appending -----------------------------------------------------------------------------

// append numbers r and queues it; it never touches the disk. -1: the world was purged meanwhile.
func (w *world) append(r Record) int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dead {
		return -1
	}
	if w.newer != nil {
		w.s.setErr(w.newer)
		return 0
	}
	if len(r.Spans) == 0 {
		r.Spans = nil // the same shape the disk gives back
	}
	if len(r.Raw) == 0 {
		r.Raw = nil
	}
	r.Seq = w.next
	w.next++
	w.lastUse = r.Time
	w.ring = append(w.ring, r)
	if c := w.ringCap(); len(w.ring) > c {
		w.ring = w.ring[len(w.ring)-c:]
	}
	w.pending = append(w.pending, r)
	if over := len(w.pending) - w.s.o.MaxPending; over > 0 {
		w.pending = w.pending[over:]
		w.s.dropped.Add(uint64(over))
	}
	if len(w.pending) >= w.s.o.BatchMax {
		w.s.wakeWriter()
	}
	return int64(r.Seq)
}

// flush writes everything queued (and syncs when sync is set). Called with io held.
func (w *world) writeLocked(sync bool) error {
	w.mu.Lock()
	if w.newer != nil || w.dead {
		w.mu.Unlock()
		return nil
	}
	recs, ins := w.pending, w.pendInputs
	w.pending, w.pendInputs = nil, nil
	var marks map[string]uint64
	if w.marksDirty {
		marks = make(map[string]uint64, len(w.marks))
		for k, v := range w.marks {
			marks[k] = v
		}
		w.marksDirty = false
	}
	w.mu.Unlock()

	var first error
	fail := func(err error) {
		if first == nil {
			first = err
		}
	}
	if len(recs) > 0 {
		done, err := w.writeLines(recs)
		if err != nil {
			fail(err)
			w.mu.Lock()
			w.pending = append(recs[done:len(recs):len(recs)], w.pending...)
			if over := len(w.pending) - w.s.o.MaxPending; over > 0 {
				w.pending = w.pending[over:]
				w.s.dropped.Add(uint64(over))
			}
			w.mu.Unlock()
		}
	}
	if len(ins) > 0 {
		if err := w.writeInputs(ins); err != nil {
			fail(err)
			w.mu.Lock()
			w.pendInputs = append(ins, w.pendInputs...)
			w.mu.Unlock()
		}
	}
	if marks != nil {
		if err := w.writeMarks(marks); err != nil {
			fail(err)
			w.mu.Lock()
			w.marksDirty = true
			w.mu.Unlock()
		}
	}
	if sync && first == nil {
		if w.needSync && w.cur != nil {
			if err := w.cur.Sync(); err != nil {
				fail(err)
			} else {
				w.needSync = false
			}
		}
		if w.inDirty && w.inFile != nil {
			if err := w.inFile.Sync(); err != nil {
				fail(err)
			} else {
				w.inDirty = false
			}
		}
	}
	w.counters()
	return first
}

func micro(t time.Time) int64 { return t.UnixMicro() }

// writeLines appends recs to the tail segment, sealing and starting segments as it fills. It
// returns how many records are safely written.
func (w *world) writeLines(recs []Record) (done int, err error) {
	segBytes := int64(w.s.o.SegmentBytes)
	for done < len(recs) {
		if w.cur == nil {
			if err := w.createSeg(recs[done].Seq, micro(recs[done].Time)); err != nil {
				return done, err
			}
		}
		g := &w.segs[len(w.segs)-1]
		buf := w.scratch[:0]
		n := 0
		for done+n < len(recs) {
			r := &recs[done+n]
			w.pl = appendLinePayload(w.pl[:0], r)
			buf = appendFrame(buf, typeLine, r.Seq, micro(r.Time)-g.baseT, w.pl)
			n++
			if w.curOff+int64(len(buf)) >= segBytes {
				break
			}
		}
		w.scratch = buf[:0]
		if _, err := w.cur.WriteAt(buf, w.curOff); err != nil {
			w.cur.Truncate(w.curOff) // best effort: drop a partial write so the retry starts clean
			return done, err
		}
		w.curOff += int64(len(buf))
		g.size = w.curOff
		g.lines += n
		g.last = recs[done+n-1].Seq
		g.lastT = micro(recs[done+n-1].Time)
		w.needSync = true
		done += n
		if w.curOff >= segBytes {
			if err := w.sealCur(); err != nil {
				return done, err
			}
		}
	}
	return done, nil
}

// createSeg starts a new tail segment numbered first.
func (w *world) createSeg(first uint64, base int64) error {
	fsys := w.s.fs
	if err := fsys.MkdirAll(w.id); err != nil {
		return err
	}
	f, err := fsys.OpenFile(w.id+"/"+segName(first, false), true)
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteAt(putHeader(segHeader{version: FormatVersion, baseTime: base, first: first}), 0); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	fsys.SyncDir(w.id)
	fsys.SyncDir(".")
	w.cur, w.curOff, w.needSync = f, headerSize, false
	w.segs = append(w.segs, seg{first: first, last: first - 1, baseT: base, size: headerSize})
	return nil
}

// sealCur compresses the tail segment into its .zst form (temporary file, sync, rename, then the
// raw file goes), and enforces retention. A crash leaves both files; open prefers the sealed one.
func (w *world) sealCur() error {
	fsys := w.s.fs
	g := &w.segs[len(w.segs)-1]
	body := make([]byte, w.curOff-headerSize)
	if _, err := w.cur.ReadAt(body, headerSize); err != nil {
		return err
	}
	comp := w.s.enc.EncodeAll(body, make([]byte, 0, len(body)/4+64))
	out := make([]byte, 0, headerSize+len(comp)+footerSize)
	out = append(out, putHeader(segHeader{version: FormatVersion, flags: hdrCompress, baseTime: g.baseT, first: g.first})...)
	out = append(out, comp...)
	out = append(out, putFooter(segFooter{last: g.last, lines: uint32(g.lines), lastT: g.lastT, rawSize: uint32(len(body))})...)
	rawName := w.id + "/" + g.name()
	if err := fsys.WriteFileAtomic(w.id+"/"+segName(g.first, true), out); err != nil {
		return err
	}
	w.cur.Close()
	w.cur, w.needSync = nil, false
	fsys.Remove(rawName)
	fsys.SyncDir(w.id)
	g.sealed, g.size = true, int64(len(out))
	w.counters()
	w.enforceLocked()
	w.s.sealed.Store(true)
	return nil
}

// ---- retention -----------------------------------------------------------------------------

// enforceLocked drops whole oldest segments while the world holds more than its limits allow.
// The disk copy therefore keeps at least MaxLines lines and may hold up to one segment more.
func (w *world) enforceLocked() {
	w.mu.Lock()
	lim := w.limits()
	w.mu.Unlock()
	cutoff := w.s.o.Now().Add(-lim.MaxAge).UnixMicro()
	for len(w.segs) > 1 {
		total := 0
		for _, g := range w.segs {
			total += g.lines
		}
		g := w.segs[0]
		drop := total-g.lines >= lim.MaxLines || w.bytes.Load() > lim.MaxBytes ||
			(lim.MaxAge > 0 && g.sealed && g.lastT < cutoff)
		if !drop {
			break
		}
		w.dropFirstLocked()
	}
}

func (w *world) dropFirstLocked() {
	g := w.segs[0]
	w.s.fs.Remove(w.id + "/" + g.name())
	delete(w.cache, g.first)
	w.segs = w.segs[1:]
	w.counters()
	w.mu.Lock()
	w.oldest = w.segs[0].first
	w.mu.Unlock()
}

// dropOldest removes the oldest sealed segment (the store's total cap); it reports the bytes freed.
func (w *world) dropOldest() int64 {
	w.io.Lock()
	defer w.io.Unlock()
	if len(w.segs) < 2 || w.newer != nil {
		return 0
	}
	n := w.segs[0].size
	w.dropFirstLocked()
	return n
}

func (w *world) setLimits(l Limits) {
	w.mu.Lock()
	cur := w.limits()
	if l.MaxLines > 0 {
		cur.MaxLines = l.MaxLines
	}
	if l.MaxBytes > 0 {
		cur.MaxBytes = l.MaxBytes
	}
	if l.MaxAge > 0 {
		cur.MaxAge = l.MaxAge
	}
	w.lim, w.hasLim = cur, true
	if c := w.ringCap(); len(w.ring) > c {
		w.ring = slices.Clone(w.ring[len(w.ring)-c:])
	}
	w.mu.Unlock()
	w.io.Lock()
	w.enforceLocked()
	w.io.Unlock()
}

// ---- side files ----------------------------------------------------------------------------

func (w *world) writeInputs(ins []inputEntry) error {
	fsys := w.s.fs
	if err := fsys.MkdirAll(w.id); err != nil {
		return err
	}
	name := w.id + "/input"
	if w.inFile == nil {
		f, err := fsys.OpenFile(name, true)
		if err != nil {
			return err
		}
		sz, _ := f.Size()
		if sz < sideHdrSize {
			if _, err := f.WriteAt(sideHeader(inputMagic), 0); err != nil {
				f.Close()
				return err
			}
			sz = sideHdrSize
			w.inCount = 0
		}
		w.inFile, w.inSize = f, sz
	}
	var buf []byte
	for _, e := range ins {
		buf = appendFrame(buf, typeInput, e.n, e.t, []byte(e.text))
	}
	if _, err := w.inFile.WriteAt(buf, w.inSize); err != nil {
		w.inFile.Truncate(w.inSize)
		return err
	}
	w.inSize += int64(len(buf))
	w.inCount += len(ins)
	w.inDirty = true
	if w.inCount > 2*w.s.o.MaxInputs {
		return w.rewriteInputs()
	}
	return nil
}

// rewriteInputs trims the input file to its newest MaxInputs entries, atomically.
func (w *world) rewriteInputs() error {
	name := w.id + "/input"
	b, err := w.s.fs.ReadFile(name)
	if err != nil {
		return err
	}
	var all []inputEntry
	if len(b) >= sideHdrSize {
		scanFrames(b[sideHdrSize:], func(f frame) bool {
			if f.typ == typeInput {
				all = append(all, inputEntry{n: f.seq, t: f.tdelta, text: string(f.payload)})
			}
			return true
		})
	}
	if over := len(all) - w.s.o.MaxInputs; over > 0 {
		all = all[over:]
	}
	out := sideHeader(inputMagic)
	for _, e := range all {
		out = appendFrame(out, typeInput, e.n, e.t, []byte(e.text))
	}
	if err := w.s.fs.WriteFileAtomic(name, out); err != nil {
		return err
	}
	w.inFile.Close()
	w.inFile, w.inCount, w.inSize, w.inDirty = nil, len(all), int64(len(out)), false
	f, err := w.s.fs.OpenFile(name, false)
	if err != nil {
		return err
	}
	w.inFile = f
	return nil
}

func (w *world) writeMarks(m map[string]uint64) error {
	fsys := w.s.fs
	name := w.id + "/marks"
	if len(m) == 0 {
		if err := fsys.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := fsys.MkdirAll(w.id); err != nil {
		return err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := sideHeader(marksMagic)
	for _, k := range keys {
		p := appendString(nil, k)
		p = appendUvarint(p, m[k])
		out = appendFrame(out, typeMark, 0, 0, p)
	}
	return fsys.WriteFileAtomic(name, out)
}

// ---- reading -------------------------------------------------------------------------------

// bounds clips a query to what is visible: not below the oldest line held, not below the newest
// MaxLines lines. ok is false when nothing can match. mu held.
func (w *world) bounds(q Query) (lo, hi uint64, ok bool) {
	if w.next <= 1 {
		return 0, 0, false
	}
	hi = w.next - 1
	if q.Before > 0 {
		if q.Before-1 < hi {
			hi = q.Before - 1
		}
	}
	lo = q.After + 1
	if lo < w.oldest {
		lo = w.oldest
	}
	if m := uint64(w.limits().MaxLines); w.next-1 >= m && w.next-m > lo {
		lo = w.next - m
	}
	return lo, hi, lo <= hi && hi >= 1
}

// ringRange answers from the ring when it is certain to be complete for the request. mu held.
func (w *world) ringRange(lo, hi uint64, limit int, newest bool) ([]Record, bool) {
	if len(w.ring) == 0 {
		return nil, false
	}
	i0 := sort.Search(len(w.ring), func(i int) bool { return w.ring[i].Seq >= lo })
	i1 := sort.Search(len(w.ring), func(i int) bool { return w.ring[i].Seq > hi })
	part := w.ring[i0:i1]
	complete := w.ring[0].Seq <= lo
	switch {
	case complete:
	case newest && len(part) >= limit:
	default:
		return nil, false
	}
	if len(part) > limit {
		if newest {
			part = part[len(part)-limit:]
		} else {
			part = part[:limit]
		}
	}
	return slices.Clone(part), true
}

func (w *world) rangeQ(q Query) ([]Record, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	w.mu.Lock()
	if w.newer != nil {
		e := w.newer
		w.mu.Unlock()
		return nil, e
	}
	w.lastUse = w.s.o.Now()
	lo, hi, ok := w.bounds(q)
	if !ok {
		w.mu.Unlock()
		return nil, nil
	}
	if recs, hit := w.ringRange(lo, hi, limit, q.Newest); hit {
		w.mu.Unlock()
		return recs, nil
	}
	w.mu.Unlock()

	w.io.Lock()
	defer w.io.Unlock()
	if err := w.writeLocked(false); err != nil {
		return nil, err
	}
	w.warmRing()
	w.mu.Lock()
	lo, hi, ok = w.bounds(q)
	if !ok {
		w.mu.Unlock()
		return nil, nil
	}
	if recs, hit := w.ringRange(lo, hi, limit, q.Newest); hit {
		w.mu.Unlock()
		return recs, nil
	}
	w.mu.Unlock()
	recs, err := w.readDisk(lo, hi, limit, q.Newest)
	if err != nil {
		return recs, err
	}
	return recs, w.gapErr(lo, hi)
}

// gapErr is a GapError for the known gaps overlapping [lo,hi] (everything when both are 0).
func (w *world) gapErr(lo, hi uint64) error {
	var gs []Gap
	for _, g := range w.gaps {
		if (lo == 0 && hi == 0) || (g.First <= hi && g.Last >= lo) {
			gs = append(gs, g)
		}
	}
	if len(gs) == 0 || (lo == 0 && hi == 0) {
		return nil
	}
	return &GapError{Gaps: gs}
}

// warmRing fills the ring from disk (older lines, up to its capacity) so the next reads of the
// newest lines never touch a file. io held, the queue already written.
func (w *world) warmRing() {
	w.mu.Lock()
	need := w.ringCap() - len(w.ring)
	rfirst := w.next
	if len(w.ring) > 0 {
		rfirst = w.ring[0].Seq
	}
	lo := w.oldest
	if m := uint64(w.limits().MaxLines); w.next-1 >= m && w.next-m > lo {
		lo = w.next - m
	}
	w.mu.Unlock()
	if need <= 0 || rfirst <= lo {
		return
	}
	recs, _ := w.readDisk(lo, rfirst-1, need, true)
	if len(recs) == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cur := w.next
	if len(w.ring) > 0 {
		cur = w.ring[0].Seq
	}
	if cur != rfirst { // the ring moved while the disk was read: do not leave a hole
		return
	}
	w.ring = append(recs, w.ring...)
	if c := w.ringCap(); len(w.ring) > c {
		w.ring = slices.Clone(w.ring[len(w.ring)-c:])
	}
}

type rawFrame struct {
	seq     uint64
	tdelta  int64
	payload []byte
}

// readDisk reads lines lo..hi from the segment files (io held).
func (w *world) readDisk(lo, hi uint64, limit int, newest bool) ([]Record, error) {
	snap := slices.Clone(w.segs)
	var chunks [][]Record
	have := 0
	order := make([]int, len(snap))
	for i := range order {
		order[i] = i
		if newest {
			order[i] = len(snap) - 1 - i
		}
	}
	for _, i := range order {
		if have >= limit {
			break
		}
		g := snap[i]
		if g.lines == 0 || g.last < lo || g.first > hi {
			continue
		}
		body, err := w.segBody(g)
		if err != nil {
			w.markBad(g)
			continue
		}
		var sel []rawFrame
		scanFrames(body, func(f frame) bool {
			if f.typ == typeLine && f.seq >= lo && f.seq <= hi {
				sel = append(sel, rawFrame{f.seq, f.tdelta, f.payload})
			}
			return f.seq <= hi || f.typ != typeLine
		})
		if need := limit - have; len(sel) > need {
			if newest {
				sel = sel[len(sel)-need:]
			} else {
				sel = sel[:need]
			}
		}
		recs := make([]Record, 0, len(sel))
		for _, f := range sel {
			r := Record{World: w.id, Seq: f.seq, Time: time.UnixMicro(g.baseT + f.tdelta)}
			if err := decodeLinePayload(f.payload, &r); err != nil {
				w.markBad(g)
				recs = nil
				break
			}
			recs = append(recs, r)
		}
		if len(recs) > 0 {
			chunks = append(chunks, recs)
			have += len(recs)
		}
	}
	if newest {
		slices.Reverse(chunks)
	}
	out := make([]Record, 0, have)
	for _, c := range chunks {
		out = append(out, c...)
	}
	return out, nil
}

// segBody returns a segment's record area (decompressed when sealed). io held.
func (w *world) segBody(g seg) ([]byte, error) {
	if g.sealed {
		if b, ok := w.cache[g.first]; ok {
			return b, nil
		}
	}
	data, err := w.s.fs.ReadFile(w.id + "/" + g.name())
	if err != nil {
		return nil, err
	}
	if !g.sealed {
		if int64(len(data)) > g.size {
			data = data[:g.size]
		}
		if len(data) < headerSize {
			return nil, errBadHeader
		}
		return data[headerSize:], nil
	}
	if len(data) < headerSize+footerSize {
		return nil, errBadHeader
	}
	ft, err := parseFooter(data[len(data)-footerSize:])
	if err != nil {
		return nil, err
	}
	if ft.rawSize > 1<<30 {
		return nil, errCorrupt
	}
	body, err := w.s.dec.DecodeAll(data[headerSize:len(data)-footerSize], make([]byte, 0, ft.rawSize))
	if err != nil || len(body) != int(ft.rawSize) {
		return nil, errCorrupt
	}
	if w.cache == nil {
		w.cache = map[uint64][]byte{}
	}
	if len(w.cache) >= 2 {
		for k := range w.cache {
			delete(w.cache, k)
			break
		}
	}
	w.cache[g.first] = body
	return body, nil
}

// markBad sets an unreadable segment aside (renamed .bad, never deleted) and records the gap.
func (w *world) markBad(g seg) {
	i := slices.IndexFunc(w.segs, func(x seg) bool { return x.first == g.first })
	if i < 0 {
		return
	}
	if w.cur != nil && i == len(w.segs)-1 {
		return // the open tail is repaired by the scan on open, never set aside under a writer
	}
	w.s.fs.Rename(w.id+"/"+g.name(), w.id+"/"+g.name()+".bad")
	w.segs = slices.Delete(w.segs, i, i+1)
	delete(w.cache, g.first)
	w.bad++
	w.addGap(Gap{First: g.first, Last: g.last, Lines: g.lines})
	w.counters()
	w.mu.Lock()
	if len(w.segs) > 0 && w.oldest < w.segs[0].first {
		w.oldest = w.segs[0].first
	}
	w.mu.Unlock()
}

// ---- clear and purge -----------------------------------------------------------------------

func (w *world) clear() error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	if w.newer != nil {
		e := w.newer
		w.mu.Unlock()
		return e
	}
	w.pending, w.pendInputs, w.ring, w.inputs = nil, nil, nil, nil
	w.marks, w.marksDirty = map[string]uint64{}, false
	w.oldest = w.next
	next := w.next
	w.mu.Unlock()
	if len(w.segs) == 0 && w.inFile == nil && next == 1 {
		if _, err := w.s.fs.ReadDir(w.id); err != nil {
			return nil // no line was ever numbered: nothing to keep the numbering for
		}
	}
	keepOpen := w.cur != nil && w.segs[len(w.segs)-1].lines == 0 && w.segs[len(w.segs)-1].first == next
	old := w.segs
	if keepOpen {
		old = old[:len(old)-1]
	} else {
		if w.cur != nil {
			w.cur.Close()
			w.cur = nil
		}
		w.segs = nil
		// the new, empty segment is created first: it carries the numbering through a crash
		if err := w.createSeg(next, w.s.o.Now().UnixMicro()); err != nil {
			w.segs = old
			return err
		}
	}
	if w.inFile != nil {
		w.inFile.Close()
		w.inFile = nil
	}
	w.inCount, w.inSize, w.inDirty = 0, 0, false
	fsys := w.s.fs
	var firstErr error
	for _, g := range old { // oldest to newest: a crash leaves a suffix, never a hole
		if err := fsys.Remove(w.id + "/" + g.name()); err != nil && !errors.Is(err, fs.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	fsys.Remove(w.id + "/marks")
	fsys.Remove(w.id + "/input")
	fsys.SyncDir(w.id)
	if keepOpen {
		w.segs = w.segs[len(w.segs)-1:]
	}
	w.cache = nil
	w.gaps = nil
	w.counters()
	return firstErr
}

// purge removes the world's directory. The caller has taken the world out of the store.
func (w *world) purge() error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	if w.newer != nil {
		e := w.newer
		w.mu.Unlock()
		return e
	}
	w.dead = true
	w.pending, w.pendInputs, w.ring, w.inputs, w.marks = nil, nil, nil, nil, map[string]uint64{}
	w.mu.Unlock()
	if w.cur != nil {
		w.cur.Close()
		w.cur = nil
	}
	if w.inFile != nil {
		w.inFile.Close()
		w.inFile = nil
	}
	w.segs, w.cache = nil, nil
	w.counters()
	if err := w.s.fs.RemoveAll(w.id); err != nil {
		return err
	}
	w.s.fs.SyncDir(".")
	return nil
}

func (w *world) closeFiles() {
	w.io.Lock()
	defer w.io.Unlock()
	if w.cur != nil {
		w.cur.Close()
		w.cur = nil
	}
	if w.inFile != nil {
		w.inFile.Close()
		w.inFile = nil
	}
}
