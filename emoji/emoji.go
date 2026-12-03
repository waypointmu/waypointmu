// SPDX-License-Identifier: GPL-3.0-or-later

// Package emoji is the shortcode table both clients use for `:shortcode:` typing and the emoji
// picker (docs/design/18-input-emoji-speech.md, part A). The data is gemoji's table (MIT, GitHub;
// LICENSE-gemoji), reduced to data.tsv by ./gen: 1,870 emoji, about 90 KB, no images.
//
// The package only answers questions: it never changes text on its own. Whether a world may get
// emoji at all is the client's call (the session's effective charset, net.CharsetIsUTF8).
package emoji

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:embed data.tsv
var data string

// Emoji is one row of the table.
type Emoji struct {
	Char     string   // the emoji itself (UTF-8)
	Category string   // gemoji's category ("Smileys & Emotion", ...)
	Codes    []string // shortcodes without colons, the first is the main one
	Tags     []string
	Skin     bool   // takes a skin-tone modifier
	Name     string // the Unicode name, lower case
	Version  string // the Unicode version that added it ("" when unknown: treat as the newest)
}

// Match is a shortcode found by Complete.
type Match struct {
	Code  string // without colons
	Emoji Emoji
}

var (
	once   sync.Once
	all    []Emoji
	byCode map[string]int
	codes  []codeRef // every shortcode, sorted
	cats   []string
)

type codeRef struct {
	code string
	idx  int // index into all (gemoji's order: common emoji first)
}

func load() {
	once.Do(func() {
		byCode = map[string]int{}
		seen := map[string]bool{}
		for line := range strings.SplitSeq(strings.TrimRight(data, "\n"), "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 6 {
				continue
			}
			e := Emoji{Char: f[0], Category: f[1], Codes: split(f[2]), Tags: split(f[3]), Skin: f[4] == "1", Name: f[5]}
			if len(f) > 6 {
				e.Version = f[6]
			}
			i := len(all)
			all = append(all, e)
			for _, c := range e.Codes {
				if _, dup := byCode[c]; !dup {
					byCode[c] = i
					codes = append(codes, codeRef{c, i})
				}
			}
			if !seen[e.Category] {
				seen[e.Category] = true
				cats = append(cats, e.Category)
			}
		}
		sort.Slice(codes, func(a, b int) bool { return codes[a].code < codes[b].code })
	})
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// All returns every emoji in gemoji's order. The slice is shared: do not modify it.
func All() []Emoji { load(); return all }

// Categories lists the categories in table order.
func Categories() []string { load(); return append([]string(nil), cats...) }

// Table is the raw tab-separated table (for a window that keeps its own index).
func Table() string { return data }

// Lookup finds a shortcode, with or without its colons, ignoring case.
func Lookup(code string) (Emoji, bool) {
	load()
	i, ok := byCode[normal(code)]
	if !ok {
		return Emoji{}, false
	}
	return all[i], true
}

func normal(code string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(code), ":"))
}

