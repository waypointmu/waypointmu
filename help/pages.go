// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The terminal's help pages. wpmu shows the help a page at a time, as MUSH servers do: a topic longer than PageHeight lines is split
// where it renders, into "/help def", "/help def2", "/help def3"..., each ending with "(continued in /help def2)". The topic files stay
// whole (the WaypointMU Client shows them as one scrolling page), so the split depends only on the rendered text: a page breaks before a
// heading when it can, else between paragraphs, list items, tables or code blocks, and inside one only when nothing else fits.

// PageHeight is the most lines one terminal help page has, its header and "(continued...)" line included: it fits the output window of a
// 24-line terminal (20 rows above the status line and the input window).
const PageHeight = 20

// PageWidth is the width pages are wrapped to on a wide terminal.
const PageWidth = 78

// Page is one terminal page of a topic.
type Page struct {
	Topic *Topic
	N     int // 1 for the first page
	Of    int // how many pages the topic has
	Lines []string
}

// Pages splits topic t into terminal pages of at most height lines (PageHeight when height <= 0), wrapped to width.
func (ix *Index) Pages(t *Topic, width, height int) []Page {
	return ix.paginate(t, ix.HelpName(t), width, height)
}

// PageName is what to type after /help for page n of t: "def" for the first, "def2" for the second.
func (ix *Index) PageName(t *Topic, n int) string {
	if n <= 1 {
		return ix.HelpName(t)
	}
	return ix.HelpName(t) + strconv.Itoa(n)
}

// LookupPage finds a topic and page by a /help name: a topic name (page 1), or one followed by a page number ("def2", "utf-82").
func (ix *Index) LookupPage(name string) (*Topic, int, bool) {
	if t, ok := ix.Lookup(name); ok {
		return t, 1, true
	}
	n := strings.TrimSpace(name)
	digits := len(n) - len(strings.TrimRight(n, "0123456789"))
	for k := 1; k <= digits; k++ {
		page, _ := strconv.Atoi(n[len(n)-k:])
		if page < 2 {
			continue
		}
		if t, ok := ix.Lookup(strings.TrimSpace(n[:len(n)-k])); ok {
			return t, page, true
		}
	}
	return nil, 0, false
}

func (ix *Index) paginate(t *Topic, name string, width, height int) []Page {
	if height <= 0 {
		height = PageHeight
	}
	height = max(height, 8)
	lines, marks := ix.renderBody(terminalBody(t.Body), width)
	var pages [][]string
	i := 0
	for i < len(lines) {
		head := 0
		if len(pages) > 0 {
			head = 2 // "Title (page 2 of 3)" and a blank line
		}
		if len(lines)-i <= height-head {
			pages = append(pages, lines[i:])
			break
		}
		room := height - head - 2 // a blank line and "(continued in ...)"
		e := breakAt(marks, i, room)
		pages = append(pages, trimBlank(lines[i:e]))
		i = e
		for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
			i++
		}
	}
	out := make([]Page, len(pages))
	for k, p := range pages {
		var l []string
		if k > 0 {
			l = append(l, fmt.Sprintf("%s  (page %d of %d)", t.Title, k+1, len(pages)), "")
		}
		l = append(l, p...)
		if k < len(pages)-1 {
			l = append(l, "", fmt.Sprintf("(continued in /help %s%d)", name, k+2))
		}
		out[k] = Page{Topic: t, N: k + 1, Of: len(pages), Lines: l}
	}
	if len(out) == 0 {
		out = []Page{{Topic: t, N: 1, Of: 1}}
	}
	return out
}

// breakAt chooses where the page that starts at line i ends (the first line of the next page), with room lines for it: before the last
// heading in the second half of the room, else before the last block in its last two thirds, else where the room ends.
func breakAt(marks []int, i, room int) int {
	end := i + room
	for _, c := range []struct{ mark, from int }{{breakHeading, i + room/2}, {breakBlock, i + room/3}} {
		for e := end; e > max(c.from, i); e-- {
			if marks[e] >= c.mark {
				return e
			}
		}
	}
	return end
}

func trimBlank(l []string) []string {
	for len(l) > 0 && strings.TrimSpace(l[len(l)-1]) == "" {
		l = l[:len(l)-1]
	}
	return l
}

// terminalBody puts a command page's syntax first, as the terminal shows it: the first code block of its "## Usage" section moves up
// under the title (and the heading goes when nothing else was under it).
func terminalBody(body string) string {
	lines := strings.Split(body, "\n")
	u := slices.Index(lines, "## Usage")
	if u < 0 || len(lines) == 0 || !strings.HasPrefix(lines[0], "# ") {
		return body
	}
	j := u + 1
	for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
		j++
	}
	if j >= len(lines) || strings.TrimSpace(lines[j]) != "```" {
		return body
	}
	k := j + 1
	for k < len(lines) && strings.TrimSpace(lines[k]) != "```" {
		k++
	}
	if k >= len(lines) {
		return body
	}
	block := slices.Clone(lines[j : k+1])
	rest := slices.Concat(lines[:j], lines[k+1:])
	// the Usage section now: from u to the next heading
	n := u + 1
	for n < len(rest) && !strings.HasPrefix(rest[n], "## ") {
		n++
	}
	empty := true
	for _, l := range rest[u+1 : n] {
		if strings.TrimSpace(l) != "" {
			empty = false
		}
	}
	if empty {
		rest = slices.Concat(rest[:u], rest[n:])
	}
	out := slices.Concat([]string{lines[0], ""}, block, rest[1:])
	return strings.Join(out, "\n")
}

