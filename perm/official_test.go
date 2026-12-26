// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import "testing"

// worlds:session (naming any world) is only for the client's own extensions: not for a world
// package, not for a user-installed extension, whatever it declares and whatever is answered.
func TestWorldsSessionIsOfficialOnly(t *testing.T) {
	if !OfficialOnly(WorldsSession) || OfficialOnly(WorldsAll) || OfficialOnly(Process) {
		t.Fatal("OfficialOnly names more or less than worlds:session")
	}
	if WorldsSession.Reach() != ReachClient || !CrossWorld(WorldsSession) {
		t.Fatal("worlds:session is a client-reach capability")
	}
	m := NewManager(Options{Asker: askerFunc(func(Question, func(Answer)) { t.Fatal("asked") })})
	ours := Principal{Kind: Extension, ID: "c/waypointmu/object-editor", Hash: "ed25519:k", Official: true}
	theirs := Principal{Kind: Extension, ID: "dev/someone/ext", Hash: "ed25519:j"}
	m.SetManifest(ours, []Capability{WorldsSession})
	m.SetManifest(theirs, []Capability{WorldsSession}) // declared, approved: still no
	if d := m.Check(ours, WorldsSession); d != Allow {
		t.Fatalf("official extension that declared it: %v", d)
	}
	if d := m.Check(theirs, WorldsSession); d != Deny {
		t.Fatalf("another extension: %v", d)
	}
	// official but undeclared: not allowed either (client reach is declared up front)
	other := Principal{Kind: Extension, ID: "c/waypointmu/other", Official: true}
	if d := m.Check(other, WorldsSession); d != Deny {
		t.Fatalf("official and undeclared: %v", d)
	}
	if err := m.Grant(theirs, WorldsSession, true); err == nil {
		t.Fatal("granted to a user-installed extension")
	}
	if err := m.Grant(Principal{Kind: WorldPkg, ID: "c/waypointmu/x", World: "w", Official: true}, WorldsSession, true); err == nil {
		t.Fatal("granted to a world package")
	}
	if err := m.Grant(ours, WorldsSession, false); err != nil {
		t.Fatal(err)
	}
	// the flag alone does nothing for a world package
	wp := Principal{Kind: WorldPkg, ID: "c/waypointmu/x", World: "w", Official: true}
	if d := m.Check(wp, WorldsSession); d != Deny {
		t.Fatalf("world package: %v", d)
	}
}

func TestConfirmAsksWhateverThePolicy(t *testing.T) {
	var got Question
	m := NewManager(Options{Asker: askerFunc(func(q Question, done func(Answer)) { got = q; done(AllowAlways) })})
	p := Principal{Kind: Extension, ID: "c/waypointmu/object-editor", Official: true}
	var a Answer = DenyAnswer
	m.Confirm(p, Exec("/usr/bin/true"), "why", func(x Answer) { a = x })
	if a != AllowAlways || got.Cap != "exec:/usr/bin/true" || got.Why != "why" {
		t.Fatalf("%v %+v", a, got)
	}
	if Wording(Exec("/usr/bin/true")) != "run the program /usr/bin/true" || Exec("/x").Reach() != ReachOutside {
		t.Fatal("wording or reach of exec:")
	}
	m2 := NewManager(Options{})
	m2.Confirm(p, Exec("/x"), "", func(x Answer) { a = x })
	if a != DenyAnswer {
		t.Fatal("no asker must deny")
	}
}

type askerFunc func(Question, func(Answer))

func (f askerFunc) Ask(q Question, done func(Answer)) { f(q, done) }

// dialog:files (the native file panels) follows the same rule as worlds:session.
func TestDialogFilesIsOfficialOnly(t *testing.T) {
	if !OfficialOnly(DialogFiles) || DialogFiles.Reach() != ReachClient || !CrossWorld(DialogFiles) {
		t.Fatal("dialog:files is an official-only client-reach capability")
	}
	m := NewManager(Options{Asker: askerFunc(func(Question, func(Answer)) { t.Fatal("asked") })})
	ours := Principal{Kind: Extension, ID: "c/waypointmu/object-editor", Hash: "ed25519:k", Official: true}
	theirs := Principal{Kind: Extension, ID: "dev/someone/ext", Hash: "ed25519:j"}
	m.SetManifest(ours, []Capability{DialogFiles})
	m.SetManifest(theirs, []Capability{DialogFiles})
	if m.Check(ours, DialogFiles) != Allow || m.Check(theirs, DialogFiles) != Deny {
		t.Fatal("only the official extension that declared it")
	}
	if m.Check(Principal{Kind: WorldPkg, ID: "c/waypointmu/x", World: "w", Official: true}, DialogFiles) != Deny {
		t.Fatal("world package")
	}
	if m.Grant(theirs, DialogFiles, true) == nil {
		t.Fatal("granted to a user-installed extension")
	}
}
