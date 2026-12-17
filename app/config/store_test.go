package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

func TestDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := s.Settings()
	if st.Theme != "waypointmu" || st.Notifications || !st.Truecolor || st.DefaultEncoding != "utf-8" || st.ScrollbackLines != 20000 || !st.Linkify || !st.PauseOnScroll {
		t.Fatalf("bad defaults %+v", st)
	}
	w, err := s.SaveWorld(World{Name: " Trek ", Host: "startrekkin.net", Port: 1701, Login: &Login{Template: "connect {name} {password}", CharName: "kirk", HasPassword: true}})
	if err != nil {
		t.Fatal(err)
	}
	if w.ID == "" || w.Name != "Trek" || w.Encoding != "utf-8" || w.TLSVerify != "strict" || w.Via != "direct" {
		t.Fatalf("bad world %+v", w)
	}
	if w.Login.HasPassword {
		t.Fatal("hasPassword must not be settable through SaveWorld")
	}
	if err := s.SetHasPassword(w.ID, true); err != nil {
		t.Fatal(err)
	}
	// edit keeps the flag
	w.Notes = "n"
	w.Login.HasPassword = false
	w2, _ := s.SaveWorld(w)
	if !w2.Login.HasPassword {
		t.Fatal("flag lost on edit")
	}
	st.Theme = "light"
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWindow(Window{X: 1, Y: 2, Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
	q, _ := s.SaveSquatter(Squatter{Name: "home", Host: "h", Port: 10327})

	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Worlds(); len(got) != 1 || got[0].Notes != "n" || got[0].Login.CharName != "kirk" {
		t.Fatalf("reload worlds %+v", got)
	}
	if s2.Settings().Theme != "light" || !s2.Window().Valid || s2.Window().Width != 800 {
		t.Fatal("reload settings/window")
	}
	if sq := s2.Squatters(); len(sq) != 1 || sq[0].ID != q.ID {
		t.Fatal("reload squatters")
	}
	if err := s2.DeleteWorld(w.ID); err != nil || len(s2.Worlds()) != 0 {
		t.Fatal("delete")
	}
	if err := s2.DeleteWorld("nope"); err != ErrNotFound {
		t.Fatal("want ErrNotFound")
	}
}

func TestNoPasswordOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_, _ = s.SaveWorld(World{Name: "a", Host: "h", Port: 1, Login: &Login{Template: "connect {name} {password}"}})
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if strings.Contains(string(b), "password\":") && strings.Contains(string(b), `"password": "`) {
			t.Fatal("plaintext password field on disk")
		}
		if info, _ := e.Info(); info.Mode().Perm() != 0o600 {
			t.Fatalf("%s perms %v", e.Name(), info.Mode().Perm())
		}
	}
}

func TestValidation(t *testing.T) {
	s, _ := Open(t.TempDir())
	for _, w := range []World{
		{Host: "h", Port: 1}, {Name: "a", Port: 1}, {Name: "a", Host: "h", Port: 0},
		{Name: "a", Host: "h", Port: 70000}, {Name: "a", Host: "h", Port: 1, Encoding: "ebcdic"},
		{Name: "a", Host: "h", Port: 1, TLSVerify: "maybe"},
	} {
		if _, err := s.SaveWorld(w); err == nil {
			t.Fatalf("want error for %+v", w)
		}
	}
	bad := DefaultSettings()
	bad.ScrollbackLines = 5
	if s.SaveSettings(bad) == nil {
		t.Fatal("small scrollback accepted")
	}
	tc := DefaultSettings()
	tc.Truecolor = false
	_ = s.SaveSettings(tc)
	if !s.Settings().Truecolor {
		t.Fatal("truecolor must stay on")
	}
}

