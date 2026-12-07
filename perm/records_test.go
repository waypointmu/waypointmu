// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"bytes"
	"testing"
)

func TestGrantsTFKeepsSpacesAndNoKey(t *testing.T) {
	in := []Grant{{World: "My Game", Subject: "mapper", Key: "", Cap: "fs:read:/profile/my maps", Remember: true},
		{World: "host:4201 @relay", Subject: "a", Key: "ed25519:x", Cap: Notify, Remember: true}}
	var b bytes.Buffer
	if err := WriteTF(&b, in); err != nil {
		t.Fatal(err)
	}
	out, err := ReadTF(&b)
	if err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	for i := range in {
		if out[i].World != in[i].World || out[i].Subject != in[i].Subject || out[i].Key != in[i].Key || out[i].Cap != in[i].Cap {
			t.Fatalf("line %d: %+v, want %+v", i, out[i], in[i])
		}
	}
}

type fakeRecords struct{ kept []string }

func (f *fakeRecords) Decide(p Principal, c Capability) (Decision, bool) {
	if p.ID != "ns/pkg" {
		return 0, false
	}
	if c == Notify {
		return Ask, true
	}
	return Deny, true
}

func (f *fakeRecords) Remember(p Principal, c Capability, world string) (bool, error) {
	if p.ID != "ns/pkg" {
		return false, nil
	}
	f.kept = append(f.kept, world+" "+string(c))
	return true, nil
}

func TestRecordsDecideAndKeepAnswers(t *testing.T) {
	rec, saved := &fakeRecords{}, 0
	m := NewManager(Options{Records: rec, Changed: func() { saved++ }})
	p := Principal{Kind: WorldPkg, ID: "ns/pkg", World: "w"}
	// the records decide, so an undeclared capability is refused even when it is implicit
	if d := m.Check(p, SessionSend); d != Deny {
		t.Fatalf("send: %v", d)
	}
	if d := m.Check(p, Notify); d != Ask {
		t.Fatalf("notify: %v", d)
	}
	// the hard refusals stay
	if d := m.Check(p, Process); d != Deny {
		t.Fatalf("process: %v", d)
	}
	if err := m.Grant(p, Notify, true); err != nil {
		t.Fatal(err)
	}
	if len(rec.kept) != 1 || len(m.Remembered()) != 0 || saved != 0 {
		t.Fatalf("kept %v, own %v, saved %d", rec.kept, m.Remembered(), saved)
	}
	// another package's answers are kept here and reported for saving
	other := Principal{Kind: WorldPkg, ID: "old", World: "w"}
	if err := m.Grant(other, Notify, true); err != nil {
		t.Fatal(err)
	}
	if err := m.Revoke(other, Notify); err != nil {
		t.Fatal(err)
	}
	if saved != 2 {
		t.Fatalf("saved %d, want 2", saved)
	}
}
