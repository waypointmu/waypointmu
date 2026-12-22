// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package help is the code of WaypointMU's documentation: it reads the help package's topics (one Markdown file per topic), filters them
// for one client (its front end and version), looks names up, searches, renders them as text and as terminal pages, and makes wiki pages.
// The topics themselves are not here: they are the "help" library package of waypointmu-libs, installed beside the other libraries, so
// the help changes without a client release and nothing of it is compiled into a binary. A client parses the installed package's files
// together with a few topics of its own:
//
//	ix, err := help.ParseFor(help.Client{Name: help.ClientWpmu, Version: v}, os.DirFS(helpDir), clientTopics)
//
// A topic file starts with a small front matter block and then plain Markdown:
//
//	---
//	title: /def
//	topics: /def, def, define
//	section: Commands
//	order: 100
//	---
//	# /def
//	...
//
// Links to other topics are written [[Macros]] or [[how macros work|Macros]] (text first, then the target: a title, a file name or any
// name in topics:). The help package's README states the authoring rules; this module's README the design.
package help

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// TFManualFile is the file of the help package (beside its topics folder) that lists TinyFugue's manual topic names.
const TFManualFile = "tf-manual-topics.txt"

// TFManualNames lists every topic name of TinyFugue's manual (names only, from the help package's tf-manual-topics.txt in fsys). Each
// finds one of our topics, or is one of ClientTopics, which each client answers: /help answers everything it answered when it fell back to
// that manual.
func TFManualNames(fsys fs.FS) ([]string, error) {
	b, err := fs.ReadFile(fsys, TFManualFile)
	if err != nil {
		return nil, err
	}
	var out []string
	for l := range strings.SplitSeq(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out, nil
}

// ClientTopics are names the shared topics link to that each client provides with a topic of its own (its overview, its keys, how to
// install it). The shared topics may link to them; Parse with the client's topics must resolve them (Validate reports any that do not).
var ClientTopics = []string{"client", "keys", "install"}

// Topic is one documentation page.
type Topic struct {
	File    string            // the file name without .md; also a name the topic answers to
	Title   string            // the page title (wiki page name, heading, /help name)
	Names   []string          // every name /help answers to (lower case): topics:, the file name and the title
	Section string            // the group in /help topics and the wiki sidebar
	Order   int               // position within the section (then by title)
	NoHelp  bool              // wiki only: not shown by /help (front matter: help: no)
	NoWiki  bool              // /help only: not published to the wiki (front matter: wiki: no)
	Only    string            // "" for every front end, else the front ends it is for, comma separated in FrontEnds order (front matter: only: tui|gui|web|mobile, or a list: only: gui, web)
	Since   map[string]string // client name -> the first version of it the topic is for (front matter: since: wpmu 0.0.3)
	Until   map[string]string // client name -> the version of it that no longer has what the topic describes (until: wpmu 0.2.0)
	Source  int               // which file system passed to Parse it came from (0 = the first)
	Body    string            // the Markdown after the front matter (ParseFor keeps only its front end's inline blocks)
}

// The front ends a topic or part of one may be limited to: wpmu, the terminal ("tui"); the WaypointMU Client, the desktop app ("gui");
// the web client ("web"); and the mobile client ("mobile"). The web client does not borrow the desktop's pages: a topic that applies to
// both is unrestricted, or says only: gui, web, or uses a block for each.
const (
	FrontEndTUI    = "tui"
	FrontEndGUI    = "gui"
	FrontEndWeb    = "web"
	FrontEndMobile = "mobile"
)

// FrontEnds lists the front ends in their canonical order.
var FrontEnds = []string{FrontEndTUI, FrontEndGUI, FrontEndWeb, FrontEndMobile}

// parseOnly reads an only: value: one front end or a comma list. It returns the canonical comma list (FrontEnds order, no repeats).
func parseOnly(v string) (string, error) {
	have := map[string]bool{}
	for f := range strings.SplitSeq(strings.ToLower(v), ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !slices.Contains(FrontEnds, f) {
			return "", fmt.Errorf("only: %q is not tui, gui, web or mobile", f)
		}
		have[f] = true
	}
	if len(have) == 0 {
		return "", fmt.Errorf("only: is empty (name tui, gui, web or mobile, comma separated)")
	}
	var out []string
	for _, f := range FrontEnds {
		if have[f] {
			out = append(out, f)
		}
	}
	return strings.Join(out, ","), nil
}

// ForFrontEnd reports whether the topic is for the front end (always when it has no only:, or fe is "" for all front ends).
func (t *Topic) ForFrontEnd(fe string) bool {
	if t.Only == "" || fe == "" {
		return true
	}
	return slices.Contains(strings.Split(t.Only, ","), fe)
}

// Index is the set of topics with name lookup.
type Index struct {
	Topics []*Topic // by section order, then Order, then Title
	byName map[string]*Topic
	// External are names a link may point to without a topic here (Validate accepts them); Shared sets it to ClientTopics.
	External []string
}

// Lookup finds a topic by any of its names; "/name" and "name()" forms, case, hyphens for spaces and underscores are forgiven.
func (ix *Index) Lookup(name string) (*Topic, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	n = strings.Join(strings.Fields(n), " ")
	for _, c := range []string{n, strings.ReplaceAll(n, "-", " "), strings.ReplaceAll(n, "_", "-"), strings.TrimPrefix(n, "/"), "/" + n,
		strings.TrimSuffix(n, "()"), n + "()", strings.TrimPrefix(strings.TrimSuffix(n, "()"), "/") + "()"} {
		if t, ok := ix.byName[c]; ok {
			return t, true
		}
	}
	return nil, false
}

// Names are all the names the index answers to, sorted (for "topics matching").
func (ix *Index) Names() []string {
	out := make([]string, 0, len(ix.byName))
	for n := range ix.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Parse builds an Index of every topic, for every front end and version (ParseFor with a zero Client): what the checks of all topics use.
func Parse(fsyss ...fs.FS) (*Index, error) { return ParseFor(Client{}, fsyss...) }

// ParseFor builds the Index one client shows from file systems each holding topics/*.md, in order: normally the help package's topics
// and then the client's own. Topics marked only: for the other front end are left out, and so are topics outside the client's version
// (since:/until:); the bodies keep only this front end's inline blocks (FilterBody). A zero Client keeps everything.
//
// A name used by two topics is an error, with two exceptions: a topic in a later file system replaces one with the same file name in an
// earlier one (a client may override a shared topic outright), and a topic marked only: may take a name of a topic for both front ends,
// which then answers to it everywhere else (wpmu's short "newbie" page, while the WaypointMU Client's "newbie" is the welcome page).
// Two topics marked only: for different front ends may also share a name: no client shows both.
func ParseFor(cl Client, fsyss ...fs.FS) (*Index, error) {
	frontEnd := cl.FrontEnd()
	if cl.Name != "" && frontEnd == "" {
		return nil, fmt.Errorf("unknown client %q", cl.Name)
	}
	ix := &Index{byName: map[string]*Topic{}}
	byFile := map[string]*Topic{}
	for src, fsys := range fsyss {
		ents, err := fs.ReadDir(fsys, "topics")
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			b, err := fs.ReadFile(fsys, path.Join("topics", e.Name()))
			if err != nil {
				return nil, err
			}
			t, err := parseTopic(strings.TrimSuffix(e.Name(), ".md"), string(b))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", e.Name(), err)
			}
			t.Source = src
			if frontEnd != "" {
				if !t.ForFrontEnd(frontEnd) || !cl.Shows(t) {
					continue
				}
				t.Body = FilterBody(t.Body, frontEnd)
			}
			if old, ok := byFile[t.File]; ok {
				if old.Source == src {
					return nil, fmt.Errorf("%s: two files of the same name", e.Name())
				}
				ix.Topics = slices.DeleteFunc(ix.Topics, func(x *Topic) bool { return x == old })
				for _, n := range old.Names {
					if ix.byName[n] == old {
						delete(ix.byName, n)
					}
				}
			}
			byFile[t.File] = t
			ix.Topics = append(ix.Topics, t)
		}
	}
	for _, only := range []bool{false, true} { // topics for both front ends first; one marked only: may then take their names
		for _, t := range ix.Topics {
			if (t.Only != "") != only {
				continue
			}
			for _, n := range t.Names {
				if old, dup := ix.byName[n]; dup && old != t && (old.Only != "") == only {
					// two topics each for a different front end may share a name (wpmu's /restart page and the
					// WaypointMU Client's): no client shows both, and a client's own Index has dropped the other
					// by now; only the all-front-ends Index (zero Client) sees both, and answers with the later one
					if only && frontEnd == "" && old.Only != t.Only {
						ix.byName[n] = t
						continue
					}
					return nil, fmt.Errorf("%s: the name %q is also used by %s", t.File+".md", n, old.File)
				}
				ix.byName[n] = t
			}
		}
	}
	sort.SliceStable(ix.Topics, func(i, j int) bool {
		a, b := ix.Topics[i], ix.Topics[j]
		if a.Section != b.Section {
			return sectionRank(a.Section) < sectionRank(b.Section) || (sectionRank(a.Section) == sectionRank(b.Section) && a.Section < b.Section)
		}
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return a.Title < b.Title
	})
	return ix, nil
}

