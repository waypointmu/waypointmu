// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

func openOS(t testing.TB, dir string, o Options) *Store {
	t.Helper()
	s, err := Open(dir, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func openMem(t testing.TB, m *MemFS, o Options) *Store {
	t.Helper()
	s, err := OpenFS(m, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func txt(world, text string) Record {
	return Record{World: world, Spans: []line.Span{{Text: text}}}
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

func seqsOf(rs []Record) []uint64 {
	var out []uint64
	for _, r := range rs {
		out = append(out, r.Seq)
	}
	return out
}

func textsOf(rs []Record) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Text())
	}
	return out
}

// dirBytes is every byte of every file under dir (for "this text is nowhere on disk" checks).
func dirBytes(t testing.TB, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			d, _ := os.ReadFile(p)
			b.Write(d)
		}
		return nil
	})
	return b.String()
}

func memBytes(m *MemFS) string {
	var b strings.Builder
	for _, f := range m.Files() {
		d, _ := m.ReadFile(f)
		b.Write(d)
	}
	return b.String()
}

func numbered(world string, from, to int) []Record {
	var out []Record
	for i := from; i <= to; i++ {
		out = append(out, txt(world, fmt.Sprint("line ", i)))
	}
	return out
}

// small options that force sealing and disk reads.
func smallOpts() Options {
	return Options{SegmentBytes: 1500, RingLines: 40}
}

func fixedNow(t time.Time) func() time.Time { return func() time.Time { return t } }

var fixedBase = time.UnixMicro(1796345751000000)

const timeStep = time.Millisecond
