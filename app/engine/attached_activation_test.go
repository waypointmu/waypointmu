// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"os"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// installAttached installs a world package into an attached world under name and answers the
// install question as the window does.
func installAttached(t *testing.T, e *Engine, r *recorder, name, id string) {
	t.Helper()
	installAttachedWidget(t, e, r, name, id, "")
}

// installAttachedWidget installs a stand-in package that, when widget is not empty, declares it is a
// widget (its manifest's attributes["waypointmu-client"].widget).
func installAttachedWidget(t *testing.T, e *Engine, r *recorder, name, id, widget string) {
	t.Helper()
	attrs := ""
	if widget != "" {
		attrs = `"attributes":{"waypointmu-client":{"widget":` + widget + `}},`
	}
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"`+id+`","kind":"world","version":"1.0.0","title":"t","scope":"world",`+attrs+`
		"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": "x = 1"})
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.PackageInstallData(name, "p.mudcpk", base64.StdEncoding.EncodeToString(b))
		done <- err
	}()
	eventually(t, r, "the install question", func() bool { return len(e.PendingPackageConsents()) > 0 })
	if err := e.AnswerPackageConsent(e.PendingPackageConsents()[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func actOf(e *Engine, world, id string) (a mpkg.Activation, state string) {
	_ = e.Do(func() {
		m := e.pkgManager()
		a = m.PackageActivation(world, id)
		state, _ = m.ActivationState(world, id)
	})
	return
}

// An attached world is known by its relay key, its tab (a new one for each reconnect) and its saved
// world's name; the Package Manager (any of them) and the package runtime read and write ONE record:
// the relay key's. A package the player removed there does not run when the relay session opens,
// again after a reconnect, nor in the world's other names; switching it on and off works by any
// name; another world still follows the package's default.
func TestAttachedActivationOneKey(t *testing.T) {
	const id = "dev/me/chat"
	e, r := newEngine(t)
	e.o.Worlds = func() []gtfparser.WorldInfo {
		return []gtfparser.WorldInfo{{Name: "trek", Host: "trek.example", Port: "4201", ID: "saved1"}}
	}
	run := attachWorld(t, e, "cobramush")
	installAttached(t, e, r, "elsewhere", id) // a direct world has it (and so it stays when the attached one drops it)
	installAttached(t, e, r, attTab, id)      // the Package Manager's name for the attached one is the tab
	if a, st := actOf(e, attKeyT, id); !a.Active || a.Choice != "on" || st != mpkg.ActRunning {
		t.Fatalf("installed by tab, read by key: %+v %s", a, st)
	}
	_ = e.Do(func() {
		if err := e.pkgManager().SetPackageDefault(id, true); err != nil {
			t.Fatal(err)
		}
	})
	names := []string{attKeyT, attTab}
	var saved string
	_ = e.Do(func() { saved = e.activationKey("trek") })
	if saved != attKeyT {
		t.Fatalf("the saved world's name keys as %q", saved)
	}
	// removed by the tab
	if _, err := e.LibraryOp(LibOp{Op: "remove", ID: id, World: attTab}); err != nil {
		t.Fatal(err)
	}
	for _, w := range names {
		if a, st := actOf(e, w, id); a.Active || st == mpkg.ActRunning {
			t.Fatalf("%s after remove: %+v %s", w, a, st)
		}
	}
	if a, _ := actOf(e, attKeyT, id); !a.Removed {
		t.Fatalf("not recorded as removed under the key: %+v", a)
	}
	// the relay session ends and a reconnect (a new session, a new tab) opens: nothing starts
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateEnded})
		run.Session(attKeyT, proto.SessionInfo{ID: "s2", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	for _, w := range append(names, "@home/s2") {
		if a, st := actOf(e, w, id); a.Active || st == mpkg.ActRunning {
			t.Fatalf("%s after the reconnect: %+v %s", w, a, st)
		}
	}
	// another world follows the default
	if a, _ := actOf(e, "elsewhere", id); !a.Active || !a.ByDefault {
		t.Fatalf("another world: %+v", a)
	}
	// on by the saved name, off by the old tab (a name of an earlier session)
	if _, err := e.LibraryOp(LibOp{Op: "activate", ID: id, World: "trek"}); err != nil {
		t.Fatal(err)
	}
	for _, w := range append(names, "@home/s2") {
		if a, st := actOf(e, w, id); !a.Active || st != mpkg.ActRunning {
			t.Fatalf("%s after on: %+v %s", w, a, st)
		}
	}
	if _, err := e.LibraryOp(LibOp{Op: "deactivate", ID: id, World: attTab}); err != nil {
		t.Fatal(err)
	}
	for _, w := range names {
		if a, st := actOf(e, w, id); a.Active || st == mpkg.ActRunning {
			t.Fatalf("%s after off: %+v %s", w, a, st)
		}
	}
	// a package switched off for the world does not start when its session opens again
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s2", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateEnded})
		run.Session(attKeyT, proto.SessionInfo{ID: "s3", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	if _, st := actOf(e, attKeyT, id); st == mpkg.ActRunning {
		t.Fatalf("started on connect although off: %s", st)
	}
}
