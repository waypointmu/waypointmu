// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// wpmu.ui's classes are cairn's, compiled in: a script reaches them with nothing installed, and no
// library is offered.
func TestJavaScriptHasUIClassesAndOffersNothing(t *testing.T) {
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	got := withLibOffers(t, func(string) string { return boot.OfferDeclined })
	e, r := connectTwo(t)
	e.Exec("a", `/js wpmu.log.info("js one")`)
	eventually(t, r, "first js", func() bool { return r.has("js one") })
	e.Exec("a", `/js wpmu.log.info("kind " + typeof wpmu.ui.Window)`)
	eventually(t, r, "the class", func() bool { return r.has("kind function") })
	if got.list() != "" {
		t.Fatalf("offered %q", got.list())
	}
}

// A world set to Mudlet mode without Mudlet's Lua library is offered it when its Lua starts.
func TestMudletModeOffersMudletLua(t *testing.T) {
	t.Setenv("WPMU_MUDLET_LUA", "")
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	got := withLibOffers(t, func(string) string { return boot.OfferDeclined })
	e, r := connectTwo(t)
	e.Exec("a", "/set lua_mode=mudlet")
	e.Exec("a", `/lua wpmu.echo("native for now")`)
	eventually(t, r, "native", func() bool { return r.has("native for now") })
	eventually(t, r, "the offer", func() bool { return got.list() == mudletLuaID })
	if !r.has("runs as native Lua for now") {
		t.Fatalf("no note:\n%s", r.dump())
	}
}

// The Mudlet package question "which Lua library" reaches the window with its own button labels.
func TestLuaLibraryQuestionCarriesItsAnswers(t *testing.T) {
	e, r := newEngine(t)
	_ = e.Do(func() {
		pkgAsker{e}.Confirm(mpkg.Consent{World: "a", Kind: mpkg.KindMudlet, Name: "GUIFlex", Question: mpkg.QuestionLuaLibrary,
			Title: "Which Lua library?", Yes: "Use Mudlet's own Lua library", No: "Use WaypointMU's own libraries"}, func(bool) {})
	})
	eventually(t, r, "the question", func() bool { return len(e.PendingPackageConsents()) == 1 })
	q := e.PendingPackageConsents()[0]
	if q.Question != mpkg.QuestionLuaLibrary || q.Yes != "Use Mudlet's own Lua library" || q.No != "Use WaypointMU's own libraries" {
		t.Fatalf("consent %+v", q)
	}
}

// The package manager's library store sees what the client can use ($WPMU_MUDLET_LUA counts).
func TestLibsHostUsable(t *testing.T) {
	e, _ := newEngine(t)
	t.Setenv("WPMU_MUDLET_LUA", mudletLuaForTest(t))
	if !(libsHost{e}).Usable(mudletLuaID) {
		t.Fatal("mudlet-lua from $WPMU_MUDLET_LUA is not usable")
	}
	t.Setenv("WPMU_MUDLET_LUA", "")
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	if (libsHost{e}).Usable(mudletLuaID) {
		t.Fatal("mudlet-lua usable with none installed")
	}
}

// Phase C: a package's data in one world is shown, opened and reset; another world's stays.
func TestPackageDataResetPerWorld(t *testing.T) {
	r := &recorder{}
	var opened []string
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: t.TempDir(), NoRC: true,
		OpenFolder: func(p string) error { opened = append(opened, p); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	xml := filepath.Join(t.TempDir(), "uitest.xml")
	if err := os.WriteFile(xml, []byte(testPkgXML), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go answerConsents(e, stop, make(chan PkgConsent, 8))
	if msg, err := e.PackageInstall("Achaea", xml, ""); err != nil {
		t.Fatalf("install: %v (%s)", err, msg)
	}
	if _, err := e.LibraryOp(LibOp{Op: "activate", ID: "uitest", World: "Nexus"}); err != nil {
		t.Fatal(err)
	}
	da, err := e.PackageData("Achaea", "uitest")
	if err != nil {
		t.Fatal(err)
	}
	dn, _ := e.PackageData("Nexus", "uitest")
	if da.Dir == dn.Dir || !strings.Contains(da.Dir, filepath.Join("packages", "achaea", "data")) {
		t.Fatalf("data folders %q %q", da.Dir, dn.Dir)
	}
	for _, d := range []string{da.Dir, dn.Dir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "settings.lua"), []byte("x = 1"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if da, _ = e.PackageData("Achaea", "uitest"); da.Files != 1 || da.Size != 5 {
		t.Fatalf("data %+v", da)
	}
	if err := e.OpenPackageData("Achaea", "uitest"); err != nil || len(opened) != 1 || opened[0] != da.Dir {
		t.Fatalf("open: %v %v", err, opened)
	}
	if _, err := e.ResetPackageData("Achaea", "uitest"); err != nil {
		t.Fatal(err)
	}
	if da, _ = e.PackageData("Achaea", "uitest"); da.Files != 0 {
		t.Fatalf("after reset %+v", da)
	}
	if dn, _ = e.PackageData("Nexus", "uitest"); dn.Files != 1 {
		t.Fatalf("Nexus's data went too: %+v", dn)
	}
	if _, err := e.ResetPackageData("Dune", "uitest"); err == nil {
		t.Fatal("reset in a world it is not in")
	}
}
