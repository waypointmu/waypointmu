// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import "strings"

// Inline front-end blocks: part of a shared topic written for one front end only. Each marker is an HTML comment on a line of its own, so
// a plain Markdown viewer hides the markers and shows both versions, while ParseFor keeps only the version for its front end:
//
//	<!-- tui -->
//	Press Ctrl-O to open the world list.
//	<!-- gui -->
//	Choose World > Open in the menu.
//	<!-- end -->
//
// A block runs from its marker to the next marker; <!-- end --> returns to text for both. Blocks do not nest.

// blockMarker reports whether the line is a front-end block marker and which: FrontEndTUI, FrontEndGUI or "end".
func blockMarker(line string) (string, bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "<!--") || !strings.HasSuffix(s, "-->") {
		return "", false
	}
	switch k := strings.ToLower(strings.TrimSpace(s[4 : len(s)-3])); k {
	case FrontEndTUI, FrontEndGUI, "end":
		return k, true
	}
	return "", false
}

// FilterBody keeps the parts of a topic body that frontEnd shows: text outside the blocks and the blocks for frontEnd, without the
// markers. With frontEnd "" it only drops the markers.
func FilterBody(body, frontEnd string) string {
	if !strings.Contains(body, "<!--") {
		return body
	}
	var out []string
	cur := ""
	for l := range strings.SplitSeq(body, "\n") {
		if k, ok := blockMarker(l); ok {
			if k == "end" {
				k = ""
			}
			cur = k
			continue
		}
		if cur == "" || frontEnd == "" || cur == frontEnd {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// checkBlocks reports a problem with a body's front-end blocks ("" when there is none): an unknown comment, or a block left open.
func checkBlocks(body string) string {
	open := ""
	for l := range strings.SplitSeq(body, "\n") {
		s := strings.TrimSpace(l)
		if !strings.HasPrefix(s, "<!--") {
			continue
		}
		k, ok := blockMarker(l)
		if !ok {
			return "a comment that is not a front-end marker: " + s
		}
		if k == "end" {
			if open == "" {
				return "<!-- end --> with no block open"
			}
			k = ""
		}
		open = k
	}
	if open != "" {
		return "the <!-- " + open + " --> block is not closed with <!-- end -->"
	}
	return ""
}