// SectionOrder is the order sections are listed in; sections not named here follow alphabetically.
var SectionOrder = []string{
	"Start here", "Using the client", "Remote access", "Commands", "Scripting language", "Functions", "Library",
	"Lua and JavaScript", "Console protocol", "Layouts and graphics", "Reference", "About",
}

func sectionRank(s string) int {
	for i, n := range SectionOrder {
		if n == s {
			return i
		}
	}
	return len(SectionOrder)
}

func parseTopic(file, src string) (*Topic, error) {
	t := &Topic{File: file}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if !strings.HasPrefix(src, "---\n") {
		return nil, fmt.Errorf("no front matter (the file must start with ---)")
	}
	rest := src[4:]
	before, after, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return nil, fmt.Errorf("front matter is not closed with ---")
	}
	for l := range strings.SplitSeq(before, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			return nil, fmt.Errorf("bad front matter line %q", l)
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "title":
			t.Title = v
		case "section":
			t.Section = v
		case "order":
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, fmt.Errorf("order %q is not a number", v)
			}
			t.Order = n
		case "topics":
			for n := range strings.SplitSeq(v, ",") {
				if n = strings.ToLower(strings.Join(strings.Fields(n), " ")); n != "" && !contains(t.Names, n) {
					t.Names = append(t.Names, n)
				}
			}
		case "help":
			t.NoHelp = isNo(v)
		case "since", "until":
			vs, err := parseVersions(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			if k == "since" {
				t.Since = vs
			} else {
				t.Until = vs
			}
		case "only":
			o, err := parseOnly(v)
			if err != nil {
				return nil, err
			}
			t.Only = o
		case "wiki":
			t.NoWiki = isNo(v)
		default:
			return nil, fmt.Errorf("unknown front matter key %q", k)
		}
	}
	if t.Title == "" {
		return nil, fmt.Errorf("no title")
	}
	if t.Section == "" {
		return nil, fmt.Errorf("no section")
	}
	t.Body = strings.TrimLeft(after, "\n")
	for _, n := range []string{strings.ToLower(file), strings.ToLower(t.Title)} {
		if !contains(t.Names, n) {
			t.Names = append(t.Names, n)
		}
	}
	return t, nil
}

