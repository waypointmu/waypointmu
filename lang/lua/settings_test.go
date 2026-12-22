// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/world"
)

// confFakeHost adds a world.Book's settings, TF-style preferences and an input line.
type confFakeHost struct {
	*fakeHost
	book  *world.Book
	prefs map[string]string
	text  map[string]string
	sel   bool
	comp  head.Completions
}

func (h *confFakeHost) Setting(w, n string) (string, bool) {
	if v, ok := h.book.Setting(w, n); ok {
		return v, true
	}
	v, ok := h.prefs[n]
	return v, ok
}
func (h *confFakeHost) SetSetting(w, n, v string) error {
	if err := world.CheckScriptWrite(n, v); err != nil {
		return err
	}
	if world.ScriptPrefs[n] {
		h.prefs[n] = v
		return nil
	}
	return h.book.Set(w, n, v)
}
func (h *confFakeHost) UnsetSetting(w, n string) error { h.book.Unset(w, n); return nil }
func (h *confFakeHost) SettingNames(w string) []string {
	var out []string
	for k := range h.book.WorldSettings(w) {
		out = append(out, k)
	}
	return out
}
func (h *confFakeHost) InputLine() head.InputLine            { return h }
func (h *confFakeHost) InputText(w string) string            { return h.text[w] }
func (h *confFakeHost) SetInputText(w, s string)             { h.text[w] = s }
func (h *confFakeHost) AppendInputText(w, s string)          { h.text[w] += s }
func (h *confFakeHost) SelectInputText(string)               { h.sel = true }
func (h *confFakeHost) Completions(string) *head.Completions { return &h.comp }

func newConfRT(t *testing.T) (*Runtime, *confFakeHost) {
	t.Helper()
	base := newFakeHost()
	h := &confFakeHost{fakeHost: base, book: world.NewBook(world.Options{}), prefs: map[string]string{"kecho": "off"}, text: map[string]string{}}
	_ = h.book.Set("w", "via", "direct")
	r := New(h, Options{Clock: base})
	base.rt = r
	t.Cleanup(r.Close)
	return r, h
}

func TestSettingsAPI(t *testing.T) {
	r, h := newConfRT(t)
	if err := r.Exec("w", `
	  assert(wpmu.settings.get("via") == "direct")
	  assert(wpmu.settings.get("kecho") == "off")
	  assert(wpmu.settings.get("nope") == nil)
	  assert(wpmu.settings.set("scriptvar_colour", "blue") == true)
	  assert(wpmu.settings.set("scriptvar_on", true) == true)
	  assert(wpmu.settings.get("scriptvar_on") == "on")
	  assert(wpmu.settings.set("kecho", "on") == true)
	  local ok, err = wpmu.settings.set("via", "elsewhere")
	  assert(ok == nil and err:find("may not change"), err)
	  ok, err = wpmu.settings.set("script_memory", "1")
	  assert(ok == nil, "a script limit was changed")
	  ok, err = wpmu.settings.set("lua_max_instructions", "1")
	  assert(ok == nil, "a script limit was changed")
	  ok, err = wpmu.settings.set("scriptvar_x", "a%;/sh")
	  assert(ok == nil and err:find("printable"), err)
	  ok, err = wpmu.settings.set("scriptvar_x", "line\nbreak")
	  assert(ok == nil)
	  local all = wpmu.settings.list()
	  assert(all.via == "direct" and all.scriptvar_colour == "blue")
	  assert(wpmu.settings.unset("scriptvar_colour") == true)
	  assert(wpmu.settings.get("scriptvar_colour") == nil)
	`); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.book.Setting("w", "via"); v != "direct" {
		t.Fatalf("via changed to %q", v)
	}
	if h.prefs["kecho"] != "on" {
		t.Fatalf("kecho %q", h.prefs["kecho"])
	}
}

func TestInputAPI(t *testing.T) {
	r, h := newConfRT(t)
	if err := r.Exec("w", `
	  assert(wpmu.input.set("look") == true)
	  assert(wpmu.input.append(" north") == true)
	  assert(wpmu.input.get() == "look north")
	  assert(wpmu.input.select() == true)
	  wpmu.input.suggest("Gandalf"); wpmu.input.suggest("Galadriel"); wpmu.input.block("gah")
	  wpmu.input.unsuggest("Galadriel")
	  local c = wpmu.input.completions()
	  assert(#c.suggest == 1 and c.suggest[1] == "Gandalf" and c.block[1] == "gah")
	  wpmu.input.clearBlocks()
	  assert(#wpmu.input.completions().block == 0)
	`); err != nil {
		t.Fatal(err)
	}
	if h.text["w"] != "look north" || !h.sel {
		t.Fatalf("input %q selected %v", h.text["w"], h.sel)
	}
	if got := h.comp.Complete("ga", []string{"garden", "gah"}); strings.Join(got, ",") != "Gandalf,garden,gah" {
		t.Fatalf("complete %v", got)
	}
}

func TestInputAndSettingsWithoutHost(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  local ok, err = wpmu.input.get()
	  wpmu.log(tostring(ok) .. " / " .. err)
	  ok, err = wpmu.settings.get("x")
	  wpmu.log(tostring(ok) .. " / " .. err)
	`)
	lt := h.logText()
	for _, w := range []string{"nil / no input line in this client", "nil / settings are not available in this client"} {
		if !strings.Contains(lt, w) {
			t.Errorf("missing %q in %s", w, lt)
		}
	}
}
