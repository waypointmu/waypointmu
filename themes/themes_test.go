// SPDX-License-Identifier: GPL-3.0-or-later

package themes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func themeJSON(t *testing.T, id, name string) []byte {
	t.Helper()
	th := Standard()[1]
	th.ID, th.Name = id, name
	b, err := json.Marshal(th)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStandard(t *testing.T) {
	ents, err := standardFS.ReadDir("standard")
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != len(standardIDs) {
		t.Fatalf("%d files, %d listed ids", len(ents), len(standardIDs))
	}
	for i, th := range Standard() {
		if th.ID != standardIDs[i] {
			t.Errorf("standard/%s.json has id %q", standardIDs[i], th.ID)
		}
	}
}

func TestParse(t *testing.T) {
	good := string(themeJSON(t, "My Theme!", "Mine"))
	th, err := Parse([]byte(good))
	if err != nil || th.ID != "my-theme-" {
		t.Fatalf("%v %q", err, th.ID)
	}
	for want, in := range map[string]string{
		"JSON":          "{",
		"fg":            strings.Replace(good, `"fg":"#d4d7dd"`, `"fg":"red"`, 1),
		"kind":          strings.Replace(good, `"kind":"dark"`, `"kind":"x"`, 1),
		"chrome.accent": strings.Replace(good, `"accent":"#4c8dff"`, `"accent":"x"`, 1),
		"16":            `{"id":"a","name":"a","kind":"dark","ansi":["#000"]}`,
		"id":            `{"name":"a"}`,
	} {
		if _, err := Parse([]byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "night.json"), themeJSON(t, "night", "Night"))
	write(t, filepath.Join(dir, "cave", "theme.json"), themeJSON(t, "cave", "Cave"))
	write(t, filepath.Join(dir, "my-light.json"), themeJSON(t, "light", "My light"))
	write(t, filepath.Join(dir, "zz.json"), themeJSON(t, "night", "Night again"))
	write(t, filepath.Join(dir, "bad.json"), []byte("{nope"))
	write(t, filepath.Join(dir, "huge.json"), append(themeJSON(t, "huge", "Huge"), []byte(strings.Repeat(" ", MaxFileSize))...))
	write(t, filepath.Join(dir, "notes.txt"), []byte("hi"))
	write(t, filepath.Join(dir, "empty", "readme"), []byte("hi"))
	s := Load(dir)
	if len(s.Themes) != len(standardIDs)+2 {
		t.Fatalf("themes: %+v", s.Themes)
	}
	if s.Themes[2].ID != "light" || s.Themes[2].Name != "My light" || s.Themes[2].File != "my-light.json" {
		t.Errorf("override: %+v", s.Themes[2])
	}
	if th, ok := s.Find("night"); !ok || th.Name != "Night" {
		t.Errorf("night: %+v", th)
	}
	if _, ok := s.Find("cave"); !ok {
		t.Error("sub-folder theme missing")
	}
	got := map[string]string{}
	for _, p := range s.Problems {
		got[p.File] = p.Error
	}
	if len(got) != 3 || !strings.Contains(got["bad.json"], "JSON") || !strings.Contains(got["huge.json"], "larger") || !strings.Contains(got["zz.json"], "already used") {
		t.Errorf("problems: %v", got)
	}
}

func TestLoadMissing(t *testing.T) {
	s := Load(filepath.Join(t.TempDir(), "none"))
	if len(s.Themes) != len(standardIDs) || len(s.Problems) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestLoadSymlinkEscape(t *testing.T) {
	out := t.TempDir()
	write(t, filepath.Join(out, "secret.json"), themeJSON(t, "outside", "Outside"))
	write(t, filepath.Join(out, "pack", "theme.json"), themeJSON(t, "outside2", "Outside 2"))
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(out, "secret.json"), filepath.Join(dir, "link.json")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(out, "pack"), filepath.Join(dir, "pack")); err != nil {
		t.Skip(err)
	}
	s := Load(dir)
	for _, id := range []string{"outside", "outside2"} {
		if _, ok := s.Find(id); ok {
			t.Errorf("%s was read through a link out of the folder", id)
		}
	}
	if len(s.Problems) == 0 {
		t.Error("an escaping link should be reported")
	}
}

func TestParseV2(t *testing.T) {
	b, err := standardFS.ReadFile("standard/waypointmu.json")
	if err != nil {
		t.Fatal(err)
	}
	th, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(th)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"shape":`, `"widgets":`, `"layout":`, `"headerAccent":`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s is not passed on", want)
		}
	}
	bad := strings.Replace(string(out), `"shape":{`, `"shape":7,"x":{`, 1)
	if _, err := Parse([]byte(bad)); err == nil {
		t.Error("a shape that is not an object was accepted")
	}
}
