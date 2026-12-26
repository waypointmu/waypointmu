// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
)

func histEngine(t *testing.T, dir string, o func(*Options)) (*Engine, *recorder) {
	t.Helper()
	r := &recorder{}
	opt := Options{Emit: r, Version: "test", Home: t.TempDir(), NoRC: true, HistoryDir: dir}
	if o != nil {
		o(&opt)
	}
	e, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e, r
}

func histTexts(t *testing.T, p HistoryPage, err error) []string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(p.Entries) - 1; i >= 0; i-- {
		out = append(out, p.Entries[i].Text)
	}
	return out
}

func writeHist(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHistorySavedAndQuickWorlds(t *testing.T) {
	g := newMultiGame(t, "hi\r\n")
	dir := t.TempDir()
	e, _ := histEngine(t, dir, nil)
	if _, err := e.Connect(WorldSpec{ID: "w1", Name: "saved", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Connect(WorldSpec{Name: "quick", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"look", "north"} {
		if err := e.RecordHistory("saved", c); err != nil {
			t.Fatal(err)
		}
	}
	_ = e.RecordHistory("quick", "who")
	if _, err := os.Stat(filepath.Join(dir, historyFile("w-w1"))); err != nil {
		t.Fatalf("saved world key: %v", err)
	}
	p, err := e.History("saved", "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "look,north" {
		t.Fatalf("saved: %v", got)
	}
	// a quick connect that is then saved: its history follows it
	if err := e.SetSessionWorld("quick", "w2", "", ""); err != nil {
		t.Fatal(err)
	}
	p, err = e.History("quick", "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "who" {
		t.Fatalf("after save, the quick connect's history must follow: %v", got)
	}
	_ = e.RecordHistory("quick", "inventory")
	p, err = e.History("quick", "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "who,inventory" {
		t.Fatalf("after save: %v", got)
	}
}

func TestHistoryUnknownSessionIsAnError(t *testing.T) {
	e, _ := histEngine(t, t.TempDir(), nil)
	if err := e.RecordHistory("nope", "x"); err == nil {
		t.Fatal("record for a session nobody holds must say so")
	}
	if _, err := e.History("nope", "", HistoryOpts{}); err == nil {
		t.Fatal("history of a session nobody holds must say so")
	}
}

// A relay's world (an attached tab) has no direct session: its history is kept here, by its
// address, and by the saved world's id when one matches.
func TestHistoryAttachedWorld(t *testing.T) {
	dir := t.TempDir()
	e, _ := histEngine(t, dir, func(o *Options) {
		o.SavedWorldID = func(name, host string, port int) string {
			if strings.EqualFold(host, "startrekkin.net") && port == 1701 {
				return "trek1"
			}
			return ""
		}
	})
	_ = e.Do(func() {
		aw := &attWorld{key: "startrekkin.net:1701 @home", window: "@home/s1"}
		e.att.worlds = map[string]*attWorld{aw.key: aw}
		e.att.byWin = map[string]string{aw.window: aw.key}
		aw2 := &attWorld{key: "other.example:4000 @home", window: "@home/s2"}
		e.att.worlds[aw2.key] = aw2
		e.att.byWin[aw2.window] = aw2.key
	})
	for _, id := range []string{"@home/s1", "startrekkin.net:1701 @home"} {
		if err := e.RecordHistory(id, "look "+id); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	p, err := e.History("@home/s1", "", HistoryOpts{})
	if got := histTexts(t, p, err); len(got) != 2 {
		t.Fatalf("attached history: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, historyFile("w-trek1"))); err != nil {
		t.Fatalf("the saved world's key: %v", err)
	}
	// an unsaved relay world falls back to its address
	if err := e.RecordHistory("@home/s2", "who"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, historyFile("h-other.example:4000"))); err != nil {
		t.Fatalf("address key: %v", err)
	}
	// the window's own record for a session another holder keeps
	ref := HistoryRef{Name: "trek", Host: "StarTrekkin.net", Port: 1701}
	if err := e.RecordHistoryRef("@dev/x/y", ref, "report"); err != nil {
		t.Fatal(err)
	}
	pg, err := e.HistoryOf(ref, "", HistoryOpts{})
	if got := histTexts(t, pg, err); len(got) != 3 || got[2] != "report" {
		t.Fatalf("ref history: %v", got)
	}
	// a password prompt (echo off) records nothing
	ref.RemoteEcho = true
	_ = e.RecordHistoryRef("@dev/x/y", ref, "hunter2")
	ref.RemoteEcho = false
	pg, err = e.HistoryOf(ref, "hunter2", HistoryOpts{})
	if got := histTexts(t, pg, err); len(got) != 0 {
		t.Fatalf("password recorded: %v", got)
	}
}

func TestHistoryMergesLegacyAddressFile(t *testing.T) {
	dir := t.TempDir()
	hp := writeHist(t, dir, historyFile("h-localhost:4201"),
		`{"id":0,"ts":1000,"text":"a"}`, `{"id":1,"ts":2000,"text":"b"}`)
	wp := writeHist(t, dir, historyFile("w-abc"), `{"id":0,"ts":3000,"text":"c"}`)
	hOrig, _ := os.ReadFile(hp)
	wOrig, _ := os.ReadFile(wp)
	e, _ := histEngine(t, dir, nil)
	ref := HistoryRef{Name: "x", Host: "localhost", Port: 4201, WorldID: "abc"}
	p, err := e.HistoryOf(ref, "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("merged: %v", got)
	}
	// idempotent, and new input lands after
	_ = e.RecordHistoryRef("s", ref, "d")
	p, err = e.HistoryOf(ref, "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "a,b,c,d" {
		t.Fatalf("second: %v", got)
	}
	// the old file is untouched; the target's earlier content is kept aside
	if b, _ := os.ReadFile(hp); string(b) != string(hOrig) {
		t.Fatal("the h- file changed")
	}
	if b, _ := os.ReadFile(wp + ".premerge"); string(b) != string(wOrig) {
		t.Fatal("no premerge copy of the w- file")
	}
	// a delete is not undone by a restart's merge
	p, _ = e.HistoryOf(ref, "a", HistoryOpts{})
	if err := e.DeleteHistoryRef(ref, p.Entries[0].ID); err != nil {
		t.Fatal(err)
	}
	e2, _ := histEngine(t, dir, nil)
	p, err = e2.HistoryOf(ref, "", HistoryOpts{})
	if got := histTexts(t, p, err); strings.Join(got, ",") != "b,c,d" {
		t.Fatalf("after restart: %v", got)
	}
}

// Two saved worlds on one address: the address's history is not certainly either's, so it is
// not merged into them.
func TestHistoryNoMergeForSharedAddress(t *testing.T) {
	dir := t.TempDir()
	writeHist(t, dir, historyFile("h-localhost:4201"), `{"id":0,"ts":1000,"text":"a"}`)
	e, _ := histEngine(t, dir, func(o *Options) {
		o.Worlds = func() []gtfparser.WorldInfo {
			return []gtfparser.WorldInfo{{Name: "one", Host: "localhost", Port: "4201"}, {Name: "two", Host: "localhost", Port: "4201"}}
		}
	})
	p, err := e.HistoryOf(HistoryRef{Host: "localhost", Port: 4201, WorldID: "abc"}, "", HistoryOpts{})
	if got := histTexts(t, p, err); len(got) != 0 {
		t.Fatalf("merged despite a shared address: %v", got)
	}
}
