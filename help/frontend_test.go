// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func fixture() fstest.MapFS {
	return fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: Alpha\nsection: s\ntopics: alpha, newbie\n---\n# Alpha\n\nBoth.\n<!-- tui -->\nPress Ctrl-O.\n<!-- gui -->\nUse the Window menu.\n<!-- end -->\nBoth again.\n")},
		"topics/t.md": {Data: []byte("---\ntitle: Terminal start\nsection: s\ntopics: newbie, tstart\nonly: tui\n---\n# Terminal start\n\nx\n")},
		"topics/g.md": {Data: []byte("---\ntitle: Dialogs\nsection: s\nonly: gui\n---\n# Dialogs\n\nx\n")},
		"topics/n.md": {Data: []byte("---\ntitle: /newcmd\nsection: s\nsince: wpmu 0.2.0\n---\n# /newcmd\n\nx\n")},
		"topics/o.md": {Data: []byte("---\ntitle: /oldcmd\nsection: s\nuntil: wpmu 0.2.0, waypointmu-client 1.0\n---\n# /oldcmd\n\nx\n")},
	}
}

func TestFrontEndsAndVersionsFilterTopics(t *testing.T) {
	cases := []struct {
		cl            Client
		want, notWant []string
		newbie, text  string
	}{
		{Client{}, []string{"alpha", "tstart", "dialogs", "newcmd", "oldcmd"}, nil, "t", "Press Ctrl-O."},
		{Client{Name: ClientWpmu, Version: "0.1.9"}, []string{"alpha", "tstart", "oldcmd"}, []string{"dialogs", "newcmd"}, "t", "Press Ctrl-O."},
		{Client{Name: ClientWpmu, Version: "0.2.0"}, []string{"newcmd"}, []string{"oldcmd"}, "t", "Press Ctrl-O."},
		{Client{Name: ClientWpmu, Version: "dev"}, []string{"newcmd", "oldcmd"}, nil, "t", "Press Ctrl-O."},
		{Client{Name: ClientGUI, Version: "0.9"}, []string{"alpha", "dialogs", "newcmd", "oldcmd"}, []string{"tstart"}, "a", "Use the Window menu."},
	}
	for _, c := range cases {
		ix, err := ParseFor(c.cl, fixture())
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range c.want {
			if _, ok := ix.Lookup(n); !ok {
				t.Errorf("%+v: %s missing", c.cl, n)
			}
		}
		for _, n := range c.notWant {
			if _, ok := ix.Lookup(n); ok {
				t.Errorf("%+v: %s shown", c.cl, n)
			}
		}
		if n, _ := ix.Lookup("newbie"); n == nil || n.File != c.newbie {
			t.Errorf("%+v: newbie is %v", c.cl, n)
		}
		a, _ := ix.Lookup("alpha")
		if !strings.Contains(a.Body, c.text) || strings.Contains(a.Body, "<!--") && c.cl.Name != "" {
			t.Errorf("%+v: body %q", c.cl, a.Body)
		}
		if c.cl.Name != "" && strings.Count(a.Body, "Both") != 2 {
			t.Errorf("%+v: shared text lost: %q", c.cl, a.Body)
		}
	}
	if _, err := ParseFor(Client{Name: "other"}, fixture()); err == nil {
		t.Error("an unknown client accepted")
	}
	for name, src := range map[string]string{
		"bad only":    "---\ntitle: x\nsection: s\nonly: web\n---\n# x\n",
		"bad since":   "---\ntitle: x\nsection: s\nsince: wpmu\n---\n# x\n",
		"bad client":  "---\ntitle: x\nsection: s\nsince: tf 1.0\n---\n# x\n",
		"bad version": "---\ntitle: x\nsection: s\nuntil: wpmu one\n---\n# x\n",
	} {
		if _, err := Parse(fstest.MapFS{"topics/a.md": {Data: []byte(src)}}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for body, want := range map[string]string{
		"# x\n<!-- tui -->\na\n":             "not closed",
		"# x\n<!-- end -->\n":                "no block open",
		"# x\n<!-- a note -->\n":             "not a front-end marker",
		"# x\n<!-- gui -->\na\n<!-- end -->": "",
	} {
		if got := checkBlocks(body); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%q: %q", body, got)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"0.0.3", "0.0.3", 0}, {"0.1", "0.0.9", 1}, {"1.0", "1.0.0", 0}, {"v0.2.0-alpha3", "0.2.0", 0}, {"0.10.0", "0.9.0", 1}, {"dev", "9.9", 1}} {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s vs %s: %d", c.a, c.b, got)
		}
	}
}

func TestTerminalPagesPutSyntaxFirstAndSplit(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntitle: /long\nsection: s\n---\n# /long\n\nWhat it does.\n\n## Usage\n\n```\n/long [-x] arg\n```\n\n## Details\n\n")
	for i := range 40 {
		b.WriteString("Paragraph " + strings.Repeat("word ", i%5+1) + "\n\n")
	}
	b.WriteString("## Options\n\n| a | b \\| c |\n|---|---|\n| -x | " + strings.Repeat("long text ", 12) + "|\n")
	ix, err := Parse(fstest.MapFS{"topics/l.md": {Data: []byte(b.String())}})
	if err != nil {
		t.Fatal(err)
	}
	tp, _ := ix.Lookup("long")
	pages := ix.Pages(tp, 60, 12)
	if len(pages) < 4 {
		t.Fatalf("%d pages", len(pages))
	}
	if got := pages[0].Lines; got[0] != "/long" || strings.TrimSpace(got[2]) != "/long [-x] arg" || strings.Contains(strings.Join(got, "\n"), "Usage") {
		t.Errorf("first page: %q", got)
	}
	for _, p := range pages {
		if len(p.Lines) > 12 {
			t.Errorf("page %d: %d lines", p.N, len(p.Lines))
		}
		if p.N > 1 && p.Lines[0] != "/long  (page "+strconv.Itoa(p.N)+" of "+strconv.Itoa(len(pages))+")" {
			t.Errorf("page %d header %q", p.N, p.Lines[0])
		}
	}
	last := strings.Join(pages[len(pages)-1].Lines, "\n")
	if !strings.Contains(last, "Options") || !strings.Contains(last, "-x  long text") {
		t.Errorf("the heading stays with its table, and a wide two-column table hangs:\n%s", last)
	}
	if got := splitRow(`| a \| b | c |`); len(got) != 2 || got[0] != "a | b" {
		t.Errorf("escaped pipe: %q", got)
	}
	if _, n, ok := ix.LookupPage("long3"); !ok || n != 3 {
		t.Error("long3")
	}
	if p, ok := ix.TerminalPage("/long2", 78, 12); !ok || p.N != 2 {
		t.Error("/long2")
	}
	if _, ok := ix.TerminalPage("long99", 78, 12); ok {
		t.Error("a page past the end")
	}
}
