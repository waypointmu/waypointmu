// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

const mostSuggestions = 12

// CommandSuggest lists the commands and macros, with their "/", whose name starts with the "/word" that text is:
// shortest first, at most 12. Nothing for other text, or once the word is finished. The input line is not touched.
func (e *Engine) CommandSuggest(text string) []string {
	word, ok := strings.CutPrefix(text, "/")
	if !ok || strings.ContainsFunc(word, unicode.IsSpace) {
		return []string{}
	}
	word = strings.ToLower(word)
	var names []string
	_ = e.Do(func() {
		names = e.in.CommandNames()
		for _, m := range e.in.Macros() {
			names = append(names, m.Name)
		}
	})
	seen := map[string]bool{}
	found := []string{}
	for _, n := range names {
		low := strings.ToLower(n)
		// names beginning with a mark are a library's own, offered only to one who types the mark
		private := strings.HasPrefix(low, "_") || strings.HasPrefix(low, "~")
		if n == "" || seen[low] || !strings.HasPrefix(low, word) || private && word == "" || strings.ContainsFunc(n, unicode.IsSpace) {
			continue
		}
		seen[low] = true
		found = append(found, "/"+n)
	}
	slices.SortFunc(found, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(strings.ToLower(a), strings.ToLower(b)))
	})
	return found[:min(len(found), mostSuggestions)]
}
