//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

type screenRec struct {
	offered   map[string]Screen
	shown     []string
	posted    []string
	withdrawn []string
}

func (h *screenRec) OfferScreen(s Screen) (func(), error) {
	k := s.World + "/" + s.Package + "/" + s.ID
	h.offered[k] = s
	return func() { delete(h.offered, k); h.withdrawn = append(h.withdrawn, k) }, nil
}
func (h *screenRec) ShowScreen(w, p, id string) error {
	h.shown = append(h.shown, w+"/"+p+"/"+id)
	return nil
}
func (h *screenRec) PostScreen(_, _, _, data string) error {
	h.posted = append(h.posted, data)
	return nil
}

type screenAsker struct {
	answer perm.Answer
	asked  []perm.Question
}

func (a *screenAsker) Ask(q perm.Question, done func(perm.Answer)) {
	a.asked = append(a.asked, q)
	done(a.answer)
}

const screenMain = `export function start() {
  try {
    wpmu.screen.register({ id: "ed", title: "Editor", page: "page.html", command: "objedit", families: ["mush"],
      open: (arg) => wpmu.screen.show("ed").then(
        () => wpmu.screen.post("ed", { opened: arg }),
        (e) => wpmu.events.raise("refused", e.message)),
      message: (m) => wpmu.screen.post("ed", { echo: m }) });
    wpmu.events.raise("registered", wpmu.screen.available());
  } catch (e) { wpmu.events.raise("refused", e.message); }
  try { wpmu.screen.post("ed", 1); } catch (e) { wpmu.events.raise("early", e.message); }
}`

func screenManifest(id string) string {
	return `{"format":1,"id":"` + id + `","kind":"world","version":"1.0.0","title":"S","scope":"world",
"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"waypointmu-engine/ui:screen","reason":"the editor"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`
}

type screenRig struct {
	*rig
	host *screenRec
	ask  *screenAsker
	m    *mpkg.Manager
}

type recordsOf struct{ m **mpkg.Manager }

func (r recordsOf) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	return (*r.m).Decide(p, c)
}
func (r recordsOf) Remember(p perm.Principal, c perm.Capability, w string) (bool, error) {
	return (*r.m).Remember(p, c, w)
}

func newScreenRig(t *testing.T) *screenRig {
	h := &screenRec{offered: map[string]Screen{}}
	ask := &screenAsker{answer: perm.AllowOnce}
	var m *mpkg.Manager
	pm := perm.NewManager(perm.Options{Asker: ask, Records: recordsOf{&m}})
	g := newRig(t, func(o *Options) { o.Screens = h; o.Perm = pm })
	m = mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), Asker: yesAsker{}, Perms: func() *perm.Manager { return pm },
		Output: func(w, text string) { g.logs = append(g.logs, text) },
		JS:     func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	return &screenRig{g, h, ask, m}
}

func (g *screenRig) link(id string) string { return g.linkMain(id, screenMain) }

func (g *screenRig) linkMain(id, main string) string {
	g.t.Helper()
	dir := g.t.TempDir()
	for name, text := range map[string]string{"mudpackage.json": screenManifest(id), "main.js": main, "page.html": "<p>hi</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			g.t.Fatal(err)
		}
	}
	g.m.SetDeveloper("w", true, yesAsker{}, func(_ string, err error) {
		if err != nil {
			g.t.Fatal(err)
		}
	})
	g.m.Commands().Package("w", "link "+dir)
	g.loop.RunUntilIdle()
	return dir
}

func (g *screenRig) raisedText(name string) string {
	r, ok := g.bus.find(name)
	if !ok || len(r.args) == 0 {
		return ""
	}
	s, _ := r.args[0].(string)
	return s
}

