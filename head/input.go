// SPDX-License-Identifier: GPL-3.0-or-later

package head

import (
	"sort"
	"strings"
)

// InputLine is a world's input line in the front end: the bar the player types commands into.
// Scripts reach it through wpmu.input (Lua and JS) and Mudlet's command-line functions
// (printCmdLine, getCmdLine, appendCmdLine, clearCmdLine, selectCmdLineText, the suggestion and
// blacklist functions; docs/design/03-go-client-api.md, "head: the input line"). wpmu implements
// it over its terminal input line, the WaypointMU Client over its input box. Every method runs on
// the engine loop.
//
// While the game asks for hidden input (it has taken telnet ECHO: a password prompt), the text
// is never readable: InputText answers "", and text set or appended goes to what the player is
// typing unseen, as Mudlet's hidden-input box does.
type InputLine interface {
	// InputText is the text in world's input line ("" while hidden input is asked for).
	InputText(world string) string
	// SetInputText replaces it (Mudlet's printCmdLine; "" clears it).
	SetInputText(world, text string)
	// AppendInputText adds text at its end (appendCmdLine).
	AppendInputText(world, text string)
	// SelectInputText selects all of it (selectCmdLineText).
	SelectInputText(world string)
	// Completions are world's extra Tab-completion words and blocked words. The front end owns
	// them (its Tab completion reads them); scripts change them through this pointer, on the
	// loop. Never nil.
	Completions(world string) *Completions
}

// Completions are a world's extra Tab-completion words and the words never completed, as scripts
// change them (addCmdLineSuggestion, addCmdLineBlacklist; wpmu.input.suggest, block). The zero
// value is empty and ready.
type Completions struct {
	suggest map[string]bool
	block   map[string]bool
}

// CompletionList names one of the two lists.
type CompletionList int

// The lists.
const (
	Suggest CompletionList = iota // words offered
	Block                         // words never offered
)

func (c *Completions) set(l CompletionList) *map[string]bool {
	if l == Block {
		return &c.block
	}
	return &c.suggest
}

// Add puts word on list l.
func (c *Completions) Add(l CompletionList, word string) {
	m := c.set(l)
	if *m == nil {
		*m = map[string]bool{}
	}
	(*m)[word] = true
}

// Remove takes word off list l.
func (c *Completions) Remove(l CompletionList, word string) { delete(*c.set(l), word) }

// Clear empties list l.
func (c *Completions) Clear(l CompletionList) { *c.set(l) = nil }

// List is list l, sorted.
func (c *Completions) List(l CompletionList) []string {
	m := *c.set(l)
	out := make([]string, 0, len(m))
	for w := range m {
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

// Complete is what Tab completion offers for prefix: the suggestions, then the words of from (a
// front end's own candidates, such as words seen in the output), that start with prefix
// (case-insensitively), without blocked words or duplicates, in that order.
func (c *Completions) Complete(prefix string, from []string) []string {
	p := strings.ToLower(prefix)
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		if seen[w] || c.block[w] || !strings.HasPrefix(strings.ToLower(w), p) {
			return
		}
		seen[w] = true
		out = append(out, w)
	}
	for _, w := range c.List(Suggest) {
		add(w)
	}
	for _, w := range from {
		add(w)
	}
	return out
}
