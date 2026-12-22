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
		"bad only":      "---\ntitle: x\nsection: s\nonly: pc\n---\n# x\n",
		"bad only list": "---\ntitle: x\nsection: s\nonly: gui, pc\n---\n# x\n",
		"empty only":    "---\ntitle: x\nsection: s\nonly: ,\n---\n# x\n",
		"bad since":     "---\ntitle: x\nsection: s\nsince: wpmu\n---\n# x\n",
		"bad client":    "---\ntitle: x\nsection: s\nsince: tf 1.0\n---\n# x\n",
		"bad version":   "---\ntitle: x\nsection: s\nuntil: wpmu one\n---\n# x\n",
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

// four front ends: only: lists, a block for each, per-client and all-front-ends indexes, name sharing
func fourFixture() fstest.MapFS {
	return fstest.MapFS{
		"topics/all.md":  {Data: []byte("---\ntitle: All\nsection: s\ntopics: all\n---\n# All\n\nBoth.\n<!-- tui -->\nT.\n<!-- gui -->\nG.\n<!-- web -->\nW.\n<!-- mobile -->\nM.\n<!-- end -->\nAfter.\n")},
		"topics/t.md":    {Data: []byte("---\ntitle: Tonly\nsection: s\nonly: tui\n---\n# Tonly\n\nx\n")},
		"topics/g.md":    {Data: []byte("---\ntitle: Gonly\nsection: s\nonly: gui\n---\n# Gonly\n\nx\n")},
		"topics/w.md":    {Data: []byte("---\ntitle: Wonly\nsection: s\nonly: web\n---\n# Wonly\n\nx\n")},
		"topics/m.md":    {Data: []byte("---\ntitle: Monly\nsection: s\nonly: mobile\n---\n# Monly\n\nx\n")},
		"topics/gw.md":   {Data: []byte("---\ntitle: GWonly\nsection: s\nonly: web, GUI\n---\n# GWonly\n\nx\n")},
		"topics/rg.md":   {Data: []byte("---\ntitle: Restart g\nsection: s\ntopics: /restart\nonly: gui, web\n---\n# Restart g\n\nx\n")},
		"topics/rt.md":   {Data: []byte("---\ntitle: Restart t\nsection: s\ntopics: /restart\nonly: tui\n---\n# Restart t\n\nx\n")},
		"topics/rm.md":   {Data: []byte("---\ntitle: Restart m\nsection: s\ntopics: /restart\nonly: mobile\n---\n# Restart m\n\nx\n")},
		"topics/webv.md": {Data: []byte("---\ntitle: Webv\nsection: s\nsince: waypointmu-web 0.3.0, waypointmu-mobile 0.1.0\n---\n# Webv\n\nx\n")},
	}
}

func TestFourFrontEnds(t *testing.T) {
	for _, c := range []struct {
		cl     Client
		fe     string
		shown  []string
		hidden []string
		block  string
	}{
		{Client{Name: ClientWpmu}, FrontEndTUI, []string{"all", "tonly", "restart t"}, []string{"gonly", "wonly", "monly", "gwonly", "restart g", "restart m"}, "T."},
		{Client{Name: ClientGUI}, FrontEndGUI, []string{"all", "gonly", "gwonly", "restart g"}, []string{"tonly", "wonly", "monly", "restart t", "restart m"}, "G."},
		{Client{Name: ClientWeb}, FrontEndWeb, []string{"all", "wonly", "gwonly", "restart g"}, []string{"tonly", "gonly", "monly", "restart t", "restart m"}, "W."},
		{Client{Name: ClientMobile}, FrontEndMobile, []string{"all", "monly", "restart m"}, []string{"tonly", "gonly", "wonly", "gwonly", "restart g", "restart t"}, "M."},
	} {
		if c.cl.FrontEnd() != c.fe {
			t.Errorf("%s is %q", c.cl.Name, c.cl.FrontEnd())
		}
		ix, err := ParseFor(c.cl, fourFixture())
		if err != nil {
			t.Fatalf("%s: %v", c.cl.Name, err)
		}
		for _, n := range c.shown {
			if _, ok := ix.Lookup(n); !ok {
				t.Errorf("%s: %s missing", c.cl.Name, n)
			}
		}
		for _, n := range c.hidden {
			if _, ok := ix.Lookup(n); ok {
				t.Errorf("%s: %s shown", c.cl.Name, n)
			}
		}
		a, _ := ix.Lookup("all")
		for _, m := range []string{"T.", "G.", "W.", "M."} {
			if has := strings.Contains(a.Body, m); has != (m == c.block) {
				t.Errorf("%s: block %s shown=%v: %q", c.cl.Name, m, has, a.Body)
			}
		}
		if !strings.Contains(a.Body, "Both.") || !strings.Contains(a.Body, "After.") || strings.Contains(a.Body, "<!--") {
			t.Errorf("%s: %q", c.cl.Name, a.Body)
		}
	}
	// a version window is per client name
	for cl, want := range map[Client]bool{{Name: ClientWeb, Version: "0.2.9"}: false, {Name: ClientWeb, Version: "0.3.0"}: true,
		{Name: ClientMobile, Version: "0.1.0"}: true, {Name: ClientGUI, Version: "0.0.1"}: true} {
		ix, _ := ParseFor(cl, fourFixture())
		if _, ok := ix.Lookup("webv"); ok != want {
			t.Errorf("%+v: webv shown=%v", cl, ok)
		}
	}
	// the all-front-ends index holds every topic and keeps the markers
	all, err := Parse(fourFixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Topics) != 10 {
		t.Errorf("%d topics", len(all.Topics))
	}
	if g, _ := all.Lookup("gwonly"); g.Only != "gui,web" {
		t.Errorf("only list kept as %q", g.Only)
	}
	// two topics for the same front end with one name, also through a list, are an error in that client's index
	clash := fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: A\nsection: s\ntopics: shared\nonly: gui, web\n---\n# A\nx\n")},
		"topics/b.md": {Data: []byte("---\ntitle: B\nsection: s\ntopics: shared\nonly: web\n---\n# B\nx\n")},
	}
	if _, err := ParseFor(Client{Name: ClientWeb}, clash); err == nil {
		t.Error("a name clash on the web accepted")
	}
	if _, err := ParseFor(Client{Name: ClientGUI}, clash); err != nil {
		t.Errorf("the gui sees only one of them: %v", err)
	}
	if _, err := Parse(fstest.MapFS{"topics/a.md": clash["topics/a.md"], "topics/c.md": {Data: []byte("---\ntitle: C\nsection: s\ntopics: shared\nonly: gui, web\n---\n# C\nx\n")}}); err == nil {
		t.Error("two identical lists with one name accepted")
	}
	if _, err := ParseFor(Client{Name: "waypointmu-desktop"}, fourFixture()); err == nil {
		t.Error("an unknown client accepted")
	}
	if _, err := Parse(fstest.MapFS{"topics/a.md": {Data: []byte("---\ntitle: x\nsection: s\nsince: waypointmu-ios 1.0\n---\n# x\n")}}); err == nil {
		t.Error("an unknown client in since: accepted")
	}
}

