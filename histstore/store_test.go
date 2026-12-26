// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

// ---- the six bufstore scenarios, ported ----------------------------------------------------

// Every line comes back exactly as it went in: the span model (colours, attributes, links, tags),
// kind, gag, raw spans, author, time to the microsecond; private lines and secrets never reach a
// file.
func TestRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	s := openOS(t, dir, Options{})
	at := time.UnixMicro(1796345751659123)
	in := []Record{
		{World: "w", Time: at, Kind: Game, Spans: richSpans(), Session: "gm-1"},
		{World: "w", Time: at, Kind: Game, Spans: []line.Span{{Text: "hi there", Tags: []string{"tf:hilite"}, Attr: line.Bold}},
			Raw: []line.Span{{Text: "hi there"}}},
		{World: "w", Time: at, Kind: Game, Spans: []line.Span{{Text: "spam"}}, Gagged: true},
		{World: "w", Time: at, Kind: Prompt, Spans: []line.Span{{Text: "> "}}},
		{World: "w", Time: at, Kind: Echo, Spans: []line.Span{{Text: "say hi"}}, Author: "phone"},
		{World: "w", Time: at, Kind: System, Spans: []line.Span{{Text: "% Connected"}}},
		{World: "w", Time: at, Kind: Echo, Spans: []line.Span{{Text: "hunter2"}}, Private: true},
		{World: "v", Time: at, Kind: Script, Spans: []line.Span{{Text: strings.Repeat("long text compresses ", 50)}}},
	}
	for i, r := range in {
		seq := s.Append(r)
		if r.Private {
			if seq != 0 {
				t.Fatal("a private line was numbered")
			}
			continue
		}
		in[i].Seq = seq
	}
	s.SetMark("w", "unread:local", 3)
	s.AddInput("w", "say hi", false)
	s.AddInput("w", "hunter2", true)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := openOS(t, dir, Options{})
	got, err := s2.Tail("w", 100)
	if err != nil {
		t.Fatal(err)
	}
	var want []Record
	for _, r := range in {
		if r.World == "w" && !r.Private {
			want = append(want, r)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
	v, _ := s2.Tail("v", 1)
	if len(v) != 1 || v[0].Text() != in[7].Text() || v[0].Seq != 1 {
		t.Fatalf("v: %+v", v)
	}
	if m, _ := s2.Marks("w"); m["unread:local"] != 3 {
		t.Fatalf("marks %v", m)
	}
	if ins, _ := s2.Inputs("w", 10); !reflect.DeepEqual(ins, []string{"say hi"}) {
		t.Fatalf("inputs %q (a secret line must never be stored)", ins)
	}
	if fi, err := os.Stat(filepath.Join(dir, "w")); err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("the world folder is not private: %v", err)
	}
	if strings.Contains(dirBytes(t, dir), "hunter2") {
		t.Fatal("a private line reached the files")
	}
	if n := s2.Append(txt("w", "next")); n != uint64(len(want)+1) {
		t.Fatalf("numbering after reopen: %d", n)
	}
}

