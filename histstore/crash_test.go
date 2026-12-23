// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// writeOne builds a folder holding world w with n lines in one unsealed segment, closed cleanly,
// and returns its MemFS and the end offset of every record in the segment file.
func writeOne(t *testing.T, n int) (*MemFS, string, []int) {
	t.Helper()
	m := NewMemFS()
	s := openMem(t, m, Options{})
	for _, r := range numbered("w", 1, n) {
		s.Append(r)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	name := "w/" + segName(1, false)
	b, err := m.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	ends := frameEnds(b)
	return m, name, ends
}

// frameEnds is the file offset just past each record.
func frameEnds(b []byte) []int {
	var ends []int
	pos := headerSize
	for pos < len(b) {
		r := reader{b: b, off: pos}
		n := r.uvarint()
		if r.err != nil || n > uint64(len(b)-r.off) {
			break
		}
		pos = r.off + int(n)
		ends = append(ends, pos)
	}
	return ends
}

func checkPrefix(t *testing.T, s *Store, want int, ctx string) {
	t.Helper()
	got, err := s.Range("w", Query{Limit: 1 << 20})
	if err != nil {
		t.Fatalf("%s: %v", ctx, err)
	}
	if len(got) != want {
		t.Fatalf("%s: %d lines, want %d", ctx, len(got), want)
	}
	for i, r := range got {
		if r.Seq != uint64(i+1) || r.Text() != fmt.Sprint("line ", i+1) {
			t.Fatalf("%s: line %d is %d %q", ctx, i, r.Seq, r.Text())
		}
	}
}

// The file cut at every byte offset (the whole header and every record): the folder opens, holds
// exactly the complete records before the cut, and appends continue from there.
func TestTruncateAtEveryOffset(t *testing.T) {
	const n = 12
	m, name, ends := writeOne(t, n)
	orig, _ := m.ReadFile(name)
	if len(ends) != n {
		t.Fatalf("%d record ends", len(ends))
	}
	for cut := 0; cut <= len(orig); cut++ {
		c := m.Clone()
		c.WriteFileAtomic(name, orig[:cut])
		want := 0
		for _, e := range ends {
			if e <= cut {
				want++
			}
		}
		s, err := OpenFS(c, Options{})
		if err != nil {
			t.Fatalf("cut %d: %v", cut, err)
		}
		checkPrefix(t, s, want, fmt.Sprint("cut ", cut))
		if got := s.Append(txt("w", fmt.Sprint("line ", want+1))); got != uint64(want+1) {
			t.Fatalf("cut %d: next number %d, want %d", cut, got, want+1)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s, err = OpenFS(c, Options{})
		if err != nil {
			t.Fatal(err)
		}
		checkPrefix(t, s, want+1, fmt.Sprint("cut ", cut, " reopened"))
		s.Close()
	}
}

// Every byte flipped in turn: the folder opens, never panics, and holds exactly the records before
// the damaged one (a header flip loses the segment, which is set aside as .bad, never deleted).
func TestFlipEveryByte(t *testing.T) {
	const n = 10
	m, name, ends := writeOne(t, n)
	orig, _ := m.ReadFile(name)
	for pos := 0; pos < len(orig); pos++ {
		c := m.Clone()
		b := append([]byte(nil), orig...)
		b[pos] ^= 0xFF
		c.WriteFileAtomic(name, b)
		want := 0
		if pos >= headerSize {
			for _, e := range ends {
				if e <= pos {
					want++
				}
			}
		} else if pos >= 28 { // the header's last four bytes are padding outside the crc
			want = n
		}
		s, err := OpenFS(c, Options{})
		if err != nil {
			t.Fatalf("flip %d: %v", pos, err)
		}
		checkPrefix(t, s, want, fmt.Sprint("flip ", pos))
		s.Close()
		if pos < headerSize && want == 0 {
			bad := false
			for _, f := range c.Files() {
				if strings.HasSuffix(f, ".bad") {
					bad = true
				}
			}
			if !bad {
				t.Fatalf("flip %d: the damaged segment was not kept as .bad: %v", pos, c.Files())
			}
		}
	}
}

// Zero-length and garbage files everywhere: nothing fails to open.
func TestZeroLengthAndGarbageFiles(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	for _, r := range numbered("w", 1, 300) {
		s.Append(r)
	}
	s.AddInput("w", "cmd", false)
	s.SetMark("w", "m", 2)
	s.Close()
	for _, f := range m.Files() {
		for _, garbage := range [][]byte{{}, []byte("x"), make([]byte, 100), []byte(strings.Repeat("WPHS", 20))} {
			c := m.Clone()
			c.WriteFileAtomic(f, garbage)
			s, err := OpenFS(c, smallOpts())
			if err != nil {
				t.Fatalf("%s := %q: %v", f, garbage, err)
			}
			got, err := s.Range("w", Query{Limit: 1 << 20})
			if err != nil && !errors.Is(err, ErrGap) {
				t.Fatalf("%s := %q: read %v", f, garbage, err)
			}
			for i := 1; i < len(got); i++ {
				if got[i].Seq <= got[i-1].Seq {
					t.Fatalf("%s: order", f)
				}
			}
			s.Append(txt("w", "after"))
			if err := s.Close(); err != nil {
				t.Fatalf("%s: close %v", f, err)
			}
			s, err = OpenFS(c, smallOpts())
			if err != nil {
				t.Fatalf("%s: reopen %v", f, err)
			}
			s.Close()
		}
	}
	// an empty file where a world directory is expected, and a stray directory
	c := m.Clone()
	c.WriteFileAtomic("notaworld", nil)
	c.MkdirAll("not a world")
	openMem(t, c, Options{}).Close()
}

// A damaged sealed segment is set aside, reported as a gap with the good lines still returned, and
// one bad world never stops the others.
func TestDamagedSealedSegment(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	for _, r := range numbered("w", 1, 400) {
		s.Append(r)
	}
	for _, r := range numbered("ok", 1, 50) {
		s.Append(r)
	}
	s.Close()
	var victim string
	for _, f := range m.Files() {
		if strings.HasPrefix(f, "w/") && strings.HasSuffix(f, segSealedExt) {
			victim = f // the first sealed segment: the lowest numbers
			break
		}
	}
	b, _ := m.ReadFile(victim)
	b[len(b)/2] ^= 0xFF // inside the zstd frame
	m.WriteFileAtomic(victim, b)

	s = openMem(t, m, smallOpts())
	got, err := s.Range("w", Query{Limit: 1000})
	var ge *GapError
	if !errors.As(err, &ge) || !errors.Is(err, ErrGap) || len(ge.Gaps) != 1 {
		t.Fatalf("expected one gap, got %v", err)
	}
	if len(got) == 0 || len(got) >= 400 {
		t.Fatalf("%d lines", len(got))
	}
	if g := ge.Gaps[0]; g.First != 1 || g.Lines == 0 || got[0].Seq != g.Last+1 {
		t.Fatalf("gap %+v, first good line %d", g, got[0].Seq)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq != got[i-1].Seq+1 {
			t.Fatal("good lines are not contiguous")
		}
	}
	if st := s.Status(); st.Worlds[1].Damaged != 1 || len(st.Worlds[0].Gaps) != 0 {
		t.Fatalf("status %+v", st.Worlds)
	}
	found := false
	for _, f := range m.Files() {
		if f == victim+".bad" {
			found = true
		}
	}
	if !found {
		t.Fatal("the damaged segment was not kept as .bad")
	}
	if r, err := s.Tail("ok", 100); err != nil || len(r) != 50 {
		t.Fatalf("other world: %d %v", len(r), err)
	}
	s.Append(txt("w", "still writable"))
	s.Close()
	s = openMem(t, m, smallOpts())
	if r, _ := s.Tail("w", 1); len(r) != 1 || r[0].Text() != "still writable" || r[0].Seq != 401 {
		t.Fatalf("%+v", r)
	}
}

// A crash during Clear (old segments partly deleted, the new empty one there): numbering never goes
// back, and what is left is a suffix.
func TestPartialClear(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	for _, r := range numbered("w", 1, 300) {
		s.Append(r)
	}
	s.Close()
	// simulate: the new empty segment exists (first = 301) and only the oldest segment was deleted
	files := m.Files()
	var segs []string
	for _, f := range files {
		if strings.HasPrefix(f, "w/seg-") {
			segs = append(segs, f)
		}
	}
	m.Remove(segs[0])
	m.WriteFileAtomic("w/"+segName(301, false), putHeader(segHeader{version: 1, first: 301, baseTime: 1}))
	s = openMem(t, m, smallOpts())
	if n := s.Append(txt("w", "new")); n != 301 {
		t.Fatalf("numbering %d", n)
	}
	got, _ := s.Range("w", Query{Limit: 1000})
	for i := 1; i < len(got); i++ {
		if got[i].Seq <= got[i-1].Seq {
			t.Fatal("order")
		}
	}
	if got[len(got)-1].Seq != 301 {
		t.Fatal("the new line is missing")
	}
}

// ---- fuzzing (seed corpus runs with go test; go test -fuzz explores) ----------------------------

func FuzzDecodeLine(f *testing.F) {
	r := Record{Kind: Echo, Gagged: true, Author: "a", Session: "s", Spans: richSpans(), Raw: richSpans()[:2]}
	f.Add(appendLinePayload(nil, &r))
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0xff, 0xff, 0xff, 0xff, 0x0f})
	f.Fuzz(func(t *testing.T, b []byte) {
		var rec Record
		if err := decodeLinePayload(b, &rec); err != nil {
			return
		}
		// what decodes must re-encode to something that decodes to the same record
		again := appendLinePayload(nil, &rec)
		var rec2 Record
		if err := decodeLinePayload(again, &rec2); err != nil {
			t.Fatalf("re-decode: %v", err)
		}
		if !sameRecords([]Record{rec}, []Record{rec2}) {
			t.Fatalf("unstable: %+v vs %+v", rec, rec2)
		}
	})
}

