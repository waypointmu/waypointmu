// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package help is WaypointMU's own documentation: one Markdown file per topic, written once and shown by both clients. wpmu renders the
// files as plain text for /help and turns them into GitHub wiki pages; the WaypointMU Client converts the same files into its help window.
//
// The shared topics are embedded here (Files) and released as their own module, github.com/itsnotyoutoday/waypointmu/help, tagged
// help/vX.Y.Z, so the help can change without an engine release. A client parses them together with a few topics of its own:
//
//	ix, err := help.Parse(help.Files(), clientTopics)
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
// name in topics:). See README.md in this directory for the authoring rules.
package help

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed topics
var topicFS embed.FS

//go:embed tf-manual-topics.txt
var tfManualTopics string

// TFManualNames lists every topic name of TinyFugue's manual (names only, from tf-manual-topics.txt). Each finds one of our topics, or is
// one of ClientTopics, which each client answers: /help answers everything it answered when it fell back to that manual.
func TFManualNames() []string {
	var out []string
	for l := range strings.SplitSeq(tfManualTopics, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// Files is the shared topics: a file system holding topics/*.md.
func Files() fs.FS { return topicFS }

// ClientTopics are names the shared topics link to that each client provides with a topic of its own (its overview, its keys, how to
// install it). The shared topics may link to them; Parse with the client's topics must resolve them (Validate reports any that do not).
var ClientTopics = []string{"client", "keys", "install"}

// Topic is one documentation page.
type Topic struct {
	File    string   // the file name without .md; also a name the topic answers to
	Title   string   // the page title (wiki page name, heading, /help name)
	Names   []string // every name /help answers to (lower case): topics:, the file name and the title
	Section string   // the group in /help topics and the wiki sidebar
	Order   int      // position within the section (then by title)
	NoHelp  bool     // wiki only: not shown by /help (front matter: help: no)
	NoWiki  bool     // /help only: not published to the wiki (front matter: wiki: no)
	Source  int      // which file system passed to Parse it came from (0 = the first)
	Body    string   // the Markdown after the front matter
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

// Parse builds an Index from file systems each holding topics/*.md, in order: normally the shared topics (Files) and then the client's own.
// A name used by two topics is an error, except that a topic in a later file system replaces one with the same file name in an earlier one
// (a client may override a shared topic outright).
func Parse(fsyss ...fs.FS) (*Index, error) {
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
	for _, t := range ix.Topics {
		for _, n := range t.Names {
			if old, dup := ix.byName[n]; dup && old != t {
				return nil, fmt.Errorf("%s: the name %q is also used by %s", t.File+".md", n, old.File)
			}
			ix.byName[n] = t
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

var (
	sharedOnce sync.Once
	sharedIx   *Index
	sharedErr  error
)

// Shared is the index of the shared topics alone, with ClientTopics accepted as link targets.
func Shared() (*Index, error) {
	sharedOnce.Do(func() {
		sharedIx, sharedErr = Parse(topicFS)
		if sharedIx != nil {
			sharedIx.External = ClientTopics
		}
	})
	return sharedIx, sharedErr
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