func TestPagingAndNumbering(t *testing.T) {
	s := openOS(t, filepath.Join(t.TempDir(), "h"), smallOpts())
	for i := 1; i <= 250; i++ {
		s.Append(Record{World: "w", Spans: []line.Span{{Text: fmt.Sprint("line ", i), Fg: line.RGBColor(0x123456)}}, Gagged: i == 5})
	}
	page, _ := s.Before("w", 21, 5)
	if len(page) != 5 || page[0].Seq != 16 || page[4].Seq != 20 {
		t.Fatalf("before: %v", seqsOf(page))
	}
	page, _ = s.After("w", 20, 5)
	if len(page) != 5 || page[0].Seq != 21 || page[4].Seq != 25 {
		t.Fatalf("after: %v", seqsOf(page))
	}
	page, _ = s.After("w", 245, 100)
	if len(page) != 5 || page[0].Seq != 246 {
		t.Fatalf("after the end: %v", seqsOf(page))
	}
	if page, _ = s.Range("w", Query{After: 100, Before: 110, Limit: 3}); !reflect.DeepEqual(seqsOf(page), []uint64{101, 102, 103}) {
		t.Fatalf("range oldest: %v", seqsOf(page))
	}
	if page, _ = s.Range("w", Query{After: 100, Before: 110, Limit: 3, Newest: true}); !reflect.DeepEqual(seqsOf(page), []uint64{107, 108, 109}) {
		t.Fatalf("range newest: %v", seqsOf(page))
	}
	if all, _ := s.Range("w", Query{Limit: 1 << 20}); len(all) != 250 || !all[4].Gagged {
		t.Fatalf("all: %d", len(all))
	}
	if err := s.Clear("w"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Tail("w", 10); len(r) != 0 {
		t.Fatal("clear kept lines")
	}
	if n := s.Append(txt("w", "after")); n != 251 {
		t.Fatalf("numbers are not reused after a clear: %d", n)
	}
}

// The history stays within its bounds: the newest MaxLines visible exactly, inputs capped, bytes
// capped (oldest segments first), total capped (biggest world first).
func TestSizeCap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	o := smallOpts()
	o.Limits.MaxLines = 100
	o.MaxInputs = 5
	s := openOS(t, dir, o)
	for i := 1; i <= 350; i++ {
		s.Append(txt("w", fmt.Sprint("w ", i)))
		s.AddInput("w", fmt.Sprint("in ", i), false)
	}
	got, _ := s.Tail("w", 1000)
	if len(got) != 100 || got[0].Seq != 251 || got[99].Seq != 350 {
		t.Fatalf("line cap: %d lines from %d", len(got), got[0].Seq)
	}
	if ins, _ := s.Inputs("w", 100); len(ins) != 5 || ins[4] != "in 350" {
		t.Fatalf("input cap %q", ins)
	}
	s.Flush()
	st := s.Status()
	if st.Worlds[0].Lines != 100 || st.Worlds[0].DiskLines < 100 || st.Worlds[0].DiskLines > 100+60 {
		t.Fatalf("status %+v: the disk copy keeps the cap plus at most a segment", st.Worlds[0])
	}
	s.Close()
	// after a reopen the cap still shows exactly the newest 100 (limits are the caller's to re-apply)
	s = openOS(t, dir, o)
	if got, _ := s.Tail("w", 1000); len(got) != 100 || got[0].Seq != 251 {
		t.Fatalf("after reopen: %d from %v", len(got), seqsOf(got)[:1])
	}
	if ins, _ := s.Inputs("w", 100); len(ins) != 5 || ins[0] != "in 346" {
		t.Fatalf("inputs after reopen %q", ins)
	}
	s.Close()

	// bytes: a per-world cap and a total cap
	o = smallOpts()
	o.Limits.MaxLines = 100000
	o.Limits.MaxBytes = 6000
	o.MaxTotalBytes = 9000
	s = openOS(t, filepath.Join(t.TempDir(), "h2"), o)
	for i := range 4000 {
		w := []string{"a", "b"}[i%2]
		s.Append(txt(w, fmt.Sprintf("%s %d %x padding to make it grow %d", w, i, i*7919, i*31)))
		if i%100 == 0 {
			s.Flush()
		}
	}
	s.Flush()
	time.Sleep(20 * time.Millisecond)
	s.flushDirty()
	s.enforceTotal()
	st = s.Status()
	if st.TotalBytes > 9000+3*1600 { // each world's open segment may overshoot the cap by one segment
		t.Fatalf("byte cap: %d bytes stored %+v", st.TotalBytes, st.Worlds)
	}
	a, _ := s.Tail("a", 1)
	b, _ := s.Tail("b", 1)
	if len(a) != 1 || a[0].Seq != 2000 || len(b) != 1 || b[0].Seq != 2000 {
		t.Fatal("the newest lines were dropped")
	}
	old, _ := s.After("a", 0, 1)
	if len(old) == 0 || old[0].Seq < 500 {
		t.Fatalf("the oldest lines were kept: %+v", st.Worlds)
	}
}

