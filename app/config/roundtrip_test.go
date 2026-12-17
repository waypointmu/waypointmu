// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/core"
)

// Every field the world manager edits survives a save and a restart; worlds.tf stays in TF's
// /saveworld format, with the macro file in TF's own file field and nothing else of the client's.
func TestWorldManagerFieldsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	in := World{
		Name: "Typhon", Group: "Trek", Host: "typhon.example.org", Port: 1701, TLS: true, TLSVerify: "pin",
		Encoding: "latin1", Via: "direct", Notes: "line one\nline two", AutoConnect: true,
		Login:      &Login{Template: "connect {name} {password}", CharName: "Kirk", DelayMs: 500},
		MacrosFile: "~/typhon.tf", GameType: "cobramush", SoundMuted: true, LocalEcho: "on",
		DevHTTP: true, ScriptLimits: &core.ScriptLimits{Memory: 64 << 20}, Mxp: "on", Pueblo: "off",
		Lua: "on", JS: "off", LuaMode: "mudlet", MudletPush: "ask", UIPlace: "deny", Emoji: "off", EmojiType: "on",
	}
	saved, err := s.SaveWorld(in)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if !strings.Contains(string(b), `/test addworld("Typhon", "", "typhon.example.org", "1701", "Kirk", "", "~/typhon.tf", "x")`) {
		t.Fatalf("worlds.tf:\n%s", b)
	}
	for _, leak := range []string{"cobramush", "mudlet", "Trek", "line one"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("%q leaked into worlds.tf:\n%s", leak, b)
		}
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.World(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := saved
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after a restart\n got %+v\nwant %+v", got, want)
	}
	// "auto" is stored as detect; an unknown-looking type is refused
	got.GameType = "auto"
	if g, err := s2.SaveWorld(got); err != nil || g.GameType != "" {
		t.Fatalf("auto: %+v %v", g, err)
	}
	got.GameType = "Cobra MUSH"
	if _, err := s2.SaveWorld(got); err == nil {
		t.Fatal("bad game type saved")
	}
	// clearing the macro file clears TF's field
	got.GameType, got.MacrosFile = "", ""
	if _, err := s2.SaveWorld(got); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, WorldFileName))
	if strings.Contains(string(b), "typhon.tf") {
		t.Fatalf("macro file kept:\n%s", b)
	}
}
