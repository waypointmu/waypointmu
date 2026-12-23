// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

// The baseline scenario of the plan (section 8): 200 000 lines of about 75 characters with one
// coloured span, one world. Run with
//
//	go test ./histstore -run XXX -bench . -benchtime 1x
//
// The read benchmarks use the high-entropy generator (the worst case for size and decoding).
const benchLines = 200000

var benchWords = []string{"the", "ancient", "door", "swings", "open", "with", "a", "groan", "You", "see", "a", "tall", "man",
	"standing", "near", "the", "fountain", "says", "hello", "to", "everyone", "who", "passes", "by", "Obvious", "exits", "north",
	"south", "east", "west", "A", "cold", "wind", "blows", "through", "the", "empty", "hall", "and", "Rock", "arrives", "from", "the", "garden"}

// benchRecord is a prose-like line (a 44-word vocabulary: compresses very well, an upper bound on
// what compression can do); benchRecordRandom is a line of random lower-case words (about 4.7 bits
// per character before compression: close to the worst case for text). The real ratio of a MUD's
// output is between them.
func benchRecord(rng *rand.Rand, i int) Record {
	b := make([]byte, 0, 96)
	b = fmt.Appendf(b, "[%d] ", i)
	for len(b) < 72 {
		b = append(b, benchWords[rng.Intn(len(benchWords))]...)
		b = append(b, ' ')
	}
	return Record{World: "w_bench", Spans: []line.Span{{Text: string(b[:75]), Fg: line.RGBColor(0xff6400)}}}
}

func benchRecordRandom(rng *rand.Rand, i int) Record {
	b := make([]byte, 0, 96)
	b = fmt.Appendf(b, "[%d] ", i)
	for len(b) < 75 {
		for n := 2 + rng.Intn(8); n > 0 && len(b) < 75; n-- {
			b = append(b, byte('a'+rng.Intn(26)))
		}
		if len(b) < 75 {
			b = append(b, ' ')
		}
	}
	return Record{World: "w_bench", Spans: []line.Span{{Text: string(b), Fg: line.RGBColor(0xff6400)}}}
}

// benchOpts: the whole 200 000 lines stay visible (the default cap is 20 000 lines) and nothing is
// dropped when the writer lags.
func benchOpts() Options {
	return Options{MaxPending: 1 << 30, Limits: Limits{MaxLines: 1 << 30}, MaxTotalBytes: 1 << 40}
}

var (
	fixtureOnce sync.Once
	fixtureDir  string
	fixtureSize int64
)

// fixture is a closed folder holding benchLines lines (built once per test binary).
func fixture(b *testing.B) string {
	fixtureOnce.Do(func() {
		dir, err := os.MkdirTemp("", "histstore-bench-")
		if err != nil {
			b.Fatal(err)
		}
		fixtureDir = filepath.Join(dir, "history")
		s, err := Open(fixtureDir, benchOpts())
		if err != nil {
			b.Fatal(err)
		}
		rng := rand.New(rand.NewSource(1))
		for i := 1; i <= benchLines; i++ {
			s.Append(benchRecordRandom(rng, i))
		}
		if err := s.Close(); err != nil {
			b.Fatal(err)
		}
		fixtureSize = dirSize(fixtureDir)
	})
	return fixtureDir
}

func dirSize(dir string) int64 {
	var n int64
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

func copyDir(b *testing.B, src, dst string) {
	b.Helper()
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if fi.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(filepath.Join(dst, rel), os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		b.Fatal(err)
	}
}

// BenchmarkAppendDurable: 200 000 lines in, then Flush (everything on the physical disk). Reports
// the enqueue rate (what the caller waits on), the durable rate (until Flush returns) and the
// size on disk per line, the folder as left after Close.
func BenchmarkAppendDurable(b *testing.B) {
	b.Run("prose", func(b *testing.B) { benchAppendDurable(b, benchRecord) })
	b.Run("random", func(b *testing.B) { benchAppendDurable(b, benchRecordRandom) })
}

func benchAppendDurable(b *testing.B, gen func(*rand.Rand, int) Record) {
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		b.StopTimer()
		dir := filepath.Join(b.TempDir(), "history")
		s, err := Open(dir, benchOpts())
		if err != nil {
			b.Fatal(err)
		}
		rng := rand.New(rand.NewSource(1))
		recs := make([]Record, benchLines)
		for i := range recs {
			recs[i] = gen(rng, i+1)
		}
		b.StartTimer()
		t0 := time.Now()
		for i := range recs {
			s.Append(recs[i])
		}
		enq := time.Since(t0)
		if err := s.Flush(); err != nil {
			b.Fatal(err)
		}
		dur := time.Since(t0)
		b.StopTimer()
		if d := s.Status().Dropped; d != 0 {
			b.Fatalf("%d lines dropped", d)
		}
		s.Close()
		b.ReportMetric(benchLines/enq.Seconds(), "enqueue-lines/s")
		b.ReportMetric(benchLines/dur.Seconds(), "durable-lines/s")
		b.ReportMetric(float64(dirSize(dir))/benchLines, "bytes/line")
		b.StartTimer()
	}
}

