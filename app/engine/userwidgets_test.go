// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/widgetset"
)

// A widget that loads a script of the player's: nothing of it runs while it is off, on loads it
// for the world and off unloads it live, in JavaScript and in Lua.
func TestUserWidgetScripts(t *testing.T) {
	for lang, src := range map[string]string{
		"js":  `export function start() { wpmu.triggers.add({ pattern: "Bridge", fn: () => { wpmu.echo("widget saw it"); } }); wpmu.echo("widget started"); }`,
		"lua": `wpmu.trigger{match = "Bridge", fn = function() wpmu.echo("widget saw it") end}`,
	} {
		t.Run(lang, func(t *testing.T) {
			g := newFakeGame(t)
			e, r := newEngine(t)
			if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port()}); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "greeting", func() bool { return r.has("w|game|Welcome to the test game.") })
			p := filepath.Join(t.TempDir(), "hp."+lang)
			if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			type_ := func(s string) { e.PlayerSend("w", s) }
			type_("/widget new hp " + p)
			eventually(t, r, "defined", func() bool { return r.has("Widget hp is defined") })

			e.Head().SendLine("w", "/widget on hp")
			eventually(t, r, "a line that is not the player's is refused", func() bool { return r.has("works only when you type it yourself") })
			loaded := func() bool {
				l, err := e.UserWidgetList("w")
				if err != nil || len(l.Widgets) == 0 {
					t.Fatalf("%v %+v", err, l)
				}
				return ownWidget(l, "hp").Loaded
			}
			if loaded() {
				t.Fatal("loaded while off")
			}
			type_("/widget on hp")
			eventually(t, r, "on", loaded)
			seen := func() int { return strings.Count(r.dump(), "widget saw it") }
			eventually(t, r, "it runs", func() bool {
				e.Head().SendLine("w", "look")
				time.Sleep(100 * time.Millisecond)
				return seen() > 0
			})
			type_("/widget off hp")
			eventually(t, r, "off", func() bool { return !loaded() && r.has("hp is off in w") })
			time.Sleep(300 * time.Millisecond)
			before, views := seen(), strings.Count(r.dump(), "You see a viewscreen.")
			e.Head().SendLine("w", "look")
			eventually(t, r, "another look", func() bool { return strings.Count(r.dump(), "You see a viewscreen.") > views })
			time.Sleep(300 * time.Millisecond)
			if seen() != before {
				t.Fatalf("it still runs after /widget off\n%s", r.dump())
			}

			// wpmu.use from the player's own code switches it on again
			if lang == "js" {
				type_(`/js wpmu.use("hp")`)
			} else {
				type_(`/lua wpmu.use("hp")`)
			}
			eventually(t, r, "wpmu.use", loaded)
		})
	}
}

// The window is told which windows a widget's script has open (it puts them in the chosen region),
// and switching the widget off closes them.
func TestUserWidgetWindows(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("w|game|Welcome to the test game.") })
	p := filepath.Join(t.TempDir(), "side.js")
	src := `export function start() {
  wpmu.ui.wm.window({ id: "side", title: "Side", surface: "dock" }, wpmu.ui.Label({ text: "hello" }));
}`
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	e.PlayerSend("w", "/widget new side "+p+" left")
	eventually(t, r, "defined", func() bool { return r.has("Widget side is defined") })
	e.PlayerSend("w", "/widget on side")
	windows := func() []string {
		l, err := e.UserWidgetList("w")
		if err != nil {
			t.Fatalf("%v %+v", err, l)
		}
		return ownWidget(l, "side").Windows
	}
	eventually(t, r, "its window", func() bool { return len(windows()) == 1 })
	e.PlayerSend("w", "/widget off side")
	eventually(t, r, "closed", func() bool {
		n := -1
		_ = e.Do(func() { n = len(e.sc.wms["w"].Windows("")) })
		return len(windows()) == 0 && n >= 0
	})
	var left []string
	_ = e.Do(func() {
		for _, win := range e.sc.wms["w"].Windows("") {
			if win.Spec.ID == "side" {
				left = append(left, string(win.Owner))
			}
		}
	})
	if len(left) != 0 {
		t.Fatalf("the window is still there after /widget off: %v", left)
	}
}

// ownWidget is the player's widget id (the built-in ones are listed too).
func ownWidget(l UserWidgets, id string) UserWidget {
	for _, w := range l.Widgets {
		if w.ID == id {
			return w
		}
	}
	return UserWidget{}
}

// A text rule is evaluated on ordinary game lines (no GMCP at all), an exact-world rule follows
// the saved world's id, and a first-party widget whose package is missing is offered with the
// registry name to install it by.
func TestUserWidgetRulesInTheEngine(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	stdWidgets(t, e, r, "chat", "map")
	if _, err := e.Connect(WorldSpec{ID: "w-42", Name: "w", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("w|game|Welcome to the test game.") })
	chat := func() UserWidget {
		l, err := e.UserWidgetList("w")
		if err != nil {
			t.Fatal(err)
		}
		return ownWidget(l, "chat")
	}
	d := chat().Def
	d.When = &widgetset.Node{Kind: widgetset.RuleText, Values: []string{"viewscreen"}}
	if err := e.UserWidgetSave(d, "chat"); err != nil {
		t.Fatal(err)
	}
	if w := chat(); w.Suggested || w.Auto || w.Package != "dev/me/chat" || w.Missing != "" {
		t.Fatalf("%+v", w)
	}
	e.PlayerSend("w", "look")
	eventually(t, r, "shown from plain text", func() bool { return chat().Auto })
	if w := chat(); !strings.Contains(w.Why, "matched") || !w.Overridden {
		t.Fatalf("%+v", w)
	}
	if err := e.UserWidgetApplyDefaults("chat"); err != nil {
		t.Fatal(err)
	}
	if w := chat(); w.Overridden || w.Auto || w.Suggested {
		t.Fatalf("defaults: %+v", w)
	}
	m := func() UserWidget {
		l, _ := e.UserWidgetList("w")
		return ownWidget(l, "map")
	}
	d = m().Def
	d.When = &widgetset.Node{Op: "any", Items: []widgetset.Node{{Kind: widgetset.RuleWorld, Values: []string{"w-42"}}}}
	d.Never = &widgetset.Node{Kind: widgetset.RuleGame, Values: []string{"mush", "diku", "lp", "tiny"}}
	if err := e.UserWidgetSave(d, "map"); err != nil {
		t.Fatal(err)
	}
	if !m().Auto {
		t.Fatalf("exact world by id: %+v", m())
	}
}

// Nothing is listed for a package that is not installed: no Room & Inventory, no map, no chat, and
// no install path in the Widget Manager. Installing a package that declares a widget lists it.
func TestWidgetsComeOnlyFromInstalledPackages(t *testing.T) {
	e, r := newEngine(t)
	l, err := e.UserWidgetList("")
	if err != nil || len(l.Widgets) != 0 {
		t.Fatalf("%v %+v", err, l.Widgets)
	}
	stdWidgets(t, e, r, "room")
	l, err = e.UserWidgetList("")
	if err != nil {
		t.Fatal(err)
	}
	w := ownWidget(l, "room")
	if w.ID != "room" || w.Package != "dev/me/room" || w.Region != "right" || !w.BuiltIn || w.Missing != "" || len(l.Widgets) != 1 {
		t.Fatalf("%+v", l.Widgets)
	}
}
