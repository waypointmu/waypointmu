// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSharedTopicsParseAndEveryLinkResolves(t *testing.T) {
	ix, err := Shared()
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Topics) < 100 {
		t.Fatalf("only %d topics", len(ix.Topics))
	}
	if errs := ix.Validate(); len(errs) > 0 {
		t.Fatal(strings.Join(errs, "\n"))
	}
	for _, tp := range ix.Topics {
		if got, ok := ix.Lookup(tp.Title); !ok || got != tp {
			t.Errorf("%s: not found by its title %q", tp.File, tp.Title)
		}
		if got, ok := ix.Lookup(tp.CanonicalName()); !ok || got != tp {
			t.Errorf("%s: not found by its canonical name %q", tp.File, tp.CanonicalName())
		}
		if got, ok := ix.Lookup(ix.HelpName(tp)); !ok || got != tp {
			t.Errorf("%s: /help %s finds %v", tp.File, ix.HelpName(tp), got.File)
		}
		if sectionRank(tp.Section) == len(SectionOrder) {
			t.Errorf("%s: section %q is not in SectionOrder", tp.File, tp.Section)
		}
	}
}

// The topics folder holds topics only: everything in it is embedded and copied into the desktop client.
func TestTopicsFolderHoldsOnlyTopics(t *testing.T) {
	ents, err := fs.ReadDir(Files(), "topics")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			t.Errorf("topics/%s is not a topic file", e.Name())
		}
	}
}

// forbidden is what the shared topics must not contain: the clients' content guards (the GUI's build fails on these too) and author
// credit for TinyFugue, which belongs only in the copyright notice the tf-lib library carries.
var forbidden = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`\b(?:docs|pkg|internal|frontend|cmd|testdata|scripts)/[\w.-]`), "repository path"},
	{regexp.MustCompile(`(?i)\b[\w-]+\.(?:go|ts|tsx|mjs|jsx)\b`), "source file name"},
	{regexp.MustCompile(`(?i)\b[\w-]+\.md\b`), "markdown file name"},
	{regexp.MustCompile(`\bREADME\b`), "README"},
	{regexp.MustCompile(`\bADRs?\b`), "ADR"},
	{regexp.MustCompile(`(?i)bug-for-bug|not implemented|clean-room|\boracle\b|\bHost interface\b|\bgoroutine|\bndjson\b|\bsee the source\b`), "jargon the help avoids"},
	{regexp.MustCompile(`(?i)ken\s*keys|hawkeye|kkeys`), "author credit (only the tf-lib copyright notice names TinyFugue's author)"},
	{regexp.MustCompile(`(?m)^TODO$`), "an unwritten stub"},
	{regexp.MustCompile(`(?i)tf-help|/help tf\b`), "a pointer to TinyFugue's manual"},
}

var urlRe = regexp.MustCompile(`https?://[^\s)>\]]+`)

func TestSharedTopicsAvoidForbiddenText(t *testing.T) {
	ix, err := Shared()
	if err != nil {
		t.Fatal(err)
	}
	for _, tp := range ix.Topics {
		body := urlRe.ReplaceAllString(tp.Body, " ")
		for i, line := range strings.Split(body, "\n") {
			for _, f := range forbidden {
				if m := f.re.FindString(line); m != "" {
					t.Errorf("%s line %d: %s %q", tp.File, i+1, f.what, m)
				}
			}
		}
	}
}

// Code blocks stay under 72 columns: the terminal does not re-wrap them.
func TestSharedTopicsCodeBlocksAreNarrow(t *testing.T) {
	ix, _ := Shared()
	for _, tp := range ix.Topics {
		in := false
		for i, l := range strings.Split(tp.Body, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "```") {
				in = !in
				continue
			}
			if in && len([]rune(l)) > 72 {
				t.Errorf("%s line %d: code line of %d columns", tp.File, i+1, len([]rune(l)))
			}
		}
	}
}

