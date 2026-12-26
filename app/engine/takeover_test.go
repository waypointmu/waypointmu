// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const takeoverJSON = `{"version":1,"panels":[
 {"role":"map","window":"ascii","source":"custom","title":"Their map"},
 {"role":"chat","window":"quest","source":"platform","title":"Comms"},
 {"role":"gauge","window":"win:vitals","source":"platform","title":"Vitals"},
 {"role":"", "window":"x"}]}`

// A world package's screen applies by default: the client's panel for a platform widget, the
// package's for its own; what the player arranged wins; disabling puts back what was there.
func TestWorldPackageScreen(t *testing.T) {
	e, _ := newEngine(t)
	e.roleSource = func(string, string) []roleDecl {
		return []roleDecl{{ID: "c/waypointmu/waypoint-chat"}, {ID: "c/waypointmu/waypoint-mapper"}, {ID: "game", Kind: "world", Takeover: []byte(takeoverJSON)}}
	}
	on := true
	e.ownerEnabled = func(string, string) bool { return on }
	e.ownerKind = func(_, id string) string {
		if id == "addon" {
			return "app"
		}
		return "world"
	}
	_ = e.Do(func() {
		has := func(w, sub string) bool {
			var b bytes.Buffer
			_ = json.Compact(&b, []byte(e.widgetsOf(w)))
			return strings.Contains(b.String(), sub)
		}
		if ok, err := e.packageLayout("w", "pkg:addon", []byte(strings.Replace(pkgLayout, "win:map", "win:ascii", 1))); err != nil || ok || e.widgetsOf("w") != "" {
			t.Fatal("a package that is not a world's laid it out", ok, err)
		}
		if ok, err := e.packageLayout("w", "pkg:game", []byte(strings.Replace(pkgLayout, "win:map", "win:ascii", 1))); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if ok, err := e.packageLayout("y", "pkg:game", []byte(strings.Replace(pkgLayout, "win:map", "win:ascii", 1))); err != nil || !ok {
			t.Fatal(ok, err)
		}
		on = false // untouched, and the package is disabled: all of it goes
		e.checkPackageLayout("y")
		on = true
		if e.widgetsOf("y") != "" {
			t.Fatal("not restored:", e.widgetsOf("y"))
		}
		// chat is a platform widget: ours in its place; their map is their own: our mapper's closes
		if !has("w", `"win:waypoint-chat"`) || !has("w", `"closed":["win:map","win:waypoint-room","win:quest"]`) || !has("w", `"tabs":["win:ascii"]`) {
			t.Fatal(e.widgetsOf("w"))
		}
		// a saved copy (what FavLayouts keeps: the arrangement as read) comes back with its stacks, the
		// front tabs and the closed windows, and then wins over the package
		saved := e.widgetsOf("w")
		if err := e.writeWidgets("w", json.RawMessage(`{"v":1,"mode":"snap","root":{"kind":"text"},"input":"full"}`)); err != nil {
			t.Fatal(err)
		}
		if err := e.writeWidgets("w", json.RawMessage(saved)); err != nil {
			t.Fatal(err)
		}
		if !sameLayout([]byte(e.widgetsOf("w")), []byte(saved)) || !has("w", `"tabs":["win:waypoint-chat","win:campaign"]`) || !has("w", `"active":"win:waypoint-chat"`) {
			t.Fatal("saved layout came back as", e.widgetsOf("w"))
		}
		edited := json.RawMessage(strings.Replace(saved, `"win:campaign"`, `"win:mine"`, 1))
		if err := e.writeWidgets("w", edited); err != nil {
			t.Fatal(err)
		}
		if ok, err := e.packageLayout("w", "pkg:game", []byte(strings.Replace(pkgLayout, "win:map", "win:ascii", 1))); err != nil || ok || !has("w", `"win:mine"`) {
			t.Fatal("the package replaced the player's arrangement", ok, err)
		}
		if err := e.writeWidgets("w", json.RawMessage(saved)); err != nil {
			t.Fatal(err)
		}
		on = false // disabled: the screen goes
		e.checkPackageLayout("w")
		if has("w", `"win:map"`) {
			t.Fatal("the client's window stays closed:", e.widgetsOf("w"))
		}
	})
	// a player who had arranged the world keeps theirs, and may take the package's
	mine := `{"v":1,"mode":"snap","root":{"kind":"text"},"input":"full"}`
	if err := e.SetWidgetLayout("x", mine); err != nil {
		t.Fatal(err)
	}
	on = true
	_ = e.Do(func() {
		if ok, err := e.packageLayout("x", "pkg:game", []byte(strings.Replace(pkgLayout, "win:map", "win:ascii", 1))); err != nil || ok {
			t.Fatal("the player's arrangement was overridden", ok, err)
		}
		e.layoutMessage(map[string]any{"event": "use", "session": "x"})
		if !strings.Contains(e.widgetsOf("x"), "win:waypoint-chat") {
			t.Fatal(e.widgetsOf("x"))
		}
	})
}

// A package that also uses the client's own map keeps it, tabbed and starred entries are matched.
func TestScreenEntries(t *testing.T) {
	panels := parseTakeover([]byte(`{"version":1,"panels":[{"role":"map","window":"map","source":"platform"},
 {"role":"map","window":"mf-ascii","source":"custom"},{"role":"chat","window":"mf-talk","source":"platform"},
 {"role":"other","window":"slug/ panel *","source":"custom"}]}`))
	for i := range panels {
		panels[i].Ours, panels[i].Choice = panels[i].Role != "other", "theirs"
	}
	panels[2].Choice = "ours"
	if !panels[3].matches("win:slug/ panel 2") || !panels[2].matches("win:mf-talk-tells") || panels[2].matches("win:mf-talker") {
		t.Fatal("matching")
	}
	out, hid := applyTakeover(json.RawMessage(`{"root":{"kind":"region","id":"a","tabs":["win:map","win:mf-ascii","win:mf-talk-all","win:mf-talk-tells"],"active":"win:mf-talk-tells"}}`), panels)
	if len(hid) != 1 || hid[0] != "win:waypoint-room" || !strings.Contains(string(out), `"tabs":["win:map","win:mf-ascii","win:waypoint-chat"]`) || !strings.Contains(string(out), `"active":"win:waypoint-chat"`) {
		t.Fatal(string(out), hid)
	}
}