// BenchmarkAppendEnqueue is what a caller's Append costs, with the background writer running.
func BenchmarkAppendEnqueue(b *testing.B) {
	b.ReportAllocs()
	s, err := Open(filepath.Join(b.TempDir(), "history"), benchOpts())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	rng := rand.New(rand.NewSource(1))
	recs := make([]Record, 4096)
	for i := range recs {
		recs[i] = benchRecord(rng, i+1)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Append(recs[i&4095])
	}
}

// BenchmarkColdOpen is Open plus Close of the 200 000-line folder (index from headers, tail scan).
func BenchmarkColdOpen(b *testing.B) {
	dir := fixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := Open(dir, benchOpts())
		if err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		s.Close()
		b.StartTimer()
	}
	b.ReportMetric(float64(fixtureSize)/benchLines, "bytes/line")
}

// BenchmarkColdOpenAndTail is Open plus the first Tail(1000) (which also fills the ring).
func BenchmarkColdOpenAndTail(b *testing.B) {
	dir := fixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := Open(dir, benchOpts())
		if err != nil {
			b.Fatal(err)
		}
		if r, err := s.Tail("w_bench", 1000); err != nil || len(r) != 1000 {
			b.Fatal(len(r), err)
		}
		b.StopTimer()
		s.Close()
		b.StartTimer()
	}
}

// BenchmarkTail1000 is the newest 1000 lines from a warm store (served from the ring).
func BenchmarkTail1000(b *testing.B) {
	s, err := Open(fixture(b), benchOpts())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	s.Tail("w_bench", 1000) // warm the ring
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r, err := s.Tail("w_bench", 1000); err != nil || len(r) != 1000 {
			b.Fatal(len(r), err)
		}
	}
}

// BenchmarkTail1000Disk forces the disk path (no ring): the newest segment is read from its file.
func BenchmarkTail1000Disk(b *testing.B) {
	o := benchOpts()
	o.RingLines = 1
	s, err := Open(fixture(b), o)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r, err := s.Tail("w_bench", 1000); err != nil || len(r) != 1000 {
			b.Fatal(len(r), err)
		}
	}
}

// BenchmarkBefore1000 is Before(seq=100000, 1000), repeated: the sealed segment stays in the
// two-entry cache of decoded segments.
func BenchmarkBefore1000(b *testing.B) {
	s, err := Open(fixture(b), benchOpts())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if r, err := s.Before("w_bench", 100000, 1000); err != nil || len(r) != 1000 {
			b.Fatal(len(r), err)
		}
	}
}

// BenchmarkBefore1000Cold walks Before pages over distant positions so that every call reads and
// decompresses its segment from the file (the cache never hits).
func BenchmarkBefore1000Cold(b *testing.B) {
	s, err := Open(fixture(b), benchOpts())
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seq := uint64(20000 + (i%8)*20000)
		if r, err := s.Before("w_bench", seq, 1000); err != nil || len(r) != 1000 {
			b.Fatal(len(r), err)
		}
	}
}

// BenchmarkPurge removes the 200 000-line world (its directory). Setup (copy, open) is not timed.
func BenchmarkPurge(b *testing.B) { benchRemove(b, func(s *Store) error { return s.Purge("w_bench") }) }

// BenchmarkClear clears the 200 000-line world (files deleted, numbering kept).
func BenchmarkClear(b *testing.B) { benchRemove(b, func(s *Store) error { return s.Clear("w_bench") }) }

func benchRemove(b *testing.B, f func(*Store) error) {
	src := fixture(b)
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		dst := filepath.Join(b.TempDir(), "history")
		copyDir(b, src, dst)
		s, err := Open(dst, benchOpts())
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if err := f(s); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		s.Close()
		b.StartTimer()
	}
}