func TestEveryTFManualTopicHasOneOfOurs(t *testing.T) {
	ix, err := Shared()
	if err != nil {
		t.Fatal(err)
	}
	names := TFManualNames()
	if len(names) < 500 {
		t.Fatalf("%d names", len(names))
	}
	for _, n := range names {
		if _, ok := ix.Lookup(n); ok {
			continue
		}
		if slices.Contains(ClientTopics, strings.ToLower(n)) {
			continue
		}
		t.Errorf("TinyFugue manual topic %q has no topic here", n)
	}
}

func TestParseRejectsBadFrontMatterAndDuplicateNames(t *testing.T) {
	bad := map[string]string{
		"no front matter": "# x\n",
		"unclosed":        "---\ntitle: x\n# x\n",
		"no title":        "---\nsection: s\n---\n# x\n",
		"no section":      "---\ntitle: x\n---\n# x\n",
		"unknown key":     "---\ntitle: x\nsection: s\ncolour: red\n---\n# x\n",
		"bad order":       "---\ntitle: x\nsection: s\norder: first\n---\n# x\n",
	}
	for name, src := range bad {
		if _, err := Parse(fstest.MapFS{"topics/a.md": {Data: []byte(src)}}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	dup := fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: A\nsection: s\ntopics: shared\n---\n# A\nx\n")},
		"topics/b.md": {Data: []byte("---\ntitle: B\nsection: s\ntopics: shared\n---\n# B\nx\n")},
	}
	if _, err := Parse(dup); err == nil {
		t.Error("two topics with the same name accepted")
	}
}

func TestClientTopicsJoinAndOverride(t *testing.T) {
	shared := fstest.MapFS{
		"topics/a.md":    {Data: []byte("---\ntitle: Alpha\nsection: s\ntopics: alpha\n---\n# Alpha\nSee [[keys]].\n")},
		"topics/over.md": {Data: []byte("---\ntitle: Shared over\nsection: s\ntopics: over-shared\n---\n# Shared over\nx\n")},
	}
	client := fstest.MapFS{
		"topics/k.md":    {Data: []byte("---\ntitle: Keys here\nsection: s\ntopics: keys\n---\n# Keys here\nx\n")},
		"topics/over.md": {Data: []byte("---\ntitle: Client over\nsection: s\n---\n# Client over\ny\n")},
	}
	ix, err := Parse(shared)
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Validate()) == 0 {
		t.Error("a link to a client topic resolved without the client")
	}
	ix.External = ClientTopics
	if errs := ix.Validate(); len(errs) != 0 {
		t.Errorf("client topic names are not accepted: %v", errs)
	}
	both, err := Parse(shared, client)
	if err != nil {
		t.Fatal(err)
	}
	if errs := both.Validate(); len(errs) != 0 {
		t.Error(errs)
	}
	if o, ok := both.Lookup("over"); !ok || o.Title != "Client over" {
		t.Errorf("the client's topic does not replace the shared one: %+v", o)
	}
	if _, ok := both.Lookup("over-shared"); ok {
		t.Error("the replaced topic's names still answer")
	}
	if len(both.Topics) != 3 {
		t.Errorf("%d topics", len(both.Topics))
	}
}

