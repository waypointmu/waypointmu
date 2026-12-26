// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

import (
	"encoding/json"
	"slices"
	"testing"
)

// wpmu.gmcp.on hears the game headless, for a Lua package (which has no JavaScript beside it)
// and for a JavaScript one alike, and stops after events.off.
func TestGMCPOnInBothLanguages(t *testing.T) {
	files := map[string]string{
		"main.lua": `return { start = function(api)
  local h = wpmu.gmcp.on("Char.Vitals", function(name, data) api:log("info", "heard " .. name .. " " .. data.hp) end)
  wpmu.gmcp.on("Room", function(name) api:log("info", "room " .. name) end)
  wpmu.gmcp.on("Test.Stop", function() wpmu.events.off(h) end)
end }`,
		"main.js": `export function start(api) {
  const h = wpmu.gmcp.on("Char.Vitals", (name, data) => api.log("info", "heard " + name + " " + data.hp));
  wpmu.gmcp.on("Room", (name) => api.log("info", "room " + name));
  wpmu.gmcp.on("Test.Stop", () => wpmu.events.off(h));
}`,
	}
	for _, lang := range []string{"lua", "js"} {
		h, r := newHost(t)
		copied := map[string]string{}
		for k, v := range files {
			copied[k] = v
		}
		if _, err := h.Load(Spec{Dir: folder(t, "1.0.0", copied), Lang: lang}); err != nil {
			t.Fatal(lang, err, r.take())
		}
		r.take()
		for _, m := range [][2]string{{"Char.Vitals", `{"hp":42}`}, {"Room.Info", `{}`}, {"Test.Stop", `1`}, {"Char.Vitals", `{"hp":7}`}} {
			if err := h.Handle(Message{Type: MsgGMCP, Name: m[0], Data: json.RawMessage(m[1])}); err != nil {
				t.Fatal(lang, err)
			}
		}
		got := r.take()
		for _, want := range []string{"log info heard gmcp.Char.Vitals 42", "log info room gmcp.Room.Info"} {
			if !slices.Contains(got, want) {
				t.Errorf("%s: no %q in %q", lang, want, got)
			}
		}
		if err := h.Unload(false); err != nil {
			t.Fatal(lang, err)
		}
		r.take()
		if err := h.Handle(Message{Type: MsgGMCP, Name: "Room.Info", Data: json.RawMessage(`{}`)}); err != nil {
			t.Fatal(lang, err)
		}
		if left := r.take(); slices.Contains(left, "log info room gmcp.Room.Info") {
			t.Errorf("%s: an unloaded package still hears: %q", lang, left)
		}
		if slices.Contains(got, "log info heard gmcp.Char.Vitals 7") {
			t.Errorf("%s: heard after events.off: %q", lang, got)
		}
	}
}

// wpmu.line.style in a headless preview recolours the line the model shows.
func TestLineStyleHeadless(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		h, r := newHost(t)
		files := map[string]string{
			"main.lua": `return { start = function() wpmu.triggers.add({pattern = "gold", style = "regex", fn = function() wpmu.line.style({fg = 3}, 0, 4) end}) end }`,
			"main.js":  `export function start() { wpmu.triggers.add({pattern: "gold", style: "regex", fn: () => wpmu.line.style({fg: 3}, 0, 4)}); }`,
		}
		if _, err := h.Load(Spec{Dir: folder(t, "1.0.0", files), Lang: lang}); err != nil {
			t.Fatal(lang, err, r.take())
		}
		if err := h.Handle(Message{Type: MsgGameLine, Text: "gold coins"}); err != nil {
			t.Fatal(lang, err)
		}
		r.waitEvent(t, `"spans":[{"s":"gold","fg":3},{"s":" coins"}]`)
	}
}
