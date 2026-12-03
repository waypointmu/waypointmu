// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"maps"
	"slices"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/world"
)

// fakeConf is the fake host's settings and input line, over the real engine types: a world.Book
// holds the /worldset values (as wpmu's does), a map the client preferences (TF variables), and
// one input line per world with its head.Completions.
type fakeConf struct {
	book   *world.Book
	prefs  map[string]string
	inputs map[string]*fakeInput
}

type fakeInput struct {
	text     string
	selected bool
	comp     head.Completions
}

func (h *fakeHost) cf() *fakeConf {
	if h.conf == nil {
		h.conf = &fakeConf{book: world.NewBook(world.Options{}), prefs: map[string]string{}, inputs: map[string]*fakeInput{}}
	}
	return h.conf
}

// lua.SettingsHost

func (h *fakeHost) Setting(w, name string) (string, bool) {
	if v, ok := h.cf().book.Setting(w, name); ok {
		return v, true
	}
	v, ok := h.cf().prefs[name]
	return v, ok
}

func (h *fakeHost) SetSetting(w, name, value string) error {
	if err := world.CheckScriptWrite(name, value); err != nil {
		return err
	}
	if world.ScriptPrefs[name] {
		h.cf().prefs[name] = value
		return nil
	}
	return h.cf().book.Set(w, name, value)
}

func (h *fakeHost) UnsetSetting(w, name string) error {
	if err := world.CheckScriptWrite(name, ""); err != nil {
		return err
	}
	h.cf().book.Unset(w, name)
	return nil
}

func (h *fakeHost) SettingNames(w string) []string {
	return slices.Sorted(maps.Keys(h.cf().book.WorldSettings(w)))
}

// lua.InputHost: the host is its own head.InputLine.

func (h *fakeHost) InputLine() head.InputLine { return h }

func (h *fakeHost) input(w string) *fakeInput {
	in := h.cf().inputs[w]
	if in == nil {
		in = &fakeInput{}
		h.cf().inputs[w] = in
	}
	return in
}

func (h *fakeHost) InputText(w string) string { return h.input(w).text }
func (h *fakeHost) SetInputText(w, text string) {
	in := h.input(w)
	in.text, in.selected = text, false
}
func (h *fakeHost) AppendInputText(w, text string) {
	in := h.input(w)
	in.text += text
	in.selected = false
}
func (h *fakeHost) SelectInputText(w string)               { h.input(w).selected = true }
func (h *fakeHost) Completions(w string) *head.Completions { return &h.input(w).comp }