// A process killed while it writes leaves a folder that opens and holds a gapless prefix of what
// was appended.
func TestCrashSafety(t *testing.T) {
	if p := os.Getenv("HISTSTORE_CRASH_CHILD"); p != "" {
		crashChild(p)
		return
	}
	dir := filepath.Join(t.TempDir(), "h")
	for round := range 3 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrashSafety$")
		cmd.Env = append(os.Environ(), "HISTSTORE_CRASH_CHILD="+dir)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(out)
		for sc.Scan() && sc.Text() != "writing" {
		}
		time.Sleep(time.Duration(30+round*40) * time.Millisecond)
		cmd.Process.Kill()
		cmd.Wait()

		s, err := Open(dir, Options{SegmentBytes: 20000})
		if err != nil {
			t.Fatalf("reopen after a kill (the lock must die with the process): %v", err)
		}
		recs, err := s.Range("w", Query{Limit: 1 << 30})
		if err != nil {
			t.Fatal(err)
		}
		if len(recs) == 0 {
			t.Fatal("nothing committed before the kill")
		}
		for i, r := range recs {
			if r.Seq != uint64(i+1) || r.Text() != fmt.Sprint("line ", r.Seq) {
				t.Fatalf("not a gapless prefix at %d: %d %q", i, r.Seq, r.Text())
			}
		}
		if n := s.Append(txt("w", "after")); n != uint64(len(recs)+1) {
			t.Fatalf("numbering continues at %d, not %d", n, len(recs)+1)
		}
		s.Close()
		os.RemoveAll(dir)
	}
}

func crashChild(dir string) {
	s, err := Open(dir, Options{FlushEvery: 5 * time.Millisecond, BatchMax: 64, SegmentBytes: 20000})
	if err != nil {
		fmt.Println("open:", err)
		os.Exit(1)
	}
	fmt.Println("writing")
	for i := 1; ; i++ {
		s.Append(Record{World: "w", Spans: []line.Span{{Text: fmt.Sprint("line ", s.LastSeq("w")+1), Fg: line.RGBColor(0xff6400)}}})
		if i%7 == 0 {
			time.Sleep(time.Millisecond)
		}
	}
}

// One writer per folder: a second Open (here in the same process, as flock sees two descriptions)
// is refused at once, and the folder is free again after Close.
func TestExclusive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	a, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	a.Append(txt("w", "mine"))
	start := time.Now()
	if _, err := Open(dir, Options{}); err != ErrInUse {
		t.Fatalf("second open: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("the refusal waited")
	}
	a.Close()
	b, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if r, _ := b.Tail("w", 1); len(r) != 1 || r[0].Text() != "mine" {
		t.Fatalf("after the first closed: %+v", r)
	}
	m := NewMemFS()
	x := openMem(t, m, Options{})
	if _, err := OpenFS(m, Options{}); err != ErrInUse {
		t.Fatalf("memfs second open: %v", err)
	}
	x.Close()
}

// The old Rename test becomes an id test: the key is the canonical WorldID, validated, and it is
// the directory name; nothing can escape the folder.
func TestWorldIDs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	s := openOS(t, dir, Options{})
	for _, ok := range []string{"w_0a1b2c", "a_deadbeef", "r_x-y_Z", "k", strings.Repeat("x", 80)} {
		if n := s.Append(txt(ok, "hi")); n != 1 {
			t.Fatalf("%q refused", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "../x", "dev/a/b", `a\b`, "a b", "é", "a.b", "a\x00b", strings.Repeat("x", 81), "../../etc"} {
		if n := s.Append(txt(bad, "hi")); n != 0 {
			t.Fatalf("%q accepted", bad)
		}
		if _, err := s.Tail(bad, 1); !errors.Is(err, ErrBadKey) {
			t.Fatalf("%q read: %v", bad, err)
		}
		if err := s.Purge(bad); !errors.Is(err, ErrBadKey) {
			t.Fatalf("%q purge: %v", bad, err)
		}
	}
	s.Close()
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	want := []string{"FORMAT", "LOCK", "a_deadbeef", "k", "r_x-y_Z", "w_0a1b2c", strings.Repeat("x", 80)}
	if len(names) != len(want) {
		t.Fatalf("folder holds %v", names)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "x")); err == nil {
		t.Fatal("a path escaped the history folder")
	}
}

