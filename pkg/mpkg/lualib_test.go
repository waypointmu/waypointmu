// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg"
)

// fakeLibs is the client's library store: mudlet-lua is 289 KiB, GPL-2.0.
type fakeLibs struct {
	usable      map[string]bool
	interactive bool
	offline     bool
	fetched     []string
	offers      []string // why
	offerResult string
}

func (f *fakeLibs) Usable(id string) bool { return f.usable[id] }
func (f *fakeLibs) Lookup(id string, done func(pkg.Missing, error)) {
	if f.offline {
		done(pkg.Missing{}, errors.New("offline"))
		return
	}
	done(pkg.Missing{Need: pkg.Need{ID: id}, Release: pkg.Release{Version: "5.1.2", Size: 289 << 10, Licence: "GPL-2.0", URL: "https://example/mudlet-lua.wpk"}}, nil)
}
func (f *fakeLibs) Fetch(m pkg.Missing, done func(pkg.Found, error)) {
	f.fetched = append(f.fetched, m.Need.ID)
	f.usable[m.Need.ID] = true
	done(pkg.Found{ID: m.Need.ID}, nil)
}
func (f *fakeLibs) Offer(id, why string, done func(string)) {
	f.offers = append(f.offers, why)
	if f.offerResult == "installed" {
		f.usable[id] = true
	}
	done(f.offerResult)
}
func (f *fakeLibs) Interactive() bool { return f.interactive }

// choiceAsker says yes to installs and answers the Lua library question with mudlet.
type choiceAsker struct {
	mudlet bool
	asked  []Consent
}

func (a *choiceAsker) Confirm(c Consent, f func(bool)) {
	a.asked = append(a.asked, c)
	if c.Question == QuestionLuaLibrary {
		f(a.mudlet)
		return
	}
	f(true)
}

type luaRig struct {
	m        *Manager
	st       *switchTarget
	libs     *fakeLibs
	switches int
	src      string
}

func newLuaRig(t *testing.T, ask Asker, libs *fakeLibs) *luaRig {
	r := &luaRig{st: &switchTarget{fakeTarget: &fakeTarget{loaded: map[string]int{}}}, libs: libs}
	r.m = NewManager(Options{DataDir: t.TempDir(), Asker: ask, Libraries: libs, Target: func(string) Target { return r.st },
		MudletMode: func(world string) bool {
			if !r.m.WantsMudlet(world) || !libs.usable[MudletLuaID] {
				return false // what a client does: no Mudlet mode without the library
			}
			r.switches++
			r.st.on = true
			r.m.Attach(world, r.st)
			return true
		}})
	r.src = writeLuaPack(t, "pack")
	return r
}

func writeLuaPack(t *testing.T, name string) string {
	src := filepath.Join(t.TempDir(), name+".mpackage")
	if err := os.WriteFile(src, makeZip(t, map[string]string{"config.lua": "mpackage='" + name + "'", name + ".xml": sampleXML}), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

func (r *luaRig) install(t *testing.T, world, src string) string {
	t.Helper()
	var msg string
	var gotErr error
	r.m.Install(Request{World: world, Arg: src}, func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil {
		t.Fatalf("install: %q %v", msg, gotErr)
	}
	return msg
}

func (r *luaRig) entryMode(id string) string {
	e, _ := r.m.Library().Entry(id)
	return needsMode(e.Needs)
}

// Installing a Mudlet package asks which library, recommends Mudlet's with its size and licence,
// says honestly that ours cannot run it yet, and downloads Mudlet's on that answer.
func TestInstallAsksLuaLibraryAndFetchesMudlets(t *testing.T) {
	ask := &choiceAsker{mudlet: true}
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, ask, libs)
	msg := r.install(t, "W", r.src)
	if len(ask.asked) != 2 || ask.asked[1].Question != QuestionLuaLibrary {
		t.Fatalf("questions %+v", ask.asked)
	}
	c := ask.asked[1]
	if !strings.Contains(c.Title, "was written for Mudlet") ||
		!strings.Contains(c.Yes, "download mudlet-lua 5.1.2, 289 KiB, GPL-2.0; recommended for Mudlet packages") ||
		!strings.Contains(c.No, "WaypointMU's own libraries") {
		t.Fatalf("consent %+v", c)
	}
	if lines := strings.Join(c.Lines, "\n"); !strings.Contains(lines, "It cannot run this package yet") || !strings.Contains(lines, "Geyser") {
		t.Fatalf("not honest about our library: %s", lines)
	}
	if strings.Join(libs.fetched, " ") != MudletLuaID || r.entryMode("pack") != LuaMudlet {
		t.Fatalf("fetched %v, needs %q", libs.fetched, r.entryMode("pack"))
	}
	if r.switches != 1 || r.st.loaded["pack"] != 1 || !strings.Contains(msg, "now runs Mudlet mode") {
		t.Fatalf("mode switches %d, loaded %v, msg %q", r.switches, r.st.loaded, msg)
	}
	// a second Mudlet package in the world joins the first: no question
	ask.asked = nil
	r.install(t, "W", writeLuaPack(t, "second"))
	if len(ask.asked) != 1 || r.entryMode("second") != LuaMudlet {
		t.Fatalf("second package: questions %+v, needs %q", ask.asked, r.entryMode("second"))
	}
}

// Choosing WaypointMU's own: nothing downloaded, the world stays native, the package waits and
// says why.
func TestInstallChoosingOurLibrary(t *testing.T) {
	ask := &choiceAsker{mudlet: false}
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, ask, libs)
	msg := r.install(t, "W", r.src)
	if len(libs.fetched) != 0 || r.entryMode("pack") != LuaWPMU || r.m.WantsMudlet("W") || r.m.LuaLibrary("W") != LuaWPMU {
		t.Fatalf("fetched %v, needs %q", libs.fetched, r.entryMode("pack"))
	}
	if r.switches != 0 || !strings.Contains(msg, "cannot run it yet") || !strings.Contains(msg, "/package needs pack mudlet") {
		t.Fatalf("switches %d, msg %q", r.switches, msg)
	}
	if rec, _ := r.m.Get("W", "pack"); !rec.Enabled {
		t.Fatalf("record %+v", rec)
	}
	// the choice is the package's: installing it in another world asks nothing
	ask.asked = nil
	r.install(t, "V", r.src)
	for _, c := range ask.asked {
		if c.Question == QuestionLuaLibrary {
			t.Fatal("asked again for a package that has a choice")
		}
	}
}

// With nobody to ask, the recommendation is recorded and nothing is downloaded.
func TestInstallWithoutAPersonRecordsTheRecommendation(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: false}
	r := newLuaRig(t, nil, libs)
	var msg string
	r.m.Install(Request{World: "W", Arg: r.src}, func(s string, err error) { msg = s })
	if !r.m.Commands().Answer("W", true) { // the install consent itself, answered on the text prompt
		t.Fatal("no install question")
	}
	if _, pending := r.m.Commands().Pending("W"); pending {
		t.Fatal("a second question waits")
	}
	if len(libs.fetched) != 0 || r.entryMode("pack") != LuaMudlet || !strings.Contains(msg, "not downloaded without your consent") {
		t.Fatalf("fetched %v needs %q msg %q", libs.fetched, r.entryMode("pack"), msg)
	}
}