func FuzzScanFrames(f *testing.F) {
	var b []byte
	for i := uint64(1); i < 5; i++ {
		b = appendFrame(b, typeLine, i, int64(i)-2, []byte("payload"))
	}
	f.Add(b)
	f.Add(b[:len(b)-3])
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f})
	f.Fuzz(func(t *testing.T, b []byte) {
		n := scanFrames(b, func(fr frame) bool { return true })
		if n < 0 || n > len(b) {
			t.Fatalf("valid prefix %d of %d", n, len(b))
		}
		if m := scanFrames(b[:n], func(fr frame) bool { return true }); m != n {
			t.Fatalf("prefix not stable: %d vs %d", m, n)
		}
	})
}

// FuzzOpenFolder opens a folder whose segment, marks and input files are arbitrary bytes: it must
// open, answer, accept lines and close without panicking.
func FuzzOpenFolder(f *testing.F) {
	m, name, _ := func() (*MemFS, string, []int) {
		m := NewMemFS()
		s, _ := OpenFS(m, Options{})
		for _, r := range numbered("w", 1, 5) {
			s.Append(r)
		}
		s.AddInput("w", "cmd", false)
		s.SetMark("w", "m", 1)
		s.Close()
		return m, "w/" + segName(1, false), nil
	}()
	seg, _ := m.ReadFile(name)
	marks, _ := m.ReadFile("w/marks")
	input, _ := m.ReadFile("w/input")
	f.Add(seg, marks, input)
	f.Add(seg[:40], []byte{}, []byte("WPHI"))
	f.Add([]byte{}, marks[:5], input[:9])
	f.Fuzz(func(t *testing.T, a, b, c []byte) {
		m := NewMemFS()
		m.MkdirAll("w")
		m.WriteFileAtomic("w/"+segName(1, false), a)
		m.WriteFileAtomic("w/marks", b)
		m.WriteFileAtomic("w/input", c)
		s, err := OpenFS(m, Options{})
		if err != nil {
			t.Fatal(err)
		}
		s.Range("w", Query{Limit: 100, Newest: true})
		s.Range("w", Query{Limit: 100})
		s.Marks("w")
		s.Inputs("w", 5)
		s.Status()
		s.Append(txt("w", "x"))
		s.AddInput("w", "y", false)
		s.Flush()
		s.Close()
	})
}
