// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package notify says which lines from a game are worth telling the player about: pages, their
// character's name, words of their own. It matches only; showing a notification is the platform's.
package notify

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

// Rules are the player's choices.
type Rules struct {
	Pages bool     `json:"pages"`
	Name  bool     `json:"name"`
	Words []string `json:"words"`
}

// Defaults: pages and the character's name.
func Defaults() Rules { return Rules{Pages: true, Name: true, Words: []string{}} }

// Hit is why a line matched: Kind is "page", "name" or "word"; From is who paged, when the line says.
type Hit struct {
	Kind string `json:"kind"`
	From string `json:"from,omitempty"`
}

// The page lines of TinyMUSH, PennMUSH, TinyMUX and RhostMUSH as they come by default. A game may
// format pages otherwise; the player's words cover that.
var pages = []*regexp.Regexp{
	regexp.MustCompile(`^([\w'-]+) pages(?: \([^)]*\))?(?: you| [\w ,'-]+)?[:,] `),
	regexp.MustCompile(`^([\w'-]+) pages: `),
	regexp.MustCompile(`^From afar(?: \([^)]*\))?, ([\w'-]+) `),
	regexp.MustCompile(`^You sense that ([\w'-]+) is looking for you in `),
	regexp.MustCompile(`^([\w'-]+) whispers(?: to you)?[:,] `),
}

var mine = regexp.MustCompile(`^(You (paged|page|whisper)|Long distance to |\(To: )`)

// Match says whether a line from a game is to be told; names are the player's characters there.
func (r Rules) Match(line string, names []string) (Hit, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Hit{}, false
	}
	// what the player sent themselves (the game's own copy of it)
	if mine.MatchString(line) {
		return Hit{}, false
	}
	for _, n := range names {
		if n != "" && (hasPrefixFold(line, n+" says") || hasPrefixFold(line, n+" pages")) {
			return Hit{}, false
		}
	}
	if r.Pages {
		for _, re := range pages {
			if m := re.FindStringSubmatch(line); m != nil {
				return Hit{Kind: "page", From: m[1]}, true
			}
		}
	}
	if r.Name {
		for _, n := range names {
			if word(line, n) {
				return Hit{Kind: "name"}, true
			}
		}
	}
	for _, w := range r.Words {
		if word(line, w) {
			return Hit{Kind: "word"}, true
		}
	}
	return Hit{}, false
}

func hasPrefixFold(s, p string) bool { return len(s) >= len(p) && strings.EqualFold(s[:len(p)], p) }

// word finds w in s as a whole word, whatever its case.
func word(s, w string) bool {
	w = strings.TrimSpace(w)
	if w == "" {
		return false
	}
	re, err := regexp.Compile(`(?i)(^|[^\pL\pN_])` + regexp.QuoteMeta(w) + `($|[^\pL\pN_])`)
	return err == nil && re.MatchString(s)
}

// Load reads the rules kept at path; Defaults when there are none.
func Load(path string) (Rules, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Defaults(), err
	}
	r := Defaults()
	err = json.Unmarshal(b, &r)
	if r.Words == nil {
		r.Words = []string{}
	}
	return r, err
}

// Save keeps the rules at path.
func Save(path string, r Rules) error {
	if r.Words == nil {
		r.Words = []string{}
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
