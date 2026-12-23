// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package bufstore

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/store"
)

func open(t *testing.T, path string, o Options) *Store {
	t.Helper()
	s, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func richSpans() []line.Span {
	return []line.Span{
		{Text: "ORANGE24", Fg: line.RGBColor(0xff6400), Bg: line.RGBColor(0x000010), Attr: line.Bold | line.Italic | line.Overline},
		{Text: " plain "},
		{Text: "pal", Fg: line.IndexColor(201), Attr: line.Underline | line.Hidden | line.Strike | line.Blink | line.Reverse | line.Dim},
		{Text: "go north", Attr: line.Underline, Tags: []string{"mxp:send"}, Link: &line.Link{Kind: line.LinkSend, Action: "north",
			Hrefs: []string{"north", "look north"}, Hints: []string{"Go", "Look"}, Hint: "walk", Expire: "exits", Source: "mxp"}},
		{Text: "site", Link: &line.Link{Kind: line.LinkURL, URL: "https://example.com/a?b=c", Source: "osc8"}},
		{Text: "", Fg: line.IndexColor(0)},
	}
}

// Every line comes back exactly as it went in: the span model byte for byte (colours, attributes,
// links, tags), kind, gag, raw spans, author, time to the microsecond.
func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path, Options{})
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
	s2 := open(t, path, Options{})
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
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the buffer file is not private: %v", err)
	}
	raw, _ := os.ReadFile(path)
	wal, _ := os.ReadFile(path + "-wal")
	if strings.Contains(string(raw)+string(wal), "hunter2") {
		t.Fatal("a private line reached the file")
	}
	if n := s2.Append(Record{World: "w", Spans: []line.Span{{Text: "next"}}}); n != uint64(len(want)+1) {
		t.Fatalf("numbering after reopen: %d", n)
	}
}

func TestPagingAndExport(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), File), Options{})
	for i := 1; i <= 25; i++ {
		s.Append(Record{World: "w", Spans: []line.Span{{Text: fmt.Sprint("line ", i), Fg: line.RGBColor(0x123456)}}, Gagged: i == 5})
	}
	page, _ := s.Before("w", 21, 5)
	if len(page) != 5 || page[0].Seq != 16 || page[4].Seq != 20 {
		t.Fatalf("before: %v", seqs(page))
	}
	page, _ = s.After("w", 20, 100)
	if len(page) != 5 || page[0].Seq != 21 {
		t.Fatalf("after: %v", seqs(page))
	}
	var b strings.Builder
	n, err := s.Export(&b, "w", FormatANSI)
	if err != nil || n != 24 || !strings.Contains(b.String(), "\x1b[38;2;18;52;86mline 1\x1b[0m\n") || strings.Contains(b.String(), "line 5\x1b") {
		t.Fatalf("export %d %v:\n%q", n, err, b.String()[:80])
	}
	b.Reset()
	if n, _ := s.Export(&b, "w", FormatNDJSON); n != 25 || !strings.Contains(b.String(), `"kind":"game"`) {
		t.Fatalf("ndjson %d", n)
	}
	if err := s.Clear("w"); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Tail("w", 10); len(r) != 0 {
		t.Fatal("clear kept lines")
	}
	if n := s.Append(Record{World: "w"}); n != 26 {
		t.Fatalf("numbers are not reused after a clear: %d", n)
	}
}

func seqs(rs []Record) []uint64 {
	var out []uint64
	for _, r := range rs {
		out = append(out, r.Seq)
	}
	return out
}

// The buffer stays within its bounds: lines per world, then bytes in all (oldest lines first).
func TestSizeCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path, Options{MaxLines: 100, MaxInputs: 5})
	for i := 1; i <= 350; i++ {
		s.Append(Record{World: "w", Spans: []line.Span{{Text: fmt.Sprint("w ", i)}}})
		s.AddInput("w", fmt.Sprint("in ", i), false)
	}
	got, _ := s.Tail("w", 1000)
	if len(got) != 100 || got[0].Seq != 251 || got[99].Seq != 350 {
		t.Fatalf("line cap: %d lines from %d", len(got), got[0].Seq)
	}
	if ins, _ := s.Inputs("w", 100); len(ins) != 5 || ins[4] != "in 350" {
		t.Fatalf("input cap %q", ins)
	}
	s.Close()

	s = open(t, path, Options{MaxLines: 100000, MaxBytes: 20000})
	base := time.Now()
	for i := range 2000 {
		w := []string{"a", "b"}[i%2]
		s.Append(Record{World: w, Time: base.Add(time.Duration(i) * time.Millisecond), Spans: []line.Span{{Text: fmt.Sprintf("%s %d %x", w, i, i*7919)}}})
		if i%100 == 0 {
			s.Flush()
		}
	}
	st, total, err := s.Status()
	if err != nil {
		t.Fatal(err)
	}
	if total > 20000 || total < 15000 {
		t.Fatalf("byte cap: %d bytes stored", total)
	}
	a, _ := s.Tail("a", 1)
	b, _ := s.Tail("b", 1)
	if len(a) != 1 || a[0].Seq != 1000 || len(b) != 1 || b[0].Seq != 1000 {
		t.Fatal("the newest lines were dropped")
	}
	old, _ := s.After("a", 0, 1)
	if old[0].Seq < 500 {
		t.Fatalf("the oldest lines were kept (%d), status %+v", old[0].Seq, st)
	}
}