func isNo(v string) bool {
	switch strings.ToLower(v) {
	case "no", "false", "off", "0":
		return true
	}
	return false
}

func contains(l []string, s string) bool {
	return slices.Contains(l, s)
}

// CanonicalName is the name /help prints for a link to the topic: its first topics: name, else the file name.
func (t *Topic) CanonicalName() string {
	if len(t.Names) > 0 {
		return t.Names[0]
	}
	return strings.ToLower(t.File)
}

// HelpName is what to type after /help for the topic: the canonical name, without its leading slash when that still finds the topic
// ("/help def", but "/help /hook" where "hook" is the Hooks page).
func (ix *Index) HelpName(t *Topic) string {
	n := t.CanonicalName()
	if strings.HasPrefix(n, "/") && len(n) > 1 {
		if got, ok := ix.Lookup(n[1:]); ok && got == t {
			return n[1:]
		}
	}
	return n
}

// WikiName is the wiki page name: the title with spaces as hyphens (GitHub wiki convention), without characters a file name cannot hold.
// A command page ("/def") is named Command-def.
func (t *Topic) WikiName() string {
	title := t.Title
	if strings.HasPrefix(title, "/") {
		title = "Command " + title[1:]
	}
	r := strings.NewReplacer(" ", "-", "/", "-", "\\", "-", ":", "-", "?", "", "#", "", "*", "", "(", "", ")", "", "%", "")
	return r.Replace(title)
}

// Validate checks every topic: each [[link]] must resolve (or name one of ix.External), and a topic must not be empty. It returns the
// problems.
func (ix *Index) Validate() []string {
	var out []string
	for _, t := range ix.Topics {
		if strings.TrimSpace(t.Body) == "" {
			out = append(out, t.File+": empty topic")
		}
		if !strings.HasPrefix(strings.TrimSpace(t.Body), "# ") {
			out = append(out, t.File+": a topic starts with its # heading")
		}
		if err := checkBlocks(t.Body); err != "" {
			out = append(out, t.File+": "+err)
		}
		for _, l := range Links(t.Body) {
			if _, ok := ix.Lookup(l.Target); ok {
				continue
			}
			if slices.Contains(ix.External, strings.ToLower(l.Target)) {
				continue
			}
			out = append(out, fmt.Sprintf("%s: link to unknown topic %q", t.File, l.Target))
		}
	}
	return out
}