// Forgetting one world removes its lines, input history and marks, leaves every other world
// untouched and survives a reopen; the bytes are not on disk any more.
func TestClearAndPurgeOneWorld(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	s := openOS(t, dir, Options{})
	for i := 1; i <= 30; i++ {
		s.Append(txt("a", fmt.Sprint("a-SECRETMARK-", i)))
		s.Append(txt("b", fmt.Sprint("b ", i)))
		s.Append(txt("c", fmt.Sprint("c-SECRETMARK-", i)))
	}
	for _, w := range []string{"a", "b", "c"} {
		s.AddInput(w, "input-"+w+map[string]string{"a": "-SECRETMARK", "b": "", "c": "-SECRETMARK"}[w], false)
		s.SetMark(w, "m", 3)
	}
	s.Flush()
	for i := 0; i < 50; i++ { // still queued when the world is cleared: must not land after it
		s.Append(txt("a", "late-SECRETMARK"))
		s.Append(txt("c", "late-SECRETMARK"))
	}
	if err := s.Clear("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Purge("c"); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store) {
		t.Helper()
		for _, w := range []string{"a", "c"} {
			if r, _ := s.Tail(w, 1000); len(r) != 0 {
				t.Fatalf("%s kept %d lines", w, len(r))
			}
			if in, _ := s.Inputs(w, 10); len(in) != 0 {
				t.Fatalf("%s kept input %q", w, in)
			}
			if m, _ := s.Marks(w); len(m) != 0 {
				t.Fatalf("%s kept marks %v", w, m)
			}
		}
		if r, _ := s.Tail("b", 1000); len(r) != 30 {
			t.Fatalf("b has %d lines", len(r))
		}
		if in, _ := s.Inputs("b", 10); len(in) != 1 {
			t.Fatalf("b input %q", in)
		}
		if m, _ := s.Marks("b"); m["m"] != 3 {
			t.Fatalf("b marks %v", m)
		}
	}
	check(s)
	s.Close()
	if strings.Contains(dirBytes(t, dir), "SECRETMARK") {
		t.Fatal("cleared text is still in the files")
	}
	if _, err := os.Stat(filepath.Join(dir, "c")); !os.IsNotExist(err) {
		t.Fatal("a purged world's directory remains")
	}
	s = openOS(t, dir, Options{})
	check(s)
	if n := s.Append(txt("a", "again")); n != 81 {
		t.Fatalf("a clear keeps the numbering, got %d", n)
	}
	if n := s.Append(txt("c", "again")); n != 1 {
		t.Fatalf("a purge starts the world over, got %d", n)
	}
}

// ---- store behaviour -----------------------------------------------------------------------

// Sealed segments are compressed, the index is rebuilt from headers on open, and reads cross
// segment boundaries.
func TestSealingAndReopen(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	for _, r := range numbered("w", 1, 600) {
		s.Append(r)
	}
	s.Close()
	var sealed, raw int
	for _, f := range m.Files() {
		switch {
		case strings.HasSuffix(f, segSealedExt):
			sealed++
		case strings.HasSuffix(f, segRawExt):
			raw++
		}
	}
	if sealed < 5 || raw > 1 { // the tail is raw unless the last batch ended exactly on the seal boundary
		t.Fatalf("%d sealed, %d raw: %v", sealed, raw, m.Files())
	}
	s2 := openMem(t, m, smallOpts())
	got, err := s2.Range("w", Query{Limit: 1000})
	if err != nil || len(got) != 600 {
		t.Fatalf("%d lines, %v", len(got), err)
	}
	for i, r := range got {
		if r.Seq != uint64(i+1) || r.Text() != fmt.Sprint("line ", i+1) {
			t.Fatalf("line %d: %d %q", i, r.Seq, r.Text())
		}
	}
	st := s2.Status()
	if len(st.Worlds) != 1 || st.Worlds[0].Lines != 600 || st.Worlds[0].Segments != sealed+raw {
		t.Fatalf("status %+v", st.Worlds)
	}
	// a page across a segment boundary
	page, _ := s2.Before("w", 300, 100)
	if len(page) != 100 || page[0].Seq != 200 || page[99].Seq != 299 {
		t.Fatalf("page %v", seqsOf(page))
	}
}

