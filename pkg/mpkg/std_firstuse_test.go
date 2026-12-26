// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// ui:theme and ui:arrangement are asked when first used, and a yes starts the package again.
func TestStdScreenPermissionsAreAsked(t *testing.T) {
	for _, name := range []string{"waypointmu-engine/ui:theme", "waypointmu-engine/ui:arrangement"} {
		m, ft, _, repo := stdSetup(t)
		ask := &pendingAsk{}
		pm := perm.NewManager(perm.Options{Records: m, Asker: ask})
		m.o.Perms = func() *perm.Manager { return pm }
		const id = "c/waypointmu/ear"
		man, files := worldPkg(id, "1.0.0", "")
		man = strings.Replace(man, `{"name":"notify","reason":"warn you"}`, `{"name":"`+name+`","reason":"looks"}`, 1)
		repo.Add(man, files)
		done, _ := ok(t)
		m.Install(Request{World: "W", Arg: id}, done)
		g, err := m.Std()
		if err != nil {
			t.Fatal(err)
		}
		r, _ := m.stdGet("W", id)
		h, err := m.stdHost(g, "W", r)
		if err != nil {
			t.Fatal(err)
		}
		if h.Allowed(name) || len(ask.q) != 0 {
			t.Fatal(name, "before use", ask.q)
		}
		if !h.Ask(name) || !h.Ask(name) || len(ask.q) != 1 || h.Allowed(name) {
			t.Fatal(name, "asking", len(ask.q))
		}
		ft.loaded[id] = 9 // a restart unloads and loads: 1 again
		ask.do[0](perm.AllowOnce)
		if ft.loaded[id] != 1 || !h.Allowed(name) {
			t.Fatal(name, "after yes: loaded", ft.loaded[id], h.Allowed(name))
		}
	}
}

// Several questions from one package restart it once, after the last answer.
func TestStdScreenQuestionsRestartOnce(t *testing.T) {
	const theme, places = "waypointmu-engine/ui:theme", "waypointmu-engine/ui:arrangement"
	m, ft, _, repo := stdSetup(t)
	ask := &pendingAsk{}
	pm := perm.NewManager(perm.Options{Records: m, Asker: ask})
	m.o.Perms = func() *perm.Manager { return pm }
	const id = "c/waypointmu/ear"
	man, files := worldPkg(id, "1.0.0", "")
	man = strings.Replace(man, `{"name":"notify","reason":"warn you"}`,
		`{"name":"`+theme+`","reason":"looks"},{"name":"`+places+`","reason":"places"}`, 1)
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	r, _ := m.stdGet("W", id)
	h, err := m.stdHost(g, "W", r)
	if err != nil {
		t.Fatal(err)
	}
	h.Ask(theme)
	h.Ask(places)
	ft.loaded[id] = 9
	for i := 0; i < len(ask.do); i++ { // the second question may only appear once the first is answered
		if ft.loaded[id] != 9 {
			t.Fatal("restarted with a question still open, after", i)
		}
		ask.do[i](perm.AllowOnce)
	}
	if len(ask.do) != 2 || ft.loaded[id] != 1 {
		t.Fatal("questions", len(ask.do), "loaded", ft.loaded[id])
	}
}
