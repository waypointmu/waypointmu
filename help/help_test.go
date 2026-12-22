// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// contentDir is the help package's files folder (topics/ and tf-manual-topics.txt): $WAYPOINTMU_HELP_DIR, else the waypointmu-libs
// checkout beside this repository. The content tests are skipped without it: the topics are not part of this module.
func contentDir(t *testing.T) string {
	t.Helper()
	d := os.Getenv("WAYPOINTMU_HELP_DIR")
	if d == "" {
		d = filepath.Join("..", "..", "waypointmu-libs", "help", "files")
	}
	if st, err := os.Stat(filepath.Join(d, "topics")); err != nil || !st.IsDir() {
		t.Skip("the help package is not here: set WAYPOINTMU_HELP_DIR to waypointmu-libs/help/files")
	}
	return d
}

// clients are the ways the content is parsed: everything, and each client's view.
var clients = []Client{{}, {Name: ClientWpmu}, {Name: ClientGUI}, {Name: ClientWeb}, {Name: ClientMobile}}

// content parses the help package for cl, with the client topics accepted as link targets.
func content(t *testing.T, cl Client) *Index {
	t.Helper()
	ix, err := ParseFor(cl, os.DirFS(contentDir(t)))
	if err != nil {
		t.Fatal(err)
	}
	ix.External = ClientTopics
	return ix
}

func TestSharedTopicsParseAndEveryLinkResolves(t *testing.T) {
	for _, cl := range clients {
		ix := content(t, cl)
		if len(ix.Topics) < 100 {
			t.Fatalf("%s: only %d topics", cl.Name, len(ix.Topics))
		}
		if errs := ix.Validate(); len(errs) > 0 {
			t.Fatalf("%s:\n%s", cl.Name, strings.Join(errs, "\n"))
		}
		if cl.Name != "" { // the all-front-ends index may hold two topics with one name (one per front end): names resolve per client
			checkNames(t, ix)
		}
	}
}

// Each client's view holds only its topics and its inline blocks.
func TestFrontEndContentDoesNotLeak(t *testing.T) {
	for _, cl := range clients[1:] {
		ix := content(t, cl)
		for _, tp := range ix.Topics {
			if !tp.ForFrontEnd(cl.FrontEnd()) {
				t.Errorf("%s: %s is only for %s", cl.Name, tp.File, tp.Only)
			}
			if strings.Contains(tp.Body, "<!--") {
				t.Errorf("%s: %s keeps a front-end marker", cl.Name, tp.File)
			}
		}
	}
	tui, gui := content(t, clients[1]), content(t, clients[2])
	if m, ok := tui.Lookup("help-main"); !ok || m.Only != FrontEndTUI {
		t.Error("wpmu has no contents page")
	}
	if _, ok := gui.Lookup("help-main"); ok {
		t.Error("the terminal contents page reached the WaypointMU Client")
	}
	if n, ok := gui.Lookup("newbie"); !ok || n.File != "intro" {
		t.Errorf("the WaypointMU Client's newbie is the welcome page: %v", n)
	}
}

// Every page of every topic fits a 24-line terminal, and every "(continued in /help x2)" name opens that page.
func TestTerminalPagesFitAndTheirNamesResolve(t *testing.T) {
	ix := content(t, clients[1])
	total := 0
	for _, tp := range ix.Topics {
		if tp.NoHelp {
			continue
		}
		pages := ix.Pages(tp, PageWidth, 0)
		total += len(pages)
		for _, p := range pages {
			if len(p.Lines) > PageHeight {
				t.Errorf("%s page %d: %d lines", tp.File, p.N, len(p.Lines))
			}
			for _, l := range p.Lines {
				if len([]rune(l)) > PageWidth && strings.ContainsRune(strings.TrimSpace(l), ' ') { // (a long address cannot be broken)
					t.Errorf("%s page %d: a line of %d columns: %q", tp.File, p.N, len([]rune(l)), l)
				}
			}
			name := ix.PageName(tp, p.N)
			if got, n, ok := ix.LookupPage(name); !ok || got != tp || n != p.N {
				t.Errorf("/help %s does not open page %d of %s", name, p.N, tp.File)
			}
			if p.N < p.Of && !strings.HasSuffix(p.Lines[len(p.Lines)-1], "(continued in /help "+ix.PageName(tp, p.N+1)+")") {
				t.Errorf("%s page %d ends %q", tp.File, p.N, p.Lines[len(p.Lines)-1])
			}
		}
	}
	t.Logf("%d topics, %d terminal pages", len(ix.Topics), total)
	for _, k := range []string{"help-main", "newbie"} {
		tp, _ := ix.Lookup(k)
		if n := len(ix.Pages(tp, PageWidth, 0)); n != 1 && k == "help-main" {
			t.Errorf("/help is %d pages", n)
		}
	}
	for kind := range IndexPages {
		p, ok := ix.TerminalPage(kind, PageWidth, 0)
		if !ok || len(p.Lines) > PageHeight {
			t.Errorf("/help %s: %v %d lines", kind, ok, len(p.Lines))
		}
		for n := 2; n <= p.Of; n++ {
			if q, ok := ix.TerminalPage(kind+strconv.Itoa(n), PageWidth, 0); !ok || q.N != n {
				t.Errorf("/help %s%d", kind, n)
			}
		}
	}
}

