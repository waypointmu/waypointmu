// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/themes"
)

type fakeThemes struct {
	registered []themes.Theme
	offers     []abi.ThemeOffer
	done       []func(bool)
}

func (f *fakeThemes) ThemeRegister(_ string, t themes.Theme) error {
	f.registered = append(f.registered, t)
	return nil
}
func (f *fakeThemes) ThemeOffer(o abi.ThemeOffer, done func(bool)) error {
	f.offers, f.done = append(f.offers, o), append(f.done, done)
	return nil
}
func (f *fakeThemes) ThemeCurrent(world string) any { return map[string]any{"id": "dark-" + world} }

type themeFakeHost struct {
	*openFakeHost
	th *fakeThemes
}

func (h themeFakeHost) Themes() abi.ThemeHost { return h.th }

// TestLuaTheme: register namespaces and validates a theme, offer hands the player's answer to the
// callback, current reads the theme in effect.
func TestLuaTheme(t *testing.T) {
	h, rt, base := newOpenRig(t)
	th := &fakeThemes{}
	rt.host = themeFakeHost{h, th}
	if err := rt.LoadString("pkg:mapper", `
		local id = wpmu.theme.register({ id = "Night", name = "Night", kind = "dark", base = "dark",
			bg = "#101418", chrome = { accent = "#ff8800" }, effects = { blur = 900, cardOpacity = 0.5, css = "url(x)" } })
		wpmu.var.set("id", id)
		wpmu.theme.offer("Night", function(used) wpmu.var.set("used", tostring(used)) end)
		wpmu.var.set("cur", wpmu.theme.current().id)
		local bad, err = wpmu.theme.register({ id = "x", name = "x", kind = "dark", base = "dark", bg = "url(x)" })
		wpmu.var.set("bad", tostring(bad) .. " " .. tostring(err))
	`); err != nil {
		t.Fatal(err)
	}
	got := func(k string) string {
		return strings.Trim(rt.Inspect("", `wpmu.var.get("`+k+`")`).Values[0].Text, `"`)
	}
	if len(th.registered) != 1 || len(th.offers) != 1 {
		t.Fatalf("registered %d offers %d", len(th.registered), len(th.offers))
	}
	r := th.registered[0]
	if r.ID != got("id") || !strings.HasPrefix(r.ID, "pkg-mapper-") || r.BG != "#101418" || r.Chrome.Accent != "#ff8800" || *r.Effects.Blur != 40 {
		t.Errorf("theme %+v", r)
	}
	if o := th.offers[0]; o.ID != r.ID || o.Client {
		t.Errorf("offer %+v", o)
	}
	th.done[0](true)
	base.advance(time.Millisecond)
	base.advance(time.Millisecond)
	if got("used") != "true" || !strings.HasPrefix(got("cur"), "dark-") || !strings.Contains(got("bad"), "bg") {
		t.Errorf("used %q cur %q bad %q", got("used"), got("cur"), got("bad"))
	}
}
