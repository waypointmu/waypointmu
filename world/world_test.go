// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// testdata/worlds.json has the exact shape of a real squatClient worlds.json (keys, order, types,
// indentation), with example hosts and names.
func TestJSONRoundTripIsByteExact(t *testing.T) {
	b := NewBook(Options{})
	if err := b.LoadJSON("testdata/worlds.json"); err != nil {
		t.Fatal(err)
	}
	if len(b.List()) != 5 {
		t.Fatalf("%d worlds", len(b.List()))
	}
	out := filepath.Join(t.TempDir(), "worlds.json")
	if err := b.SaveJSON(out); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile("testdata/worlds.json")
	got, _ := os.ReadFile(out)
	if string(got) != string(want) {
		t.Fatalf("round trip differs:\n%s", got)
	}
	w, _ := b.Get("NEXUS") // TF matches names case-insensitively
	if w.Character != "Picard" || !w.HasSecret || w.GameType != "cobramush" || w.Port != 4101 {
		t.Fatalf("%+v", w)
	}
	if v, _ := b.Setting("nexus", "soundMuted"); v != "on" {
		t.Fatalf("soundMuted %q", v)
	}
}

func TestJSONKeepsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.json")
	os.WriteFile(in, []byte(`{"version":1,"worlds":[{"id":"a","name":"x","host":"h","port":1,"tls":false,"tlsVerify":"strict","encoding":"utf-8","via":"direct","futureField":{"k":[1,2]}}]}`), 0o600)
	b := NewBook(Options{})
	if err := b.LoadJSON(in); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.json")
	b.SaveJSON(out)
	got, _ := os.ReadFile(out)
	if !strings.Contains(string(got), `"futureField": {`) {
		t.Fatalf("unknown key lost:\n%s", got)
	}
	os.WriteFile(in, []byte(`{"version":9,"worlds":[]}`), 0o600)
	if err := b.LoadJSON(in); err == nil {
		t.Fatal("newer version accepted")
	}
}

// fakeTF stands in for gtfparser's world database.
type fakeTF struct {
	recs  []TFRecord
	rev   uint64
	files map[string][]TFRecord // what LoadFile defines
	saved string
}