func checkNames(t *testing.T, ix *Index) {
	t.Helper()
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

// The topics folder holds topics only: the package is installed and read as it is.
func TestTopicsFolderHoldsOnlyTopics(t *testing.T) {
	ents, err := fs.ReadDir(os.DirFS(contentDir(t)), "topics")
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
	ix := content(t, Client{})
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
	ix := content(t, Client{})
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
	names, err := TFManualNames(os.DirFS(contentDir(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 500 {
		t.Fatalf("%d names", len(names))
	}
	for _, cl := range clients {
		ix := content(t, cl)
		for _, n := range names {
			if _, ok := ix.Lookup(n); ok {
				continue
			}
			if slices.Contains(ClientTopics, strings.ToLower(n)) {
				continue
			}
			t.Errorf("%s: TinyFugue manual topic %q has no topic here", cl.Name, n)
		}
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

func TestTopicsForDifferentFrontEndsMayShareAName(t *testing.T) {
	fsys := fstest.MapFS{
		"topics/t.md": {Data: []byte("---\ntitle: Restarting\nsection: s\ntopics: /restart\nonly: tui\n---\n# Restarting\nx\n")},
		"topics/g.md": {Data: []byte("---\ntitle: /restart\nsection: s\ntopics: /restart\nonly: gui\n---\n# /restart\nx\n")},
	}
	for _, c := range []struct {
		cl   Client
		want string
	}{{Client{Name: ClientWpmu, Version: "0.2.0"}, "t"}, {Client{Name: ClientGUI, Version: "0.9"}, "g"}} {
		ix, err := ParseFor(c.cl, fsys)
		if err != nil {
			t.Fatalf("%s: %v", c.cl.Name, err)
		}
		got, ok := ix.Lookup("/restart")
		if !ok || got.File != c.want {
			t.Errorf("%s: /restart is %v, want %s", c.cl.Name, got, c.want)
		}
	}
	if _, err := Parse(fsys); err != nil {
		t.Errorf("the all-front-ends index rejects it: %v", err)
	}
	// two topics for the SAME front end with one name are still an error
	same := fstest.MapFS{
		"topics/a.md": {Data: []byte("---\ntitle: A\nsection: s\ntopics: shared\nonly: tui\n---\n# A\nx\n")},
		"topics/b.md": {Data: []byte("---\ntitle: B\nsection: s\ntopics: shared\nonly: tui\n---\n# B\nx\n")},
	}
	if _, err := Parse(same); err == nil {
		t.Error("two tui topics with one name accepted")
	}
}

// TestWebMigrationList logs the topics the web client loses now that it no longer borrows the desktop's pages (see TopicsThatWebLosesFromGui).
func TestWebMigrationList(t *testing.T) {
	ix := content(t, Client{})
	onlyGui, blocks := TopicsThatWebLosesFromGui(ix)
	t.Logf("only: gui topics (%d): %s", len(onlyGui), strings.Join(onlyGui, " "))
	t.Logf("topics with a <!-- gui --> block and no web block (%d): %s", len(blocks), strings.Join(blocks, " "))
}
