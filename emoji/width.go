// SPDX-License-Identifier: GPL-3.0-or-later

package emoji

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The terminal width of emoji (docs/design/18, A4). A terminal draws an emoji two columns wide when
// it has emoji presentation: a character whose default is emoji presentation, or any sequence that
// asks for it (U+FE0F VS16, a ZWJ sequence, a skin tone, a keycap, a flag). A character whose
// default is text presentation (☺, ☻, ⚠, ❤ without VS16) is one column. gemoji writes every
// text-default emoji with its VS16, so the table itself says which single characters are which.

var (
	presentation map[rune]bool // single characters that are emoji by default (2 columns)
	textDefault  map[rune]bool // single characters the table writes with VS16 (1 column alone)
	widthOnce    sync.Once
)

func loadWidths() {
	load()
	presentation, textDefault = map[rune]bool{}, map[rune]bool{}
	for _, e := range all {
		r, n := utf8.DecodeRuneInString(e.Char)
		switch rest := e.Char[n:]; {
		case rest == "":
			presentation[r] = true
		case rest == "️":
			textDefault[r] = true
		}
	}
}

// IsPresentation reports whether r alone is drawn as an emoji (two columns).
func IsPresentation(r rune) bool {
	widthOnce.Do(loadWidths)
	return presentation[r]
}

// IsTextDefault reports whether r alone is drawn as text (one column) though it is an emoji with
// VS16 after it.
func IsTextDefault(r rune) bool {
	widthOnce.Do(loadWidths)
	return textDefault[r]
}

func isRegional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }
func isSkin(r rune) bool     { return r >= 0x1F3FB && r <= 0x1F3FF }
func isTag(r rune) bool      { return r >= 0xE0020 && r <= 0xE007F }

// Width is how many columns a terminal gives s, emoji measured as above; other characters count one,
// East Asian wide ones two and combining marks none.
func Width(s string) int {
	w := 0
	for i := 0; i < len(s); {
		cw, n := cluster(s[i:])
		w += cw
		i += n
	}
	return w
}

// cluster measures the character at the start of s with what attaches to it: variation selectors,
// skin tones, keycap marks, tag characters, ZWJ joins, and a flag's second regional indicator.
func cluster(s string) (width, size int) {
	r, n := utf8.DecodeRuneInString(s)
	size = n
	emojiSeq := false
	text := false
	if isRegional(r) {
		if r2, n2 := utf8.DecodeRuneInString(s[n:]); isRegional(r2) {
			return 2, n + n2
		}
		return 1, n
	}
	for size < len(s) {
		x, m := utf8.DecodeRuneInString(s[size:])
		switch {
		case x == 0xFE0F, isSkin(x), x == 0x20E3, isTag(x):
			emojiSeq = true
		case x == 0xFE0E:
			text = true
		case x == 0x200D:
			emojiSeq = true
			if _, m2 := utf8.DecodeRuneInString(s[size+m:]); size+m < len(s) {
				size += m2 // the joined character belongs to the cluster
			}
		default:
			return clusterWidth(r, emojiSeq, text), size
		}
		size += m
	}
	return clusterWidth(r, emojiSeq, text), size
}

func clusterWidth(r rune, emojiSeq, text bool) int {
	switch {
	case text:
		return 1
	case emojiSeq, IsPresentation(r):
		return 2
	case IsTextDefault(r):
		return 1
	}
	return RuneWidth(r)
}

// RuneWidth is the width of one character on its own: 2 for emoji presentation and East Asian
// wide characters, 0 for combining marks, joiners and variation selectors, else 1.
func RuneWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 0x300:
		return 1
	case unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || r == 0x200B || r == 0x200D || (r >= 0xFE00 && r <= 0xFE0F) || isTag(r):
		return 0
	case IsPresentation(r), isSkin(r):
		return 2
	case (r >= 0x1100 && r <= 0x115F) || (r >= 0x2E80 && r <= 0xA4CF) || (r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) || (r >= 0xFE30 && r <= 0xFE6F) || (r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) || (r >= 0x20000 && r <= 0x3FFFD):
		return 2
	}
	return 1
}