func TestFourFrontEndBlocks(t *testing.T) {
	body := "a\n<!-- Web -->\nw\n<!-- mobile -->\nm\n<!-- end -->\nz"
	if got := checkBlocks(body); got != "" {
		t.Error(got)
	}
	for fe, want := range map[string]string{FrontEndWeb: "a\nw\nz", FrontEndMobile: "a\nm\nz", FrontEndGUI: "a\nz", FrontEndTUI: "a\nz", "": "a\nw\nm\nz"} {
		if got := FilterBody(body, fe); got != want {
			t.Errorf("%q: %q, want %q", fe, got, want)
		}
	}
	if got := checkBlocks("a\n<!-- mobile -->\nm\n"); !strings.Contains(got, "mobile") || !strings.Contains(got, "not closed") {
		t.Errorf("unclosed: %q", got)
	}
	if got := checkBlocks("a\n<!-- ios -->\n"); !strings.Contains(got, "not a front-end marker") {
		t.Errorf("unknown: %q", got)
	}
	ix, err := Parse(fstest.MapFS{"topics/a.md": {Data: []byte("---\ntitle: x\nsection: s\n---\n# x\n<!-- web -->\nw\n")}})
	if err != nil {
		t.Fatal(err)
	}
	if errs := ix.Validate(); !strings.Contains(strings.Join(errs, "\n"), "not closed") {
		t.Errorf("an unclosed web block passes Validate: %v", errs)
	}
}

func TestTopicsThatWebLosesFromGui(t *testing.T) {
	ix, err := Parse(fourFixture())
	if err != nil {
		t.Fatal(err)
	}
	onlyGui, blocks := TopicsThatWebLosesFromGui(ix)
	if strings.Join(onlyGui, ",") != "g" || len(blocks) != 0 {
		t.Errorf("only gui %v, blocks %v", onlyGui, blocks)
	}
	ix, _ = Parse(fstest.MapFS{"topics/b.md": {Data: []byte("---\ntitle: B\nsection: s\n---\n# B\n<!-- gui -->\ng\n<!-- end -->\n")}})
	if _, blocks := TopicsThatWebLosesFromGui(ix); len(blocks) != 1 {
		t.Errorf("blocks %v", blocks)
	}
}

func TestWikiNotesForWebAndMobile(t *testing.T) {
	ix, err := Parse(fourFixture())
	if err != nil {
		t.Skip(err) // the fixture's shared /restart name is for the per-client indexes
	}
	pages, err := ix.WikiPages()
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"Wonly.md": "> *Web client only.*", "Monly.md": "> *Mobile client only.*", "GWonly.md": "the desktop client and the web client only", "Gonly.md": "", "All.md": ""} {
		p, ok := pages[file]
		if !ok {
			t.Errorf("%s missing: %v", file, ix.Names())
			continue
		}
		if want == "" && strings.HasPrefix(p, ">") || want != "" && !strings.Contains(p, want) {
			t.Errorf("%s: %q", file, p)
		}
	}
}