func TestSeedWorldsOnlyOnAFirstRun(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	defs := []World{{Name: "A", Host: "a.example.org", Port: 1}, {Name: "B", Host: "b.example.org", Port: 2, GameType: "pennmush"}}
	if ok, err := s.SeedWorlds(defs); err != nil || !ok {
		t.Fatalf("first run: %v %v", ok, err)
	}
	if got := s.Worlds(); len(got) != 2 || got[0].ID == "" || got[1].GameType != "pennmush" {
		t.Fatalf("%+v", got)
	}
	// the user deletes them all: a restart must not bring them back
	for _, w := range s.Worlds() {
		if err := s.DeleteWorld(w.ID); err != nil {
			t.Fatal(err)
		}
	}
	s2, _ := Open(dir)
	if ok, _ := s2.SeedWorlds(defs); ok || len(s2.Worlds()) != 0 {
		t.Fatalf("seeded again over a world file: %+v", s2.Worlds())
	}
}

func TestLocalEchoDefaultsAndWorldValue(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Settings().LocalEcho {
		t.Fatal("local echo is off by default")
	}
	w, err := s.SaveWorld(World{Name: "A", Host: "h", Port: 1})
	if err != nil || w.LocalEcho != "" {
		t.Fatalf("a world follows the setting by default: %+v %v", w, err)
	}
	w.LocalEcho = "off"
	got, err := s.SaveWorld(w)
	if err != nil || got.LocalEcho != "off" {
		t.Fatalf("%+v %v", got, err)
	}
	w.LocalEcho = "maybe"
	if _, err := s.SaveWorld(w); err == nil {
		t.Fatal("a bad value is refused")
	}
}

// Every world has a group: one saved or loaded without it lands in the default group.
func TestWorldsAlwaysHaveAGroup(t *testing.T) {
	s, _ := Open(t.TempDir())
	w, err := s.SaveWorld(World{Name: "A", Host: "a.example", Port: 4201})
	if err != nil {
		t.Fatal(err)
	}
	if w.Group != DefaultGroup {
		t.Fatalf("a world saved with no group gets %q, got %q", DefaultGroup, w.Group)
	}
	w2, _ := s.SaveWorld(World{Name: "B", Host: "b.example", Port: 4201, Group: "  Mine  "})
	if w2.Group != "Mine" {
		t.Fatalf("a group name is trimmed: %q", w2.Group)
	}
}