func TestScreenFromALinkedFolderInDeveloperMode(t *testing.T) {
	g := newScreenRig(t)
	g.link("dev/someone/editor")
	s, ok := g.host.offered["w/dev/someone/editor/ed"]
	if !ok {
		t.Fatalf("not offered: %v %v", g.logs, g.bus.got)
	}
	if s.Page != "<p>hi</p>" || s.Command != "objedit" || len(s.Families) != 1 {
		t.Fatalf("screen %+v", s)
	}
	if !strings.Contains(g.raisedText("early"), "not shown") {
		t.Fatalf("a post before show: %q", g.raisedText("early"))
	}
	s.Open("#12")
	g.loop.RunUntilIdle()
	if len(g.ask.asked) != 1 || g.ask.asked[0].Cap != perm.UIScreen {
		t.Fatalf("asked %v", g.ask.asked)
	}
	if len(g.host.shown) != 1 || len(g.host.posted) != 1 || g.host.posted[0] != `{"opened":"#12"}` {
		t.Fatalf("shown %v posted %v %v", g.host.shown, g.host.posted, g.logs)
	}
	s.Message(`{"n":2}`)
	s.Message(`not json`)
	g.loop.RunUntilIdle()
	if len(g.host.posted) != 2 || g.host.posted[1] != `{"echo":{"n":2}}` {
		t.Fatalf("posted %v", g.host.posted)
	}
	// developer mode off stops the package, and its screen goes with it
	g.m.SetDeveloper("w", false, yesAsker{}, func(string, error) {})
	g.loop.RunUntilIdle()
	if len(g.host.offered) != 0 || len(g.host.withdrawn) != 1 {
		t.Fatalf("offered %v withdrawn %v", g.host.offered, g.host.withdrawn)
	}
}

// A screen's own menu item is for a client-level extension: a world package that asks for one is refused.
func TestScreenMenuIsForClientLevelExtensionsOnly(t *testing.T) {
	g := newScreenRig(t)
	g.linkMain("dev/someone/editor", strings.Replace(screenMain, `command: "objedit",`, `command: "objedit", menu: {path: "Tools", label: "Edit"},`, 1))
	if len(g.host.offered) != 0 {
		t.Fatalf("a world package got a menu item: %v", g.host.offered)
	}
	if !strings.Contains(g.raisedText("refused"), "menu:") {
		t.Fatalf("refused %q", g.raisedText("refused"))
	}
}

func TestScreenDeclinedIsNotShown(t *testing.T) {
	g := newScreenRig(t)
	g.ask.answer = perm.DenyAnswer
	g.link("dev/someone/editor")
	// nothing from the page reaches a script the player has not allowed
	g.host.offered["w/dev/someone/editor/ed"].Message(`{"n":1}`)
	g.host.offered["w/dev/someone/editor/ed"].Open("")
	g.loop.RunUntilIdle()
	if len(g.host.shown) != 0 || len(g.host.posted) != 0 || !strings.Contains(g.raisedText("refused"), "ui:screen") {
		t.Fatalf("shown %v posted %v refused %q", g.host.shown, g.host.posted, g.raisedText("refused"))
	}
}

// A page already open for one world reaches another world's realm once that world allows it: the
// first message asks, and nothing is lost.
func TestScreenMessageAsksOnce(t *testing.T) {
	g := newScreenRig(t)
	g.link("dev/someone/editor")
	s := g.host.offered["w/dev/someone/editor/ed"]
	s.Message(`{"n":1}`)
	s.Message(`{"n":2}`)
	g.loop.RunUntilIdle()
	if len(g.ask.asked) != 1 || strings.Join(g.host.posted, " ") != `{"echo":{"n":1}} {"echo":{"n":2}}` {
		t.Fatalf("asked %v posted %v", g.ask.asked, g.host.posted)
	}
}

// A signed package that is not ours gets no screen, however it was installed.
func TestScreenRefusedToOtherPackages(t *testing.T) {
	g := newScreenRig(t)
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	g.m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "s.mudcpk", screenManifest("dev/someone/editor"),
		map[string]string{"main.js": screenMain, "page.html": "<p>hi</p>"})}, func(_ string, err error) {
		if err != nil {
			t.Fatal(err)
		}
	})
	g.loop.RunUntilIdle()
	if len(g.host.offered) != 0 || !strings.Contains(g.raisedText("refused"), "c/waypointmu/") {
		t.Fatalf("offered %v refused %q %v", g.host.offered, g.raisedText("refused"), g.logs)
	}
}

// The player's own scripts and /loadjs files are not packages: no screen.
func TestScreenRefusedToPlainScripts(t *testing.T) {
	h := &screenRec{offered: map[string]Screen{}}
	g := newRig(t, func(o *Options) { o.Screens = h })
	g.mustLoad("w", "plain", screenMain)
	if _, ok := g.bus.find("refused"); !ok || len(h.offered) != 0 {
		t.Fatalf("offered %v %v", h.offered, g.bus.got)
	}
}
