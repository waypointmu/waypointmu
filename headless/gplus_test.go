// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gplus"
)

type discard struct{}

func (discard) Emit(string, any) {}

var _ gui.Emitter = discard{}

// A GMCP+ package in a source folder is presented as a client would present it, with its Lua
// or JavaScript functions, publishes and commands.
func TestGMCPPlusPackage(t *testing.T) {
	for lang, src := range map[string]string{
		"lua": `function title(data) return "Hull " .. data["Char.Vitals"].hp end
function start(api) api:publish("Mine", { n = 1 }) end`,
		"js": `function title(data) { return "Hull " + data["Char.Vitals"].hp; }
function start(api) { api.publish("Mine", { n: 1 }); }`,
	} {
		t.Run(lang, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{
				"mudpackage.json": `{"format":1,"id":"game/hud","kind":"world","version":"1.0.0","title":"HUD","scope":"world",
				  "targets":[{"platform":"gnext","versions":"1","sandbox":"enforced"}],
				  "entries":[{"lang":"` + lang + `","file":"main.` + lang + `","priority":1}],"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
				"main." + lang: src,
				"gmcp.xml": `<gmcp><subscribe pkg="Char.Vitals"/><routes><route kind="room" view="hud"/></routes>
				  <views><view name="hud" reads="Char.Vitals"><layout file="hud.xml" requires=""/></view></views></gmcp>`,
				"hud.xml": `<layout id="hud" version="1"><screen id="hud"><label id="t" text="{fn:title}"/><label id="n" text="{@Mine:n}"/>
				  <label id="x" text="{fn:absent}"/><button id="go" text="Go"><on event="click" cmd="hud.go"/></button><textport/></screen></layout>`,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var mu sync.Mutex
			var reports []string
			var last *gplus.Model
			h, err := New(Options{Emit: discard{}, Report: func(r Report) {
				mu.Lock()
				defer mu.Unlock()
				reports = append(reports, r.Kind+" "+r.Text)
			}, Model: func(m *gplus.Model) {
				mu.Lock()
				defer mu.Unlock()
				last = m
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			info, err := h.Load(Spec{Dir: dir})
			if err != nil {
				if lang == "js" && strings.Contains(err.Error(), "JavaScript") {
					t.Skip(err)
				}
				t.Fatal(err)
			}
			if !info.GMCPPlus {
				t.Fatal("not GMCP+")
			}
			for _, m := range []Message{
				{Type: MsgGMCP, Name: "Player.Place", Data: json.RawMessage(`{"places":[{"kind":"room","id":"1"}]}`)},
				{Type: MsgGMCP, Name: "Char.Vitals", Data: json.RawMessage(`{"hp":7}`)},
			} {
				if err := h.Handle(m); err != nil {
					t.Fatal(err)
				}
			}
			got := map[string]any{}
			if err := h.Presented(func(w *gplus.World) {
				for _, s := range w.Model().Screens {
					for _, n := range s.Nodes {
						got[n.ID] = n.Props["text"]
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			all := slices.Clone(reports)
			mu.Unlock()
			if got["main/t"] != "Hull 7" || got["main/n"] != "1" {
				t.Fatal(got, all)
			}
			if err := h.Handle(Message{Type: MsgLayout, Layout: &gplus.Event{Target: "main/go", Event: "click"}}); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			text := strings.Join(reports, "\n")
			for _, want := range []string{"GNext.Subscribe", `"cmd":"hud.go"`, `"reason":"missing_function"`} {
				if !strings.Contains(text, want) {
					t.Error("no", want, text)
				}
			}
			if last == nil {
				t.Error("no model was emitted")
			}
		})
	}
}