// legacyStore migrates a folder holding the given old-format files and opens the result.
func legacyStore(t *testing.T, files map[string]string) (*Store, string) {
	t.Helper()
	legacy, dir := t.TempDir(), t.TempDir()
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(legacy, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Migrate(dir, legacy); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestCorruptAndFutureVersion(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ClientFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil || len(s.Worlds()) != 0 || s.Settings().Theme != "waypointmu" {
		t.Fatalf("corrupt should reset: %v", err)
	}
	m, _ := filepath.Glob(filepath.Join(dir, ClientFileName+".corrupt-*"))
	if len(m) != 1 {
		t.Fatal("corrupt file not preserved")
	}
	_ = os.WriteFile(filepath.Join(dir, ClientFileName), []byte(`{"version": 99}`), 0o600)
	if _, err := Open(dir); err == nil {
		t.Fatal("future version must be an error")
	}
}

func TestPartialSettingsKeepDefaults(t *testing.T) {
	s, _ := legacyStore(t, map[string]string{"settings.json": `{"version":1,"settings":{"theme":"light"}}`})
	if st := s.Settings(); st.Theme != "light" || st.ScrollbackLines != 20000 || !st.Linkify {
		t.Fatalf("%+v", st)
	}
}

func TestOldSettingsFileGetsCommandWindowDefaults(t *testing.T) {
	s, _ := legacyStore(t, map[string]string{"settings.json": `{"version":1,"settings":{"theme":"light","fontFamily":"x","fontSize":14,"scrollbackLines":20000,"defaultEncoding":"utf-8","truecolor":true}}`})
	st := s.Settings()
	if st.Theme != "light" || !st.SoftcodeJoin || !st.StripBlankLines || st.HistoryMax != 20000 || st.EditorHeight != 240 || st.InputHeight != 0 {
		t.Fatalf("%+v", st)
	}
}

// A saved "dark" from before the brand theme switches to WaypointMU once; a "dark" chosen afterwards stays dark.
func TestDarkThemeSwitchesToBrandOnce(t *testing.T) {
	s, _ := legacyStore(t, map[string]string{"settings.json": `{"version":1,"settings":{"theme":"dark","fontSize":14,"scrollbackLines":20000,"defaultEncoding":"utf-8"}}`})
	if got := s.Settings().Theme; got != "waypointmu" {
		t.Fatalf("theme %q, want waypointmu", got)
	}
	st := s.Settings()
	st.Theme = "dark"
	st.BrandTheme = false // the window doesn't send the flag
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().Theme; got != "dark" {
		t.Fatalf("chosen theme %q, want dark", got)
	}
}

// A settings file from a build that had the "Follow the system" theme becomes the default theme.
func TestSystemThemeMigratesToDefault(t *testing.T) {
	s, _ := legacyStore(t, map[string]string{"settings.json": `{"version":1,"settings":{"theme":"system","fontSize":14,"scrollbackLines":20000,"defaultEncoding":"utf-8"}}`})
	if got := s.Settings().Theme; got != "waypointmu" {
		t.Fatalf("theme %q, want waypointmu", got)
	}
	st := s.Settings()
	st.Theme = "system"
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().Theme; got != "waypointmu" {
		t.Fatalf("saved theme %q, want waypointmu", got)
	}
}

// The world list is worlds.tf in TinyFugue's /saveworld format, shared with wpmu: a world either
// program adds shows up in the other, the client's own fields survive a /saveworld from wpmu, and
// no password the client knows is written there.
func TestSharedWorldFile(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	w, err := s.SaveWorld(World{Name: "Test Game", Host: "127.0.0.1", Port: 4101, Notes: "mine",
		Login: &Login{Template: "connect {name} {password}", CharName: "alice"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.SetHasPassword(w.ID, true)
	b, _ := os.ReadFile(filepath.Join(dir, WorldFileName))
	if !strings.Contains(string(b), `/test addworld("Test_Game", "", "127.0.0.1", "4101", "alice", "")`) {
		t.Fatalf("worlds.tf:\n%s", b)
	}
	// wpmu adds a world (with its own password) and rewrites the file as /saveworld does
	content := string(b) + `/test addworld("nexus", "tiny", "nexus.example", "4201", "bob", "pw", "", "x")` + "\n"
	if err := os.WriteFile(filepath.Join(dir, WorldFileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(filepath.Join(dir, WorldFileName), future, future)
	ws := s.Worlds()
	if len(ws) != 2 || ws[0].Notes != "mine" || !ws[0].Login.HasPassword || ws[1].Name != "nexus" || !ws[1].TLS || ws[1].Login.CharName != "bob" {
		t.Fatalf("%+v", ws)
	}
	if s.FilePassword(ws[1].ID) != "pw" {
		t.Fatal("wpmu's password not used")
	}
	// the client edits wpmu's world: its type and password stay in the file
	ws[1].Notes = "theirs"
	if _, err := s.SaveWorld(ws[1]); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, WorldFileName))
	if !strings.Contains(string(b), `/test addworld("nexus", "tiny", "nexus.example", "4201", "bob", "pw", "", "x")`) {
		t.Fatalf("wpmu's record changed:\n%s", b)
	}
	// a restart sees the same
	s2, _ := Open(dir)
	if got := s2.Worlds(); len(got) != 2 || got[1].Notes != "theirs" || got[0].ID != w.ID {
		t.Fatalf("%+v", got)
	}
	// a rename moves the record
	got := s2.Worlds()[0]
	got.Name = "Renamed"
	if _, err := s2.SaveWorld(got); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, WorldFileName))
	if strings.Contains(string(b), "Test_Game") || !strings.Contains(string(b), `"Renamed"`) {
		t.Fatalf("rename:\n%s", b)
	}
}

func TestWorldScriptLimitsValidated(t *testing.T) {
	s, _ := Open(t.TempDir())
	// a soft deadline above the (global) hard deadline is refused
	bad := World{Name: "a", Host: "h", Port: 1, ScriptLimits: &core.ScriptLimits{SoftDeadline: core.Duration(5 * time.Second)}}
	if _, err := s.SaveWorld(bad); err == nil || !strings.Contains(err.Error(), "script_soft_deadline") {
		t.Fatalf("want a script_soft_deadline error, got %v", err)
	}
	ok := World{Name: "a", Host: "h", Port: 1, ScriptLimits: &core.ScriptLimits{SendRate: 10}}
	w, err := s.SaveWorld(ok)
	if err != nil || w.ScriptLimits == nil || w.ScriptLimits.SendRate != 10 {
		t.Fatalf("override not kept: %v %+v", err, w.ScriptLimits)
	}
	// an empty override is no override
	w.ScriptLimits = &core.ScriptLimits{}
	if w, err = s.SaveWorld(w); err != nil || w.ScriptLimits != nil {
		t.Fatalf("empty override kept: %v %+v", err, w.ScriptLimits)
	}
}

// Preferences > Scripting: the language switches, the Lua dialect and where script errors show.
func TestScriptingSettings(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	for _, w := range []World{
		{Name: "a", Host: "h", Port: 1, Lua: "maybe"},
		{Name: "a", Host: "h", Port: 1, JS: "yes"},
		{Name: "a", Host: "h", Port: 1, LuaMode: "zmud"},
	} {
		if _, err := s.SaveWorld(w); err == nil {
			t.Fatalf("want error for %+v", w)
		}
	}
	w, err := s.SaveWorld(World{Name: "a", Host: "h", Port: 1, Lua: "off", JS: "on", LuaMode: "mudlet"})
	if err != nil || w.Lua != "off" || w.JS != "on" || w.LuaMode != "mudlet" {
		t.Fatalf("%+v %v", w, err)
	}
	d := DefaultSettings()
	if d.ScriptErrors != "output" || !d.ScriptStackTraces || d.LuaOff || d.JSOff {
		t.Fatalf("defaults %+v", d)
	}
	d.ScriptErrors = "elsewhere"
	if s.SaveSettings(d) == nil {
		t.Fatal("bad scriptErrors accepted")
	}
	d.ScriptErrors, d.LuaOff = "", true
	if err := s.SaveSettings(d); err != nil || s.Settings().ScriptErrors != "output" || !s.Settings().LuaOff {
		t.Fatalf("%+v %v", s.Settings(), err)
	}
	// a restart keeps them
	s2, _ := Open(dir)
	if got := s2.Worlds(); len(got) != 1 || got[0].LuaMode != "mudlet" || got[0].Lua != "off" || !s2.Settings().LuaOff {
		t.Fatalf("%+v %+v", got, s2.Settings())
	}
}

// A first start has Typhon Accords in its world list (a CobraMUSH game); an existing folder does not
// get it, and a deleted default does not come back.
func TestDefaultWorldOnAFirstStartOnly(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SeedDefaultWorlds(); err != nil || !ok {
		t.Fatalf("first start: %v %v", ok, err)
	}
	ws := s.Worlds()
	if len(ws) != 1 || ws[0].Name != "Typhon Accords" || ws[0].Host != "startrekkin.net" || ws[0].Port != 1701 || ws[0].GameType != "cobramush" {
		t.Fatalf("worlds %+v", ws)
	}
	if err := s.DeleteWorld(ws[0].ID); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(dir)
	if ok, _ := s2.SeedDefaultWorlds(); ok || len(s2.Worlds()) != 0 {
		t.Fatalf("the deleted default came back: %+v", s2.Worlds())
	}
	// an existing folder (settings already there) is never seeded
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, ClientFileName), []byte(`{"version":1}`), 0o600)
	s3, _ := Open(old)
	if ok, _ := s3.SeedDefaultWorlds(); ok || len(s3.Worlds()) != 0 {
		t.Fatalf("an existing folder got default worlds: %+v", s3.Worlds())
	}
}
