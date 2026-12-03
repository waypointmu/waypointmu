// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"maps"
	"slices"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/world"
)

type jsInput struct {
	text map[string]string
	sel  bool
	comp head.Completions
}

func (i *jsInput) InputText(w string) string            { return i.text[w] }
func (i *jsInput) SetInputText(w, s string)             { i.text[w] = s }
func (i *jsInput) AppendInputText(w, s string)          { i.text[w] += s }
func (i *jsInput) SelectInputText(string)               { i.sel = true }
func (i *jsInput) Completions(string) *head.Completions { return &i.comp }

type jsSettings struct{ book *world.Book }

func (s jsSettings) Setting(w, n string) (string, bool) { return s.book.Setting(w, n) }
func (s jsSettings) SetSetting(w, n, v string) error    { return s.book.Set(w, n, v) }
func (s jsSettings) UnsetSetting(w, n string) error     { s.book.Unset(w, n); return nil }
func (s jsSettings) SettingNames(w string) []string {
	return slices.Sorted(maps.Keys(s.book.WorldSettings(w)))
}

func TestInputAndSettingsAPI(t *testing.T) {
	in := &jsInput{text: map[string]string{}}
	st := jsSettings{book: world.NewBook(world.Options{})}
	_ = st.book.Set("w", "via", "direct")
	g := newRig(t, func(o *Options) { o.Input, o.Settings = in, st })
	g.mustLoad("w", "p", `export function start() {
  wpmu.input.set("look"); wpmu.input.append(" north"); wpmu.input.select();
  wpmu.input.suggest("Gandalf"); wpmu.input.block("gah");
  const c = wpmu.input.completions();
  wpmu.settings.set("scriptvar_seen", true);
  let refused = false;
  try { wpmu.settings.set("via", "x"); } catch (e) { refused = true; }
  wpmu.events.raise("done", wpmu.input.get(), c.suggest[0], c.block[0], wpmu.settings.get("via"), refused, wpmu.settings.list().scriptvar_seen);
}`)
	r, ok := g.bus.find("done")
	if !ok {
		t.Fatalf("no done; logs %v", g.logs)
	}
	want := []any{"look north", "Gandalf", "gah", "direct", true, "on"}
	for i, w := range want {
		if r.args[i] != w {
			t.Errorf("arg %d: %v, want %v", i, r.args[i], w)
		}
	}
	if !in.sel {
		t.Error("not selected")
	}
	if v, _ := st.book.Setting("w", "via"); v != "direct" {
		t.Errorf("via %q", v)
	}
}
