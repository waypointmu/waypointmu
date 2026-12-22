// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"slices"
	"strings"
)

// Inline front-end blocks: part of a shared topic written for one front end only. Each marker is an HTML comment on a line of its own, so
// a plain Markdown viewer hides the markers and shows both versions, while ParseFor keeps only the version for its front end:
//
//	<!-- tui -->
//	Press Ctrl-O to open the world list.
//	<!-- gui -->
//	Choose World > Open in the menu.
//	<!-- web -->
//	Use the World menu at the top of the page.
//	<!-- mobile -->
//	Tap the menu button.
//	<!-- end -->
//
// A block runs from its marker to the next marker; <!-- end --> returns to text for both. Blocks do not nest.

// blockMarker reports whether the line is a front-end block marker and which: one of FrontEnds or "end".
func blockMarker(line string) (string, bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "<!--") || !strings.HasSuffix(s, "-->") {
		return "", false
	}
	k := strings.ToLower(strings.TrimSpace(s[4 : len(s)-3]))
	if k == "end" || slices.Contains(FrontEnds, k) {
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

// BlocksFor lists the front ends that have at least one inline block in body (in FrontEnds order).
func BlocksFor(body string) []string {
	have := map[string]bool{}
	for l := range strings.SplitSeq(body, "\n") {
		if k, ok := blockMarker(l); ok && k != "end" {
			have[k] = true
		}
	}
	var out []string
	for _, f := range FrontEnds {
		if have[f] {
			out = append(out, f)
		}
	}
	return out
}

// TopicsThatWebLosesFromGui is the migration check for the web client no longer borrowing the desktop's help: it lists the topics
// marked only: gui (and not web), and the topics of the index that have a <!-- gui --> block but no <!-- web --> block, which the web
// client used to show and no longer does. The content owners decide which of them become only: gui, web (or get a web block).
// ix should be the all-front-ends Index (Parse).
func TopicsThatWebLosesFromGui(ix *Index) (onlyGui, guiBlocks []string) {
	for _, t := range ix.Topics {
		if t.Only != "" && t.ForFrontEnd(FrontEndGUI) && !t.ForFrontEnd(FrontEndWeb) {
			onlyGui = append(onlyGui, t.File)
		}
		if t.Only != "" && !t.ForFrontEnd(FrontEndGUI) {
			continue
		}
		if b := BlocksFor(t.Body); slices.Contains(b, FrontEndGUI) && !slices.Contains(b, FrontEndWeb) {
			guiBlocks = append(guiBlocks, t.File)
		}
	}
	return
}
