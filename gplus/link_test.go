// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"fmt"
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

type linkHost struct {
	fakeHost
	links    map[string][]string
	calls    []string
	selected []string
}

func (h *linkHost) Links(_, pkg string) []string { return h.links[pkg] }
func (h *linkHost) CallLinked(_, pkg, dep, fn string, _ ...any) (any, error) {
	h.calls = append(h.calls, pkg+" "+dep+" "+fn)
	return "from " + dep, nil
}
func (h *linkHost) Select(_, pkg string, on bool) {
	h.selected = append(h.selected, fmt.Sprint(pkg, " ", on))
}

func lookFiles(look, layout string) map[string]string {
	l := ""
	if look != "" {
		l = `<look id="` + look + `"/>`
	}
	return map[string]string{
		"gmcp.xml": `<gmcp>` + l + `<routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`,
		"v.xml":    `<layout id="v" version="1"><screen id="v">` + layout + `<textport/></screen></layout>`,
	}
}

// What is shared is only what the host says is linked, and a dependency of a dependency is not.
func TestLinksShareOnlyWhatIsLinked(t *testing.T) {
	h := &linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	add := func(id string, files map[string]string) {
		t.Helper()
		if err := w.AddPackage(PackageSpec{ID: id, Dir: write(t, files)}); err != nil {
			t.Fatal(err)
		}
	}
	add("a/base", lookFiles("", `<label id="t" text="base"/>`))
	add("dev/a/look", lookFiles("red", `<label id="t" text="red"/><label id="s" text="{@Secret:x}"/><label id="u" text="{@UI:k}"/><label id="f" text="{fn:f}"/>`))
	if err := w.Publish("a/base", "Secret", map[string]any{"x": "base's"}); err != nil {
		t.Fatal(err)
	}
	place := func(theme string) map[string]*Node {
		w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1", Theme: theme}})
		return nodes(w.Model())
	}
	// not linked: an ordinary package that yields, whatever the theme
	w.set("a/base", "k", "base's UI")
	if n := place("red"); n["main/t"].Props["text"] != "base" || len(h.selected) != 0 {
		t.Fatal("unlinked", n["main/t"].Props, h.selected)
	}
	if _, ok := w.Local("dev/a/look", "Secret"); ok {
		t.Fatal("unlinked reads published data")
	}
	if _, ok := w.Local("dev/a/look", UIPackage); ok {
		t.Fatal("unlinked shares UI")
	}
	h.links["dev/a/look"] = []string{"a/base"}
	w.Relink()
	n := place("red")
	if n["main/t"].Props["text"] != "red" || n["main/s"].Props["text"] != "base's" || n["main/u"].Props["text"] != "base's UI" {
		t.Fatal("linked", n["main/t"].Props, n["main/s"].Props, n["main/u"].Props)
	}
	if !slices.Equal(h.selected, []string{"dev/a/look true"}) {
		t.Fatal(h.selected)
	}
	// the base reads nothing of its dependent
	if err := w.Publish("dev/a/look", "Mine", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Local("a/base", "Mine"); ok {
		t.Fatal("the base reads its dependent")
	}
	// leaving the look drops what its code published
	place("")
	if _, ok := w.published["dev/a/look"]; ok {
		t.Fatal("published data outlived the look")
	}
	// the link ends: it is an ordinary package again, and its code runs as one
	h.selected = nil
	h.links["dev/a/look"] = nil
	w.Relink()
	if n := place("red"); n["main/t"].Props["text"] != "base" || !slices.Contains(h.selected, "dev/a/look true") {
		t.Fatal("after the link", n["main/t"].Props, h.selected)
	}
	// a dependency of a dependency is not linked through it
	h.links["dev/a/look"], h.links["a/base"] = []string{"a/base"}, []string{"a/root"}
	add("a/root", lookFiles("", `<label id="t" text="root"/>`))
	if err := w.Publish("a/root", "Deep", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	w.Relink()
	if _, ok := w.Local("dev/a/look", "Deep"); ok {
		t.Fatal("linked through a dependency")
	}
}

// A linked look package lists and shows only what the places route, by its own routes or its
// dependency's: its own view first.
func TestLinkedNavFollowsThePlaces(t *testing.T) {
	h := &linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{"dev/a/look": {"a/base"}}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	pack := func(id, look, routes, layout string) {
		t.Helper()
		views := ""
		for _, v := range []string{"helm", "log", "far"} {
			views += `<view name="` + v + `"><layout file="v.xml" requires=""/></view>`
		}
		if err := w.AddPackage(PackageSpec{ID: id, Dir: write(t, map[string]string{
			"gmcp.xml": `<gmcp>` + look + `<routes>` + routes + `</routes><views>` + views + `</views></gmcp>`,
			"v.xml":    `<layout id="v" version="1"><screen id="v">` + layout + `<textport/></screen></layout>`,
		})}); err != nil {
			t.Fatal(err)
		}
	}
	pack("a/base", "", `<route kind="room" view="helm"/><route kind="room" view="log"/><route kind="hold" view="far"/>`, ``)
	pack("dev/a/look", `<look id="red"/>`, `<route kind="room" view="helm"/>`,
		`<button id="log" text="l"><on event="click" show="log"/></button><button id="far" text="f"><on event="click" show="far"/></button>`)
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1", Theme: "red"}})
	var nav []string
	for _, n := range w.Model().Nav {
		nav = append(nav, n.Package+" "+n.Name)
	}
	if want := []string{"dev/a/look helm", "a/base log"}; !slices.Equal(nav, want) {
		t.Fatal(nav)
	}
	if err := w.Activate(Event{Target: "main/far", Event: "click"}); err != nil || len(w.shows) != 0 {
		t.Fatal("showed a view of another place", err, w.shows)
	}
	if err := w.Activate(Event{Target: "main/log", Event: "click"}); err != nil {
		t.Fatal(err)
	}
	if s := w.shows[RegionMain]; s.view != "log" || s.pkg.id != "a/base" {
		t.Fatal("the dependency's routed view", s)
	}
}

type readHost struct {
	linkHost
	reads map[string][]string
}

func (h *readHost) ReadLinks(_, pkg string) []string { return h.reads[pkg] }

// A package of another publisher that the base allows only reads it: published data, no UI, no code.
func TestReadOnlyLinkSharesOnlyData(t *testing.T) {
	h := &readHost{linkHost: linkHost{fakeHost: fakeHost{subs: map[string]bool{}}, links: map[string][]string{}},
		reads: map[string][]string{"b/look": {"a/base"}}}
	e := New(Options{Caps: guiCaps, Host: h})
	w := e.Open("s1", "w", "mud.example.org:4000")
	for id, files := range map[string]map[string]string{
		"a/base": lookFiles("", `<label id="t" text="base"/>`),
		"b/look": lookFiles("red", `<label id="t" text="red"/><label id="s" text="{@Secret:x}"/><label id="u" text="{@UI:k}"/><label id="f" text="{fn:f}"/>`),
	} {
		if err := w.AddPackage(PackageSpec{ID: id, Dir: write(t, files)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Publish("a/base", "Secret", map[string]any{"x": "base's"}); err != nil {
		t.Fatal(err)
	}
	w.set("a/base", "k", "base's UI")
	w.Relink()
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1", Theme: "red"}})
	n := nodes(w.Model())
	if n["main/s"].Props["text"] != "base's" {
		t.Fatal("published data is not read", n["main/s"].Props)
	}
	if n["main/u"].Props["text"] == "base's UI" {
		t.Fatal("the base's UI is read across publishers")
	}
	if len(h.calls) != 0 {
		t.Fatalf("code was called across publishers: %v", h.calls)
	}
}