// A crash between writing the sealed file and deleting the raw one leaves both: the sealed one
// wins and the raw twin is removed. A temporary of an unfinished seal is removed.
func TestSealCrashLeftovers(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	for _, r := range numbered("w", 1, 200) {
		s.Append(r)
	}
	s.Close()
	var firstSealed string
	for _, f := range m.Files() {
		if strings.HasSuffix(f, segSealedExt) {
			firstSealed = f
			break
		}
	}
	rawTwin := strings.TrimSuffix(firstSealed, ".zst")
	m.WriteFileAtomic(rawTwin, append(putHeader(segHeader{version: 1, first: 1, baseTime: 5}), 1, 2, 3))
	m.WriteFileAtomic(firstSealed+".tmp", []byte("half"))
	s2 := openMem(t, m, smallOpts())
	if got, _ := s2.Range("w", Query{Limit: 1000}); len(got) != 200 {
		t.Fatalf("%d lines", len(got))
	}
	for _, f := range m.Files() {
		if f == rawTwin || f == firstSealed+".tmp" {
			t.Fatalf("%s was not cleaned up", f)
		}
	}
}

// The ring keeps exactly the configured number of lines; the disk may keep up to a segment more.
func TestExactRingAndSegmentRounding(t *testing.T) {
	o := smallOpts()
	o.Limits.MaxLines = 50
	s := openMem(t, NewMemFS(), o)
	for _, r := range numbered("w", 1, 400) {
		s.Append(r)
	}
	got, _ := s.Tail("w", 1000)
	if len(got) != 50 || got[0].Seq != 351 {
		t.Fatalf("%d lines from %d", len(got), got[0].Seq)
	}
	s.Flush()
	st := s.Status().Worlds[0]
	if st.Lines != 50 || st.DiskLines < 50 || st.DiskLines >= 400 {
		t.Fatalf("%+v: expect the cap visible and the disk rounded up to a segment", st)
	}
	s.SetLimits("w", 20, 0, 0)
	if got, _ := s.Tail("w", 1000); len(got) != 20 || got[0].Seq != 381 {
		t.Fatalf("after SetLimits: %d lines from %d", len(got), got[0].Seq)
	}
}

func TestRetentionByAge(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	cur := now
	var mu sync.Mutex
	o := smallOpts()
	o.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return cur }
	s := openMem(t, NewMemFS(), o)
	s.SetLimits("w", 0, 0, 24*time.Hour)
	for i := 1; i <= 300; i++ { // 40 days ago
		r := txt("w", fmt.Sprint("old ", i))
		r.Time = now.Add(-40 * 24 * time.Hour)
		s.Append(r)
	}
	for i := 1; i <= 300; i++ { // now
		r := txt("w", fmt.Sprint("new ", i))
		r.Time = now
		s.Append(r)
	}
	s.Flush()
	s.SetLimits("w", 0, 0, 24*time.Hour) // retention runs on a limit change as well as on every seal
	st := s.Status().Worlds[0]
	if st.DiskLines >= 600 || st.DiskLines < 300 {
		t.Fatalf("age retention kept %d of 600 lines", st.DiskLines)
	}
	first, _ := s.After("w", 0, 1)
	if len(first) != 1 || first[0].Seq <= 1 {
		t.Fatalf("oldest segment still there: %v", seqsOf(first))
	}
}

