// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"sort"

	"github.com/waypointmu/waypointmu/core"
)

// PackagePrompt is a line of text a package asks the player for (wpmu.dialog.prompt), as the window
// shows it (event "wp-prompt").
type PackagePrompt struct {
	ID      int    `json:"id"`
	World   string `json:"world"`
	Package string `json:"package"`
	Title   string `json:"title"`
	Label   string `json:"label"`
	Value   string `json:"value"`
}

type promptState struct {
	n       int
	pending map[int]func(string, bool)
	asked   map[int]PackagePrompt
}

// promptFor is the runtimes' core.Prompter. It is called on the loop. One question per package and
// world at a time, so a package cannot bury the window in them.
func (e *Engine) promptFor(world, pkg string, p core.PromptSpec, done func(string, bool)) error {
	s := &e.prompts
	if s.pending == nil {
		s.pending, s.asked = map[int]func(string, bool){}, map[int]PackagePrompt{}
	}
	for _, q := range s.asked {
		if q.World == world && q.Package == pkg {
			return errors.New("a question of this package is already open")
		}
	}
	s.n++
	q := PackagePrompt{ID: s.n, World: world, Package: pkg, Title: p.Title, Label: p.Label, Value: p.Value}
	s.pending[q.ID], s.asked[q.ID] = done, q
	e.emitOnce("", "wp-prompt", q)
	return nil
}

// PendingPrompts lists the prompts not answered yet (a window that reloads shows them again).
func (e *Engine) PendingPrompts() []PackagePrompt {
	out := []PackagePrompt{}
	_ = e.Do(func() {
		for _, q := range e.prompts.asked {
			out = append(out, q)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AnswerPrompt answers a package's prompt: with text, or ok false for Cancel.
func (e *Engine) AnswerPrompt(id int, ok bool, text string) error {
	var err error
	if derr := e.Do(func() {
		f, found := e.prompts.pending[id]
		if !found {
			err = errors.New("that question was already answered")
			return
		}
		delete(e.prompts.pending, id)
		delete(e.prompts.asked, id)
		e.emitOnce("", "wp-prompt-answered", map[string]any{"id": id})
		f(text, ok)
	}); derr != nil {
		return derr
	}
	return err
}