// A process killed while it writes leaves a file that opens, passes SQLite's integrity check and
// holds a gapless prefix of what was appended.
func TestCrashSafety(t *testing.T) {
	if os.Getenv("BUFSTORE_CRASH_CHILD") != "" {
		crashChild(os.Getenv("BUFSTORE_CRASH_CHILD"))
		return
	}
	path := filepath.Join(t.TempDir(), File)
	for round := range 3 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrashSafety$")
		cmd.Env = append(os.Environ(), "BUFSTORE_CRASH_CHILD="+path)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(out)
		for sc.Scan() && sc.Text() != "writing" {
		}
		time.Sleep(time.Duration(30+round*40) * time.Millisecond) // mid-batch, mid-commit: anywhere
		cmd.Process.Kill()
		cmd.Wait()

		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_, rows, err := store.QueryAll(db, `PRAGMA integrity_check`)
		db.Close()
		if err != nil || len(rows) != 1 || asString(rows[0][0]) != "ok" {
			t.Fatalf("integrity after a kill: %v %v", rows, err)
		}
		s, err := Open(path, Options{})
		if err != nil {
			t.Fatalf("reopen after a kill: %v", err)
		}
		recs, err := s.After("w", 0, 1<<30)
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
		s.Close()
		os.Remove(path) // each round starts afresh
		os.Remove(path + "-wal")
		os.Remove(path + "-shm")
	}
}

func crashChild(path string) {
	s, err := Open(path, Options{FlushEvery: 5 * time.Millisecond, BatchMax: 64, Exclusive: true})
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

// Exclusive: a second process (here a second connection) is refused at once, and the file is free
// again after Close.
func TestExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	a, err := Open(path, Options{Exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	a.Append(Record{World: "w", Spans: []line.Span{{Text: "mine"}}})
	start := time.Now()
	if _, err := Open(path, Options{Exclusive: true}); err != ErrInUse {
		t.Fatalf("second open: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("the refusal waited")
	}
	a.Close()
	b, err := Open(path, Options{Exclusive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if r, _ := b.Tail("w", 1); len(r) != 1 || r[0].Text() != "mine" {
		t.Fatalf("after the first closed: %+v", r)
	}
}

// A world renamed while open keeps its buffer: lines, numbering, input history and marks move to
// the new name (also lines still queued), a stale buffer under the new name is forgotten, and the
// rename survives a reopen.
func TestRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path, Options{FlushEvery: time.Hour})
	txt := func(x string) Record { return Record{World: "old", Spans: []line.Span{{Text: x}}} }
	s.Append(txt("one"))
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s.Append(txt("two")) // still queued at the rename
	s.AddInput("old", "say hi", false)
	s.SetMark("old", "unread:phone", 2)
	s.Append(Record{World: "new", Spans: []line.Span{{Text: "stale"}}})
	s.Flush()
	if err := s.Rename("old", "new"); err != nil {
		t.Fatal(err)
	}
	if n := s.Append(Record{World: "new", Spans: []line.Span{{Text: "three"}}}); n != 3 {
		t.Fatalf("numbering after rename: %d", n)
	}
	if s.LastSeq("old") != 0 {
		t.Fatal("the old name kept a numbering")
	}
	s.Close()
	s2 := open(t, path, Options{})
	got, _ := s2.Tail("new", 10)
	var texts []string
	for _, r := range got {
		texts = append(texts, r.Text())
	}
	if !reflect.DeepEqual(texts, []string{"one", "two", "three"}) {
		t.Fatalf("renamed buffer %q", texts)
	}
	if old, _ := s2.Tail("old", 10); len(old) != 0 {
		t.Fatalf("old name still has %d lines", len(old))
	}
	if m, _ := s2.Marks("new"); m["unread:phone"] != 2 {
		t.Fatalf("marks %v", m)
	}
	if ins, _ := s2.Inputs("new", 10); !reflect.DeepEqual(ins, []string{"say hi"}) {
		t.Fatalf("inputs %q", ins)
	}
	if err := s2.Rename("nosuch", "x"); err != nil {
		t.Fatal(err)
	}
}

// Forgetting one world (a world closed in the client) removes its lines, input history and marks,
// leaves every other world untouched, and survives a reopen: nothing comes back from the log. The
// file keeps its size (freed pages are reused, not returned); Clear("") empties every world.
func TestClearOneWorldLeavesOthersAndSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	s := open(t, path, Options{})
	for i := 1; i <= 30; i++ {
		s.Append(Record{World: "a", Spans: []line.Span{{Text: fmt.Sprint("a ", i)}}})
		s.Append(Record{World: "b", Spans: []line.Span{{Text: fmt.Sprint("b ", i)}}})
	}
	s.AddInput("a", "look", false)
	s.AddInput("b", "score", false)
	s.SetMark("a", "m", 3)
	s.SetMark("b", "m", 4)
	// lines still queued when the world is cleared must not land after it
	for i := 0; i < 50; i++ {
		s.Append(Record{World: "a", Spans: []line.Span{{Text: "late"}}})
	}
	if err := s.Clear("a"); err != nil {
		t.Fatal(err)
	}
	check := func(s *Store) {
		t.Helper()
		if r, _ := s.Tail("a", 1000); len(r) != 0 {
			t.Fatalf("a kept %d lines", len(r))
		}
		if in, _ := s.Inputs("a", 10); len(in) != 0 {
			t.Fatalf("a kept input %q", in)
		}
		if m, _ := s.Marks("a"); len(m) != 0 {
			t.Fatalf("a kept marks %v", m)
		}
		if r, _ := s.Tail("b", 1000); len(r) != 30 {
			t.Fatalf("b has %d lines", len(r))
		}
		if in, _ := s.Inputs("b", 10); len(in) != 1 {
			t.Fatalf("b input %q", in)
		}
		if m, _ := s.Marks("b"); m["m"] != 4 {
			t.Fatalf("b marks %v", m)
		}
	}
	check(s)
	s.Close()
	check(open(t, path, Options{}))
}