func TestNewerFormatRefused(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, Options{})
	s.Append(txt("old", "fine"))
	s.Close()
	// a world written by a newer build: header version 2 and a body this build cannot read
	m.MkdirAll("future")
	body := append(putHeader(segHeader{version: 2, first: 1, baseTime: 1}), "unknown future bytes"...)
	m.WriteFileAtomic("future/seg-000000000001.wphs", body)
	m.WriteFileAtomic("future/marks", append([]byte(marksMagic), 9, 0, 0, 0))
	before, _ := m.ReadFile("future/seg-000000000001.wphs")

	s = openMem(t, m, Options{})
	if _, err := s.Tail("future", 10); !errors.Is(err, ErrNewerFormat) {
		t.Fatalf("read: %v", err)
	}
	var fe *FormatError
	if _, err := s.Marks("future"); !errors.As(err, &fe) || fe.Found != 2 || fe.Known != FormatVersion || fe.World != "future" {
		t.Fatalf("marks: %v", err)
	}
	if n := s.Append(txt("future", "mine")); n != 0 {
		t.Fatalf("a newer world accepted a line: %d", n)
	}
	if !errors.Is(s.Err(), ErrNewerFormat) {
		t.Fatalf("Err: %v", s.Err())
	}
	if !errors.Is(s.Clear("future"), ErrNewerFormat) || !errors.Is(s.Purge("future"), ErrNewerFormat) {
		t.Fatal("clear or purge touched a newer world")
	}
	s.SetMark("future", "x", 1)
	s.AddInput("future", "typed", false)
	st := s.Status()
	var seen bool
	for _, w := range st.Worlds {
		if w.World == "future" {
			seen = w.Newer != nil
		}
	}
	if !seen {
		t.Fatalf("status does not show the newer world: %+v", st.Worlds)
	}
	if r, err := s.Tail("old", 10); err != nil || len(r) != 1 {
		t.Fatalf("other worlds must keep working: %v %v", r, err)
	}
	s.Flush()
	s.Close()
	after, _ := m.ReadFile("future/seg-000000000001.wphs")
	if string(after) != string(before) || len(m.Files()) != 4 {
		t.Fatalf("the newer world was modified: %v", m.Files())
	}
	if mk, _ := m.ReadFile("future/marks"); len(mk) != 8 {
		t.Fatal("marks of a newer world rewritten")
	}

	// the whole folder newer
	m2 := NewMemFS()
	m2.WriteFileAtomic("FORMAT", []byte("wphs 7\n"))
	m2.MkdirAll("w")
	s = openMem(t, m2, Options{})
	if _, err := s.Tail("w", 1); !errors.Is(err, ErrNewerFormat) {
		t.Fatalf("folder newer: %v", err)
	}
	if s.Append(txt("fresh", "x")) != 0 {
		t.Fatal("a newer folder accepted a line")
	}
	s.Close()
	if b, _ := m2.ReadFile("FORMAT"); string(b) != "wphs 7\n" || len(m2.Files()) != 1 {
		t.Fatalf("a newer folder was modified: %v", m2.Files())
	}
}

// Group commit: lines reach the files within the interval without Flush, and a full batch goes at
// once.
func TestGroupCommit(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, Options{FlushEvery: 50 * time.Millisecond, BatchMax: 1 << 20})
	s.Append(txt("w", "one"))
	waitFor(t, 2*time.Second, func() bool { return worldFileHas(m, "w", "one") })

	m2 := NewMemFS()
	s2 := openMem(t, m2, Options{FlushEvery: time.Hour, BatchMax: 512})
	for i := 0; i < 511; i++ {
		s2.Append(txt("w", "batch line"))
	}
	time.Sleep(50 * time.Millisecond)
	if worldFileHas(m2, "w", "batch line") {
		t.Fatal("written before the batch was full")
	}
	s2.Append(txt("w", "batch line"))
	waitFor(t, 2*time.Second, func() bool { return worldFileHas(m2, "w", "batch line") })
}