// Complete lists shortcodes that start with prefix (colons ignored): an exact match first, then the
// rest in the table's order, which puts common emoji first. max <= 0 means no limit.
func Complete(prefix string, max int) []Match {
	load()
	p := normal(prefix)
	if p == "" {
		return nil
	}
	lo := sort.Search(len(codes), func(i int) bool { return codes[i].code >= p })
	var ms []codeRef
	for i := lo; i < len(codes) && strings.HasPrefix(codes[i].code, p); i++ {
		ms = append(ms, codes[i])
	}
	sort.SliceStable(ms, func(a, b int) bool {
		ea, eb := ms[a].code == p, ms[b].code == p
		if ea != eb {
			return ea
		}
		return ms[a].idx < ms[b].idx
	})
	out := make([]Match, 0, len(ms))
	used := map[int]bool{}
	for _, m := range ms {
		if used[m.idx] { // one entry per emoji: its first matching shortcode
			continue
		}
		used[m.idx] = true
		out = append(out, Match{Code: m.code, Emoji: all[m.idx]})
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}

// Search finds emoji by shortcode, tag or a word of the name. Every word of the query must match
// something; shortcode matches come before tag and name matches. max <= 0 means no limit.
func Search(query string, max int) []Emoji {
	load()
	words := strings.Fields(strings.ToLower(strings.Trim(query, ": ")))
	if len(words) == 0 {
		return nil
	}
	type hit struct {
		idx, score int
	}
	var hits []hit
	for i, e := range all {
		total := 0
		for _, w := range words {
			s := score(e, w)
			if s == 0 {
				total = 0
				break
			}
			total += s
		}
		if total > 0 {
			hits = append(hits, hit{i, total})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	out := make([]Emoji, 0, len(hits))
	for _, h := range hits {
		out = append(out, all[h.idx])
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out
}

func score(e Emoji, w string) int {
	best := 0
	for _, c := range e.Codes {
		switch {
		case c == w:
			return 100
		case strings.HasPrefix(c, w):
			best = max(best, 60)
		case strings.Contains(c, w):
			best = max(best, 30)
		}
	}
	for _, t := range e.Tags {
		if t == w {
			best = max(best, 50)
		} else if strings.HasPrefix(t, w) {
			best = max(best, 25)
		}
	}
	for nw := range strings.FieldsSeq(e.Name) {
		if nw == w {
			best = max(best, 40)
		} else if strings.HasPrefix(nw, w) {
			best = max(best, 20)
		}
	}
	return best
}

// Skin-tone modifiers (Fitzpatrick types 1-2 to 6), tone 1 to 5.
var tones = [...]rune{0x1F3FB, 0x1F3FC, 0x1F3FD, 0x1F3FE, 0x1F3FF}

// WithSkinTone applies a skin tone (1 to 5) to an emoji that takes one: the modifier follows the
// first character, replacing a variation selector there. Any other tone, or an emoji that takes
// none, is returned as it is.
func WithSkinTone(e Emoji, tone int) string {
	if !e.Skin || tone < 1 || tone > len(tones) {
		return e.Char
	}
	r, n := utf8.DecodeRuneInString(e.Char)
	rest := strings.TrimPrefix(e.Char[n:], "️")
	return string(r) + string(tones[tone-1]) + rest
}

// IsCodeChar reports whether r can be part of a shortcode.
func IsCodeChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '+' || r == '-'
}

// MinPrefix is how many shortcode characters must follow the colon before completion starts.
const MinPrefix = 2

// Word finds the shortcode being typed before cursor (a byte offset into text): a ':' that starts
// a word (at the start of the text or after a space, a tab, '(' or a quote), then at least
// MinPrefix shortcode characters, up to the cursor. It returns the colon's offset and the typed
// part without the colon. lineStart=false refuses a colon at offset 0 (the pose command).
func Word(text string, cursor int, lineStart bool) (start int, partial string, ok bool) {
	if cursor < 0 || cursor > len(text) {
		return 0, "", false
	}
	i := cursor
	for i > 0 {
		r, n := utf8.DecodeLastRuneInString(text[:i])
		if !IsCodeChar(r) {
			break
		}
		i -= n
	}
	if i == 0 || text[i-1] != ':' {
		return 0, "", false
	}
	colon := i - 1
	if cursor-i < MinPrefix {
		return 0, "", false
	}
	if colon == 0 {
		if !lineStart {
			return 0, "", false
		}
	} else {
		switch text[colon-1] {
		case ' ', '\t', '(', '"', '\'', '\n':
		default:
			return 0, "", false
		}
	}
	return colon, text[i:cursor], true
}

// Completion is the result of CompleteAt.
type Completion struct {
	Text    string  // the new text
	Cursor  int     // the new cursor (byte offset)
	Changed bool    // Text differs from the input
	Matches []Match // the candidates when the word stayed ambiguous
}

// CompleteAt completes the shortcode before cursor, as wpmu's Tab does: an exact or single match
// (also a closed `:name:` just before the cursor) becomes the emoji; several matches extend the
// word to their longest common prefix, and when that adds nothing, Matches lists them (up to max).
// ok is false when there is no shortcode word before the cursor.
func CompleteAt(text string, cursor, max int) (c Completion, ok bool) {
	// a finished ":name:" just before the cursor
	if cursor > 0 && cursor <= len(text) && text[cursor-1] == ':' {
		if start, part, found := Word(text, cursor-1, true); found {
			if e, hit := Lookup(part); hit {
				return replace(text, start, cursor, e.Char), true
			}
		}
	}
	start, part, found := Word(text, cursor, true)
	if !found {
		return Completion{}, false
	}
	if e, hit := Lookup(part); hit {
		return replace(text, start, cursor, e.Char), true
	}
	ms := Complete(part, 0)
	switch len(ms) {
	case 0:
		return Completion{Text: text, Cursor: cursor}, true
	case 1:
		return replace(text, start, cursor, ms[0].Emoji.Char), true
	}
	lcp := ms[0].Code
	for _, m := range ms[1:] {
		lcp = commonPrefix(lcp, m.Code)
	}
	if len(lcp) > len(part) {
		nt := text[:start+1] + lcp + text[cursor:]
		return Completion{Text: nt, Cursor: start + 1 + len(lcp), Changed: true}, true
	}
	if max > 0 && len(ms) > max {
		ms = ms[:max]
	}
	return Completion{Text: text, Cursor: cursor, Matches: ms}, true
}

func replace(text string, start, end int, with string) Completion {
	return Completion{Text: text[:start] + with + text[end:], Cursor: start + len(with), Changed: true}
}

func commonPrefix(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return a[:i]
}
