//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

type fakeWidgets struct {
	on    map[string]bool
	rules string
}

func (f *fakeWidgets) WidgetList(world string) ([]WidgetInfo, error) {
	return []WidgetInfo{{ID: "chat", Name: "Chat", BuiltIn: true, On: f.on[world+"/chat"], Rules: "suggested when the game sends Comm.Channel"}}, nil
}
func (f *fakeWidgets) WidgetSwitch(world, id string, on bool) error {
	f.on[world+"/"+id] = on
	return nil
}
func (f *fakeWidgets) WidgetRules(id string) (json.RawMessage, error) {
	return json.RawMessage(f.rules), nil
}
func (f *fakeWidgets) WidgetSetRules(id string, r json.RawMessage) error {
	f.rules = string(r)
	return nil
}

// wpmu.widgets: needs ui:widgets; a world package acts on its own world; rules.set is for
// client-level extensions only.
func TestWidgetsAPI(t *testing.T) {
	h := &fakeWidgets{on: map[string]bool{}, rules: `{"when":{"kind":"oob","values":["Comm.Channel"]},"never":{"kind":"game","values":["mush"]}}`}
	c := &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.AllowOnce}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { done(perm.DenyAnswer) })})
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front = c.pm, "gui"
		o.Storage = NewStores(t.TempDir()).Open
		o.Widgets = h
	})
	load := func(id string, caps ...perm.Capability) *Realm {
		p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: "alpha"}
		c.pm.SetManifest(p, caps)
		for _, k := range caps {
			if err := c.pm.Grant(p, k, true); err != nil {
				t.Fatal(err)
			}
		}
		var realm *Realm
		c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"}, func(r *Realm, err error) {
			if err != nil {
				t.Fatal(err)
			}
			realm = r
		})
		c.loop.RunUntilIdle()
		return realm
	}
	if got := c.run(load("none"), `wpmu.widgets.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("without ui:widgets: %s", got)
	}
	r := load("w", perm.UIWidgets)
	if got := c.run(r, `wpmu.widgets.list()`); !strings.Contains(got, `"chat"`) || !strings.Contains(got, "Comm.Channel") {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.widgets.set("alpha", "chat", true)`); got != "null" || !h.on["alpha/chat"] {
		t.Fatalf("%s %v", got, h.on)
	}
	if got := c.run(r, `wpmu.widgets.set("beta", "chat", true)`); !strings.Contains(got, "own world only") || h.on["beta/chat"] {
		t.Fatalf("another world: %s", got)
	}
	if got := c.run(r, `wpmu.widgets.rules.get("chat")`); !strings.Contains(got, `"never"`) || !strings.Contains(got, "mush") {
		t.Fatal(got)
	}
	if got := c.run(r, `wpmu.widgets.rules.set("chat", {when: {kind: "text", values: ["x"]}})`); !strings.Contains(got, "client-level") || strings.Contains(h.rules, `"text"`) {
		t.Fatalf("a world package changes no rules: %s", got)
	}
	ext := c.extension(true, "c/waypointmu/ext", `export function start() {}`, perm.UIWidgets, perm.UIWorlds)
	if got := c.run(ext, `wpmu.widgets.list()`); !strings.HasPrefix(got, "error") {
		t.Fatalf("a client-level extension names the world: %s", got)
	}
	if got := c.run(ext, `wpmu.widgets.list({world: "alpha"})`); !strings.Contains(got, `"chat"`) {
		t.Fatal(got)
	}
	if got := c.run(ext, `wpmu.widgets.rules.set("chat", {when: {op: "any", items: [{kind: "game", values: ["tiny.mush", "diku"]}]}})`); got != "null" || !strings.Contains(h.rules, "tiny.mush") {
		t.Fatalf("%s %+v", got, h.rules)
	}
}