func worldFileHas(m *MemFS, world, text string) bool {
	for _, f := range m.Files() {
		if strings.HasPrefix(f, world+"/seg-") {
			b, _ := m.ReadFile(f)
			if strings.Contains(string(b), text) {
				return true
			}
		}
	}
	return false
}

func waitFor(t *testing.T, d time.Duration, f func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// failFS makes writes fail on demand.
type failFS struct {
	*MemFS
	mu   sync.Mutex
	fail bool
}

func (f *failFS) set(v bool) { f.mu.Lock(); f.fail = v; f.mu.Unlock() }
func (f *failFS) failing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fail
}

type failFile struct {
	File
	f *failFS
}

func (f *failFS) OpenFile(name string, create bool) (File, error) {
	if f.failing() && create {
		return nil, errors.New("disk full")
	}
	h, err := f.MemFS.OpenFile(name, create)
	if err != nil {
		return nil, err
	}
	return failFile{h, f}, nil
}

func (f failFile) WriteAt(p []byte, off int64) (int, error) {
	if f.f.failing() {
		return 0, errors.New("disk full")
	}
	return f.File.WriteAt(p, off)
}

// A disk that refuses writes: Append keeps working, the ring serves reads, Err reports it, and
// nothing is lost once the disk recovers.
func TestWriteErrorsRecover(t *testing.T) {
	f := &failFS{MemFS: NewMemFS()}
	s, err := OpenFS(f, Options{FlushEvery: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Append(txt("w", "ok 1"))
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	f.set(true)
	for i := 2; i <= 50; i++ {
		s.Append(txt("w", fmt.Sprint("ok ", i)))
	}
	if err := s.Flush(); err == nil {
		t.Fatal("a failing disk reported no error")
	}
	if s.Err() == nil {
		t.Fatal("Err is empty")
	}
	if got, _ := s.Tail("w", 100); len(got) != 50 {
		t.Fatalf("the ring should still serve: %d", len(got))
	}
	f.set(false)
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if s.Err() != nil {
		t.Fatalf("Err after recovery: %v", s.Err())
	}
	s.Close()
	s2 := openMem(t, f.MemFS, Options{})
	got, _ := s2.Range("w", Query{Limit: 1000})
	if len(got) != 50 {
		t.Fatalf("%d lines survived", len(got))
	}
	for i, r := range got {
		if r.Seq != uint64(i+1) {
			t.Fatalf("gap at %d", i)
		}
	}
}

func TestInputFileStaysBounded(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, Options{MaxInputs: 20})
	for i := 1; i <= 500; i++ {
		s.AddInput("w", fmt.Sprint("cmd ", i), false)
		if i%37 == 0 {
			s.Flush()
		}
	}
	s.Close()
	b, _ := m.ReadFile("w/input")
	if len(b) > 20*3*40 {
		t.Fatalf("input file grew to %d bytes", len(b))
	}
	s = openMem(t, m, Options{MaxInputs: 20})
	in, _ := s.Inputs("w", 100)
	if len(in) != 20 || in[19] != "cmd 500" || in[0] != "cmd 481" {
		t.Fatalf("%q", in)
	}
}

// Many worlds written and read at once, with marks, flushes and clears in between (run with -race).
func TestConcurrentWorlds(t *testing.T) {
	o := smallOpts()
	o.FlushEvery = 5 * time.Millisecond
	s := openMem(t, NewMemFS(), o)
	const worlds, lines = 8, 1500
	var wg sync.WaitGroup
	for wi := range worlds {
		id := fmt.Sprint("w", wi)
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 1; i <= lines; i++ {
				if n := s.Append(txt(id, fmt.Sprint(id, " ", i))); n != uint64(i) {
					t.Errorf("%s: line %d numbered %d", id, i, n)
					return
				}
				if i%250 == 0 {
					s.SetMark(id, "unread", uint64(i))
					s.AddInput(id, "cmd", false)
				}
				if i%700 == 0 {
					s.Flush()
				}
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 300; i++ {
				cur := s.LastSeq(id)
				page, err := s.Before(id, cur+1, 30)
				if err != nil {
					t.Errorf("read: %v", err)
					return
				}
				for j := 1; j < len(page); j++ {
					if page[j].Seq != page[j-1].Seq+1 {
						t.Errorf("%s: page not contiguous: %v", id, seqsOf(page))
						return
					}
				}
				for _, r := range page {
					if r.Text() != fmt.Sprint(id, " ", r.Seq) {
						t.Errorf("%s: wrong text %q for %d", id, r.Text(), r.Seq)
						return
					}
				}
				s.Range(id, Query{After: uint64(i), Limit: 20})
				s.Status()
			}
		}()
	}
	wg.Wait()
	for wi := range worlds {
		id := fmt.Sprint("w", wi)
		all, err := s.Range(id, Query{Limit: 1 << 20})
		if err != nil || len(all) != lines {
			t.Fatalf("%s: %d lines, %v", id, len(all), err)
		}
	}
}

func TestPurgeWhileWriting(t *testing.T) {
	m := NewMemFS()
	s := openMem(t, m, smallOpts())
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 3000; i++ {
			s.Append(txt("w", fmt.Sprint("x ", i)))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			s.Purge("w")
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
	s.Purge("w")
	if r, _ := s.Tail("w", 10); len(r) != 0 {
		t.Fatal("lines after a final purge")
	}
	s.Flush()
	for _, f := range m.Files() {
		if strings.HasPrefix(f, "w/") {
			t.Fatalf("left behind: %s", f)
		}
	}
}

func TestEmptyAndUnusualLines(t *testing.T) {
	s := openMem(t, NewMemFS(), smallOpts())
	big := strings.Repeat("é世界 ", 20000)
	in := []Record{
		{World: "w"},
		{World: "w", Spans: []line.Span{}},
		{World: "w", Spans: []line.Span{{Text: big}}},
		{World: "w", Spans: []line.Span{{Text: "x", Fg: line.RGBColor(0xFFFFFF), Bg: line.IndexColor(255), Attr: 0xFFFF}}, Author: strings.Repeat("a", 300)},
		{World: "w", Time: time.UnixMicro(-5), Spans: []line.Span{{Text: "before 1970"}}},
	}
	for _, r := range in {
		s.Append(r)
	}
	s.Flush()
	got, _ := s.Range("w", Query{Limit: 100})
	if len(got) != 5 || got[2].Text() != big || got[4].Time.UnixMicro() != -5 || got[3].Spans[0].Attr != 0xFFFF {
		t.Fatalf("%d lines: %+v", len(got), textsOf(got)[:2])
	}
	if got[0].Spans != nil || got[1].Spans != nil {
		t.Fatal("empty lines should read back with nil spans")
	}
}

// A clear must keep the numbering durable even when the lines it clears were never written (they
// were still queued), including after a second clear of an empty segment that was kept open.
func TestClearKeepsNumberingOfQueuedLines(t *testing.T) {
	m := NewMemFS()
	o := Options{FlushEvery: time.Hour, BatchMax: 1 << 20}
	s := openMem(t, m, o)
	for _, r := range numbered("w", 1, 5) {
		s.Append(r)
	}
	if err := s.Clear("w"); err != nil { // nothing written yet
		t.Fatal(err)
	}
	s.Close()
	s = openMem(t, m, o)
	if n := s.LastSeq("w"); n != 5 {
		t.Fatalf("after reopen the numbering is %d, want 5", n)
	}
	for _, r := range numbered("w", 6, 10) {
		s.Append(r)
	}
	if err := s.Clear("w"); err != nil { // an empty segment numbered 6 is open, the lines queued
		t.Fatal(err)
	}
	s.Close()
	s = openMem(t, m, o)
	if n := s.Append(txt("w", "next")); n != 11 {
		t.Fatalf("got %d, want 11", n)
	}
}
