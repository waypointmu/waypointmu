// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"strings"
	"unicode"
)

// PromptSpec is a line of text a package asks the player for (wpmu.dialog.prompt).
type PromptSpec struct {
	Title string `json:"title"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// Prompter shows a PromptSpec to the player for a package in a world and calls done on the engine
// loop, once: with the text and true, or with false when the player cancelled. An error means
// nothing was shown and done is not called.
type Prompter func(world, pkg string, p PromptSpec, done func(text string, ok bool)) error

// Clean is p as a client shows it: one line each, within the limits.
func (p PromptSpec) Clean() PromptSpec {
	line := func(s string, max int) string {
		s = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, s)
		if r := []rune(s); len(r) > max {
			s = string(r[:max])
		}
		return s
	}
	return PromptSpec{Title: line(p.Title, 120), Label: line(p.Label, 300), Value: line(p.Value, 4000)}
}