func TestLookupForgivesSlashParensCaseAndUnderscores(t *testing.T) {
	ix, err := Parse(fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: /def\nsection: s\ntopics: /def, /lua_reload\n---\n# /def\nx\n")},
		"topics/b.md": {Data: []byte("---\ntitle: String functions\nsection: s\ntopics: strlen()\n---\n# String functions\nx\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"def", "/def", "DEF", "/DEF ", "lua_reload", "/lua_reload", "strlen", "strlen()", "/strlen", "string functions", "string-functions"} {
		if _, ok := ix.Lookup(n); !ok {
			t.Errorf("%q not found", n)
		}
	}
	if _, ok := ix.Lookup("nosuchthing"); ok {
		t.Error("found a topic that does not exist")
	}
	d, _ := ix.Lookup("def")
	if ix.HelpName(d) != "def" {
		t.Errorf("help name %q", ix.HelpName(d))
	}
}

func TestSearchRanksNamesFirst(t *testing.T) {
	ix, err := Parse(fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: Triggers\nsection: s\ntopics: triggers\n---\n# Triggers\nA trigger matches a line.\n")},
		"topics/b.md": {Data: []byte("---\ntitle: Hooks\nsection: s\n---\n# Hooks\nUnlike a trigger, a hook fires on an event.\n")},
		"topics/c.md": {Data: []byte("---\ntitle: Other\nsection: s\n---\n# Other\nnothing\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := ix.Search("trigger")
	if len(h) != 2 || h[0].Topic.File != "a" {
		t.Fatalf("hits %+v", h)
	}
	if len(ix.Search("trigger event")) != 1 {
		t.Error("every word must match")
	}
}

func TestRenderTextLinksListsTablesAndCode(t *testing.T) {
	ix, err := Parse(fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: Alpha page\ntopics: alpha\nsection: s\n---\n# Alpha page\n\nSee [[Beta page]] and [[the other one|beta]], a **bold** `code` word and [docs](https://example.org/x).\n\n* first item that is long enough to wrap around the narrow test width of forty characters\n* second\n\n1. one\n2. two\n\n| k | v |\n|---|---|\n| a | b |\n\n```\nverbatim   spacing\n```\n")},
		"topics/b.md": {Data: []byte("---\ntitle: Beta page\ntopics: beta\nsection: s\n---\n# Beta page\n\nx\n")},
		"topics/c.md": {Data: []byte("---\ntitle: /cmd\ntopics: /cmd\nsection: s\n---\n# /cmd\n\nSee [[/cmd]].\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := ix.Lookup("alpha")
	txt := strings.Join(ix.RenderText(a, 40), "\n")
	for _, want := range []string{
		"Alpha page\n",
		"  - first item that is long enough to",
		"    wrap around",
		"  1. one",
		"  k  v\n",
		"  a  b",
		"    verbatim   spacing",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}
	flat := strings.Join(strings.Fields(txt), " ")
	for _, want := range []string{"Beta page (/help beta)", "the other one (/help beta)", "a bold code word", "docs <https://example.org/x>"} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}
	for line := range strings.SplitSeq(txt, "\n") {
		if len([]rune(line)) > 40+4 {
			t.Errorf("line wider than the window: %q", line)
		}
	}
	c, _ := ix.Lookup("cmd")
	if got := strings.Join(ix.RenderText(c, 60), " "); !strings.Contains(got, "/cmd (/help cmd)") {
		t.Errorf("command link: %q", got)
	}
}

func TestWikiPagesRewriteLinksAndSkipHelpOnlyTopics(t *testing.T) {
	ix, err := Parse(fstest.MapFS{
		"topics/a.md":   {Data: []byte("---\ntitle: Alpha page\ntopics: alpha\nsection: One\n---\n# Alpha page\n\nSee [[beta]], [[with text|Beta page]], [[Hidden]], [[/def]].\n")},
		"topics/b.md":   {Data: []byte("---\ntitle: Beta page\ntopics: beta\nsection: One\n---\n# Beta page\n\nx\n")},
		"topics/d.md":   {Data: []byte("---\ntitle: /def\nsection: One\n---\n# /def\n\nx\n")},
		"topics/hid.md": {Data: []byte("---\ntitle: Hidden\nsection: Two\nwiki: no\n---\n# Hidden\n\nx\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	pages, err := ix.WikiPages()
	if err != nil {
		t.Fatal(err)
	}
	a := pages["Alpha-page.md"]
	for _, want := range []string{"[[Beta page|Beta-page]]", "[[with text|Beta-page]]", "Hidden", "[[/def|Command-def]]"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %q", want, a)
		}
	}
	if _, ok := pages["Command-def.md"]; !ok {
		t.Error("no Command-def page")
	}
	if strings.Contains(a, "# Alpha page") {
		t.Error("the first heading duplicates the wiki page title")
	}
	if _, ok := pages["Hidden.md"]; ok {
		t.Error("a wiki: no topic was published")
	}
}