// The registry cannot be reached: the question still comes, the choice is kept, and the library
// is offered when the world loads.
func TestInstallOfflineKeepsChoice(t *testing.T) {
	ask := &choiceAsker{mudlet: true}
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true, offline: true}
	r := newLuaRig(t, ask, libs)
	msg := r.install(t, "W", r.src)
	if len(ask.asked) != 2 || !strings.Contains(ask.asked[1].Yes, "the registry cannot be reached now") {
		t.Fatalf("questions %+v", ask.asked)
	}
	if r.entryMode("pack") != LuaMudlet || !strings.Contains(msg, "offered again when W loads") {
		t.Fatalf("needs %q msg %q", r.entryMode("pack"), msg)
	}
	libs.offline, libs.offerResult = false, "installed"
	var ok bool
	r.m.EnsureLua("W", func(b bool) { ok = b })
	if !ok || len(libs.offers) != 1 || !strings.Contains(libs.offers[0], "(pack)") {
		t.Fatalf("EnsureLua %v offers %v", ok, libs.offers)
	}
}

func TestEnsureLuaNotNeeded(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: false}, libs)
	r.install(t, "W", r.src)
	called := false
	r.m.EnsureLua("W", func(b bool) { called = true })
	r.m.EnsureLua("empty", func(b bool) { called = called && !b })
	if !called || len(libs.offers) != 0 {
		t.Fatalf("offered for a world that chose ours: %v", libs.offers)
	}
}

// Without Options.Libraries (a client not updated): no question, Mudlet packages need Mudlet's
// library as before.
func TestNoLibrariesNoQuestion(t *testing.T) {
	ask := &choiceAsker{mudlet: false}
	m, _, _ := newTestManager(t, ask)
	src := writeLuaPack(t, "pack")
	m.Install(Request{World: "W", Arg: src}, func(string, error) {})
	if len(ask.asked) != 1 || !m.WantsMudlet("W") {
		t.Fatalf("questions %+v", ask.asked)
	}
}

func TestTextPromptShowsChoices(t *testing.T) {
	var out []string
	m := NewManager(Options{DataDir: t.TempDir(), Output: func(_, s string) { out = append(out, s) }})
	m.Commands().Confirm(m.luaConsent("W", "pack", nil, nil), func(bool) {})
	got := strings.Join(out, "\n")
	if !strings.Contains(got, "/package yes: Use Mudlet's own Lua library (installed; recommended") || !strings.Contains(got, "/package no: Use WaypointMU's own libraries") {
		t.Fatal(got)
	}
}

// /package needs <pkg> mudlet|wpmu switches a package's library afterwards.
func TestNeedsCommandSwitchesLibrary(t *testing.T) {
	libs := &fakeLibs{usable: map[string]bool{}, interactive: true}
	r := newLuaRig(t, &choiceAsker{mudlet: false}, libs)
	r.install(t, "W", r.src)
	e, _ := r.m.Library().Entry("pack")
	n, err := ApplyNeeds(e.Needs, []string{"mudlet"})
	if err != nil || r.m.SetNeeds("pack", n) != nil || !r.m.WantsMudlet("W") {
		t.Fatalf("to mudlet: %s %v", n, err)
	}
	if n, err = ApplyNeeds(n, []string{"wpmu"}); err != nil || r.m.SetNeeds("pack", n) != nil || r.m.WantsMudlet("W") {
		t.Fatalf("to wpmu: %s %v", n, err)
	}
	if NeedsText(n) != "wpmu" {
		t.Fatal(NeedsText(n))
	}
}