// ---- the index pages: /help topics, /help commands, /help entries ----

// IndexPages are the generated index pages and what each lists.
var IndexPages = map[string]string{
	"topics":   "every topic, section by section",
	"commands": "every command",
	"entries":  "every name /help answers to",
}

// indexTopic builds the generated page for one of IndexPages.
func (ix *Index) indexTopic(kind string, width int) (*Topic, bool) {
	var b strings.Builder
	cols := func(names []string) {
		b.WriteString("```\n")
		for _, l := range columns(names, width-6) {
			b.WriteString(l + "\n")
		}
		b.WriteString("```\n\n")
	}
	shown := func(t *Topic) bool { return !t.NoHelp }
	switch kind {
	case "topics":
		b.WriteString("# Help topics\n\nType /help and a name. The commands are listed by /help commands, and every name by /help entries.\n\n")
		cur := ""
		var names []string
		flush := func() {
			if len(names) > 0 {
				b.WriteString("## " + cur + "\n\n")
				cols(names)
			}
			names = nil
		}
		for _, t := range ix.Topics {
			if !shown(t) || t.Section == "Commands" { // (the commands have their own index)
				continue
			}
			if t.Section != cur {
				flush()
				cur = t.Section
			}
			names = append(names, ix.HelpName(t))
		}
		flush()
	case "commands":
		b.WriteString("# Commands\n\nType /help and a command, with or without its slash. /help topics lists the other topics.\n\n")
		seen := map[string]bool{}
		var names []string
		for _, n := range ix.Names() {
			if t := ix.byName[n]; strings.HasPrefix(n, "/") && len(n) > 1 && !strings.Contains(n, " ") && shown(t) && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
		cols(names)
	case "entries":
		b.WriteString("# Every help name\n\nEach name below opens a topic: type /help and the name. Several names often open the same topic.\n\n")
		var names []string
		for _, n := range ix.Names() {
			if shown(ix.byName[n]) {
				names = append(names, n)
			}
		}
		cols(names)
	default:
		return nil, false
	}
	return &Topic{File: "index-" + kind, Title: strings.TrimPrefix(strings.SplitN(b.String(), "\n", 2)[0], "# "), Names: []string{kind},
		Section: "Start here", Body: b.String()}, true
}

// columns sets names out in rows across the columns, as many columns as fit width (each as wide as its longest name); a name longer than 24
// gets a line of its own after them.
func columns(all []string, width int) []string {
	sort.Strings(all)
	var names, long []string
	for _, n := range all {
		if utf8.RuneCountInString(n) > 24 {
			long = append(long, n)
		} else {
			names = append(names, n)
		}
	}
	lens := make([]int, len(names))
	for i, n := range names {
		lens[i] = utf8.RuneCountInString(n)
	}
	for ncol := min(8, len(names)); ncol >= 1; ncol-- {
		rows := (len(names) + ncol - 1) / ncol
		ws := make([]int, ncol)
		total := 0
		for c := range ncol {
			for r := range rows {
				if k := r*ncol + c; k < len(names) {
					ws[c] = max(ws[c], lens[k])
				}
			}
			total += ws[c] + 2
		}
		if total-2 > width && ncol > 1 {
			continue
		}
		out := make([]string, rows)
		for r := range rows {
			var b strings.Builder
			for c := range ncol {
				k := r*ncol + c
				if k >= len(names) {
					break
				}
				b.WriteString(names[k])
				b.WriteString(strings.Repeat(" ", ws[c]+2-lens[k]))
			}
			out[r] = strings.TrimRight(b.String(), " ")
		}
		return append(out, long...)
	}
	return long
}

// TerminalPage is what wpmu's /help shows for name: a page of a topic ("def", "def2"), or of a generated index ("topics", "commands2").
// width is the wrap width (at most PageWidth), height the page height (PageHeight when <= 0). ok is false when no topic has the name.
func (ix *Index) TerminalPage(name string, width, height int) (Page, bool) {
	width = min(width, PageWidth)
	key := strings.ToLower(strings.TrimSpace(name))
	base, n := key, 1
	if d := len(key) - len(strings.TrimRight(key, "0123456789")); d > 0 && d < len(key) {
		if p, _ := strconv.Atoi(key[len(key)-d:]); p >= 2 {
			base, n = key[:len(key)-d], p
		}
	}
	var t *Topic
	var pages []Page
	if it, ok := ix.indexTopic(base, width); ok {
		t = it
		pages = ix.paginate(t, base, width, height)
	} else {
		var ok bool
		if t, n, ok = ix.LookupPage(key); !ok || t.NoHelp {
			return Page{}, false
		}
		pages = ix.Pages(t, width, height)
	}
	if n > len(pages) {
		return Page{}, false
	}
	return pages[n-1], true
}
