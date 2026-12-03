// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"sort"
	"strings"
)

// Hit is one search result.
type Hit struct {
	Topic *Topic
	Score int
}

// Search finds the topics that mention every word of query, best first: a word that is one of a topic's names counts most, then the title,
// then the body. Topics marked help: no are left out.
func (ix *Index) Search(query string) []Hit {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	var hits []Hit
	for _, t := range ix.Topics {
		if t.NoHelp {
			continue
		}
		title := strings.ToLower(t.Title)
		body := strings.ToLower(t.Body)
		score := 0
		all := true
		for _, w := range words {
			s := 0
			for _, n := range t.Names {
				switch {
				case n == w || strings.TrimPrefix(n, "/") == strings.TrimPrefix(w, "/") || strings.TrimSuffix(n, "()") == w:
					s = max(s, 8)
				case strings.HasPrefix(strings.TrimPrefix(n, "/"), strings.TrimPrefix(w, "/")):
					s = max(s, 4)
				}
			}
			if strings.Contains(title, w) {
				s = max(s, 3)
			}
			if c := strings.Count(body, w); c > 0 {
				s += min(c, 3)
			}
			if s == 0 {
				all = false
				break
			}
			score += s
		}
		if all {
			hits = append(hits, Hit{Topic: t, Score: score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return hits
}