// DefaultMaxVersion is the newest Unicode emoji version a picker grid shows by default: common
// terminal fonts draw everything up to it.
const DefaultMaxVersion = "13.0"

// VersionAtMost reports whether version v (e.g. "12.1"; "" = the newest) is at most max.
func VersionAtMost(v, max string) bool {
	if v == "" {
		return false
	}
	a, err1 := strconv.ParseFloat(v, 64)
	b, err2 := strconv.ParseFloat(max, 64)
	return err1 == nil && err2 == nil && a <= b
}

// GridSafe reports whether a terminal grid can draw e in one two-column cell: a single character
// with emoji presentation (no VS16, ZWJ sequence, flag or keycap), added no later than maxVersion.
func GridSafe(e Emoji, maxVersion string) bool {
	r, n := utf8.DecodeRuneInString(e.Char)
	return n == len(e.Char) && IsPresentation(r) && !isRegional(r) && VersionAtMost(e.Version, maxVersion)
}

// Token is the shortcode a suggestion list follows (doc 18, A4): ':' and at least two shortcode
// characters before the cursor, standing alone (after a blank or '('), never at the start of the
// line (a pose) and never in a line that starts with one of cmdPrefixes.
func Token(text string, cursor int, cmdPrefixes ...string) (start int, partial string, ok bool) {
	if isCommandLine(text, cmdPrefixes) {
		return 0, "", false
	}
	return Word(text, cursor, false)
}

func isCommandLine(text string, prefixes []string) bool {
	t := strings.TrimLeft(text, " \t")
	for _, p := range prefixes {
		if p != "" && strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// ShortcodeAt finds a complete `:name:` that ends at end (just after its closing colon) and stands
// alone, under the emoticon rules: not at the very start of the line, not in a command line.
func ShortcodeAt(text string, end int, cmdPrefixes ...string) (start int, emoji string, ok bool) {
	if end < 3 || end > len(text) || text[end-1] != ':' || isCommandLine(text, cmdPrefixes) {
		return 0, "", false
	}
	if end < len(text) && !isSpace(text[end]) {
		return 0, "", false
	}
	start = end
	for start > 0 && !isSpace(text[start-1]) {
		start--
	}
	if start == 0 || text[start] != ':' || end-start < 3 {
		return 0, "", false
	}
	name := text[start+1 : end-1]
	for _, r := range name {
		if !IsCodeChar(r) {
			return 0, "", false
		}
	}
	e, found := Lookup(name)
	if !found {
		return 0, "", false
	}
	return start, e.Char, true
}

// Suggest is the suggestion list for a typed prefix, the same ranking in both clients: an exact
// shortcode first, then the player's recent emoji (newest first), then the table's order (common
// emoji first); one entry per emoji, at most max.
func Suggest(prefix string, recent []string, max int) []Match {
	ms := Complete(prefix, 0)
	rank := map[string]int{}
	for i, r := range recent {
		if _, seen := rank[r]; !seen {
			rank[r] = i
		}
	}
	p := normal(prefix)
	key := func(m Match) (int, int) {
		if m.Code == p {
			return 0, 0
		}
		if i, ok := rank[m.Emoji.Char]; ok {
			return 1, i
		}
		return 2, 0
	}
	sortStable(ms, func(a, b Match) bool {
		ka, ia := key(a)
		kb, ib := key(b)
		if ka != kb {
			return ka < kb
		}
		return ia < ib
	})
	if max > 0 && len(ms) > max {
		ms = ms[:max]
	}
	return ms
}

func sortStable(ms []Match, less func(a, b Match) bool) {
	sort.SliceStable(ms, func(i, j int) bool { return less(ms[i], ms[j]) })
}