func (f *fakeTF) TFWorlds() []TFRecord { return append([]TFRecord(nil), f.recs...) }
func (f *fakeTF) PutTF(r TFRecord) (TFRecord, error) {
	f.rev++
	r.Rev = f.rev
	for i, x := range f.recs {
		if strings.EqualFold(x.Name, r.Name) {
			f.recs[i] = r
			return r, nil
		}
	}
	f.recs = append(f.recs, r)
	return r, nil
}
func (f *fakeTF) DeleteTF(name string) error {
	for i, x := range f.recs {
		if strings.EqualFold(x.Name, name) {
			f.recs = append(f.recs[:i], f.recs[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}
func (f *fakeTF) RenameTF(old, n string) (TFRecord, error) {
	for i, x := range f.recs {
		if strings.EqualFold(x.Name, old) {
			f.rev++
			f.recs[i].Name, f.recs[i].Rev = n, f.rev
			return f.recs[i], nil
		}
	}
	return TFRecord{}, ErrNotFound
}
func (f *fakeTF) LoadFile(path string) error {
	recs, ok := f.files[path]
	if !ok {
		return os.ErrNotExist
	}
	for _, r := range recs {
		f.PutTF(r)
	}
	return nil
}
func (f *fakeTF) SaveFile(path string) error { f.saved = path; return nil }

func TestBookFollowsTF(t *testing.T) {
	tf := &fakeTF{files: map[string][]TFRecord{"w.tf": {
		{Name: "Nexus", Type: "tiny.mush", Host: "nexus.example.org", Port: "1701", Character: "Kirk", Password: "pw", TLS: true},
		{Name: "Moo", Host: "moo.example.com", Port: "7777"},
	}}}
	inUse := map[string]bool{}
	b := NewBook(Options{Backend: tf, InUse: func(n string) bool { return inUse[strings.ToLower(n)] }})
	added, replaced, err := b.Import("w.tf", FormatTF)
	if err != nil || added != 2 || replaced != 0 {
		t.Fatalf("import %d %d %v", added, replaced, err)
	}
	w, _ := b.Get("nexus")
	if w.Port != 1701 || !w.TLS || !w.HasSecret || w.Type != "tiny.mush" || w.Origin.Format != FormatTF || w.Origin.Path != "w.tf" {
		t.Fatalf("%+v", w)
	}
	// Extra fields survive a TF redefinition; the password TF holds is kept on Put.
	w.Layout, w.Via = "lcars", "home"
	if _, err := b.Put(w); err != nil {
		t.Fatal(err)
	}
	if tf.recs[0].Password != "pw" {
		t.Fatal("Put lost TF's password")
	}
	tf.PutTF(TFRecord{Name: "Nexus", Host: "other.example.org", Port: "23"}) // /addworld again
	b.Sync()
	w, _ = b.Get("Nexus")
	if w.Host != "other.example.org" || w.Layout != "lcars" || w.Via != "home" {
		t.Fatalf("after redefine %+v", w)
	}
	// Settings follow a rename.
	if err := b.Set("Nexus", "localEcho", "on"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Rename("Nexus", "Enterprise"); err != nil {
		t.Fatal(err)
	}
	if v, ok := b.Setting("enterprise", "localEcho"); !ok || v != "on" {
		t.Fatalf("setting after rename %q %v", v, ok)
	}
	// A world TF dropped (/unworld) leaves the Book on Sync; a connected one cannot be deleted.
	inUse["moo"] = true
	if err := b.Delete("Moo"); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete connected: %v", err)
	}
	tf.DeleteTF("Moo")
	b.Sync()
	if _, ok := b.Get("Moo"); ok {
		t.Fatal("Sync kept a world TF removed")
	}
	if err := b.SaveTF("out.tf"); err != nil || tf.saved != "out.tf" {
		t.Fatalf("save %v %q", err, tf.saved)
	}
	if err := NewBook(Options{}).LoadTF("w.tf"); !errors.Is(err, ErrNoBackend) {
		t.Fatalf("no backend: %v", err)
	}
}

func TestWorldsetParseAndFile(t *testing.T) {
	a, err := ParseWorldset(`Nexus via=home-wpmu layout=lcars notes="a \"quoted\" note"`)
	if err != nil || a.World != "Nexus" || len(a.Pairs) != 3 || a.Pairs[2] != [2]string{"notes", `a "quoted" note`} {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = ParseWorldset("-r Nexus via layout")
	if err != nil || !a.Remove || len(a.Names) != 2 {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range []string{"-r Nexus", `Nexus x`, `Nexus 1x=2`, `Nexus a="open`} {
		if _, err := ParseWorldset(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
	b := NewBook(Options{})
	b.Put(World{Name: "Nexus", Host: "h", Port: 1})
	if err := b.Set("nexus", "script_memory", "128M"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("nexus", "script_memory", "lots"); err == nil {
		t.Fatal("bad script limit accepted")
	}
	b.Set("Nexus", "notes", `a "quoted" note`)
	b.Set("Moo", "localEcho", "off") // a world defined later
	path := filepath.Join(t.TempDir(), "worldsets.tf")
	if err := b.SaveSettings(path); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(path)
	want := FileHeader + "/worldset Moo localEcho=off\n/worldset Nexus notes=\"a \\\"quoted\\\" note\" script_memory=128M\n"
	if string(text) != want {
		t.Fatalf("file:\n%s\nwant:\n%s", text, want)
	}
	c := NewBook(Options{})
	if err := c.LoadSettings(path); err != nil {
		t.Fatal(err)
	}
	if c.SettingsText() != string(text) {
		t.Fatalf("reload differs:\n%s", c.SettingsText())
	}
	if !b.Unset("Nexus", "notes") || b.Unset("Nexus", "notes") {
		t.Fatal("unset")
	}
}

func TestPerWorldScriptLimits(t *testing.T) {
	b := NewBook(Options{})
	g := core.DefaultScriptLimits()
	b.Set("nexus", "script_memory", "128M")
	b.Set("nexus", "script_deadline", "2s")
	b.Set("nexus", "localEcho", "on")
	l, err := b.ScriptLimits("Nexus", g)
	if err != nil {
		t.Fatal(err)
	}
	if l.Memory != 128<<20 || time.Duration(l.Deadline) != 2*time.Second || l.AliasDeadline != g.AliasDeadline {
		t.Fatalf("%+v", l)
	}
	if other, _ := b.ScriptLimits("moo", g); other != g {
		t.Fatal("another world changed")
	}
}

func TestGameTypeSetting(t *testing.T) {
	b := NewBook(Options{})
	if err := b.Set("Typhon", GameTypeSetting, "cobramush"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("Typhon", GameTypeSetting, "auto"); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("Typhon", GameTypeSetting, "klingon"); err == nil {
		t.Fatal("unknown game type taken")
	}
	if v, _ := b.Setting("Typhon", GameTypeSetting); v != "auto" {
		t.Fatalf("kept %q", v)
	}
}

// A Book that holds only /worldset values (no world entries) moves them on a rename.
func TestRenamedMovesSettingsWithoutEntry(t *testing.T) {
	b := NewBook(Options{})
	if err := b.Set("Nexus", "game_type", "tinymush"); err != nil {
		t.Fatal(err)
	}
	b.Renamed("nexus", "Haven")
	if v, ok := b.Setting("haven", "game_type"); !ok || v != "tinymush" {
		t.Fatalf("setting did not move: %q %v", v, ok)
	}
	if _, ok := b.Setting("nexus", "game_type"); ok {
		t.Fatal("old name kept its setting")
	}
	if l := b.Line("Haven"); !strings.Contains(l, "Haven") {
		t.Fatalf("line keeps the old name: %q", l)
	}
}
