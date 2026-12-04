// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg"
)

const mapSettings = `[
  {"key": "room_size", "type": "int", "default": 3, "label": "Room size", "min": 1, "max": 9},
  {"key": "show_exits", "type": "bool", "default": true, "label": "Show exits"},
  {"key": "style", "type": "choice", "choices": ["plain", "fancy"]},
  {"key": "token", "type": "string", "secret": true, "label": "API token"}
]`

// buildSettingsWPK packs a world package that declares settings.
func buildSettingsWPK(t *testing.T, id, version, settings string) []byte {
	t.Helper()
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "init.lua"), []byte("x = 1"), 0o644)
	data, _, err := pkg.Pack(src, pkg.WPKManifest{ID: id, Version: version, Kind: "world-package", Lang: "lua", Entry: "init.lua",
		Settings: json.RawMessage(settings)})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// installSettingsWPK installs a .wpk that declares settings in each world (as the registry would).
func installSettingsWPK(t *testing.T, m *Manager, id, settings string, worlds ...string) error {
	t.Helper()
	data := buildSettingsWPK(t, id, "1.0.0", settings)
	wr := &wpkRelease{signer: "k1", rel: pkg.Release{Version: "1.0.0", URL: "https://x/" + id + ".wpk", SHA256: sumOf(data)}}
	wr.entry.ID = id
	for _, w := range worlds {
		done, msg, gotErr := finish(t)
		m.commitWPK(Request{World: w}, wr, data, done)
		if *gotErr != nil {
			return *gotErr
		}
		_ = msg
	}
	return nil
}

// addGlobalSettings puts a client-wide package that declares settings in the library.
func addGlobalSettings(t *testing.T, m *Manager, id, settings string) {
	t.Helper()
	specs, err := pkg.ParseSettings(json.RawMessage(settings))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.lib.Add(NewCopy{ID: id, Kind: KindWPK, Scope: ScopeGlobal, Version: LibVersion{Version: "1", SHA256: "ab", Settings: specs},
		Fill: func(d string) error {
			_ = os.MkdirAll(d, 0o755)
			return os.WriteFile(filepath.Join(d, "init.js"), []byte("x"), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsSchemaCheckedAtInstall(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	if err := installSettingsWPK(t, m, "generic-map", mapSettings, "W"); err != nil {
		t.Fatal(err)
	}
	e, _ := m.Library().Entry("generic-map")
	if v := e.Newest(); v == nil || len(v.Settings) != 4 || v.Settings[2].Default != "plain" {
		t.Fatalf("schema not kept on the library version: %+v", e.Newest())
	}
	err := installSettingsWPK(t, m, "broken", `[{"key": "a", "type": "int", "default": "x"}]`, "W")
	if err == nil || !strings.Contains(err.Error(), "settings.a") || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("bad schema: %v", err)
	}
	if _, ok := m.Library().Entry("broken"); ok {
		t.Error("a package with a bad schema reached the library")
	}
	if _, ok := m.Get("W", "broken"); ok {
		t.Error("a package with a bad schema was added to the world")
	}
}

func TestSettingsPerWorld(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	if err := installSettingsWPK(t, m, "generic-map", mapSettings, "Achaea", "Nexus"); err != nil {
		t.Fatal(err)
	}
	var changes []SettingChange
	cancel := m.OnSettingChange(func(c SettingChange) { changes = append(changes, c) })
	if v, err := m.SetSettingText("Achaea", "generic-map", "room_size", "5"); err != nil || v != int64(5) {
		t.Fatalf("set: %v %v", v, err)
	}
	if _, err := m.SetSetting("Achaea", "generic-map", "room_size", 10.0); err == nil {
		t.Error("out of range accepted")
	}
	if _, err := m.SetSetting("Achaea", "generic-map", "nope", 1.0); err == nil || !strings.Contains(err.Error(), "room_size") {
		t.Errorf("unknown key: %v", err)
	}
	if _, err := m.SetSetting("Achaea", "generic-map", "token", "s3cret"); err != nil {
		t.Fatal(err)
	}
	// per world: Nexus keeps the defaults
	a, _ := m.SettingValues("Achaea", "generic-map")
	n, _ := m.SettingValues("Nexus", "generic-map")
	if a["room_size"] != int64(5) || a["token"] != "s3cret" || n["room_size"] != int64(3) || n["show_exits"] != true || n["token"] != "" {
		t.Errorf("values: %v %v", a, n)
	}
	// stored beside the world's data, never in the library copy
	p := filepath.Join(m.o.DataDir, "packages", "Achaea", "data", "generic-map.settings.json")
	if b, err := os.ReadFile(p); err != nil || !strings.Contains(string(b), `"room_size": 5`) {
		t.Fatalf("stored: %s %v", b, err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("settings file mode %v", st.Mode().Perm())
	}
	e, _ := m.Library().Entry("generic-map")
	_ = filepath.WalkDir(e.Newest().Path, func(p string, d os.DirEntry, err error) error {
		if strings.Contains(p, "settings") {
			t.Errorf("settings written into the library copy: %s", p)
		}
		return nil
	})
	if len(changes) != 2 || changes[0].World != "Achaea" || changes[0].Key != "room_size" || changes[0].Value != int64(5) || !changes[1].Secret {
		t.Errorf("changes: %+v", changes)
	}
	// the view masks the secret
	view, err := m.Settings("Achaea", "generic-map")
	if err != nil || len(view.Fields) != 4 || view.Note != "" {
		t.Fatalf("view: %+v %v", view, err)
	}
	tok := view.Fields[3]
	if !tok.Secret || !tok.IsSet || tok.Value != nil || tok.Default != nil {
		t.Errorf("secret shown: %+v", tok)
	}
	if b, _ := json.Marshal(view); strings.Contains(string(b), "s3cret") {
		t.Errorf("secret in the view's JSON: %s", b)
	}
	if f := view.Fields[0]; f.Value != int64(5) || !f.IsSet || f.World != "Achaea" || f.Label != "Room size" {
		t.Errorf("room_size field: %+v", f)
	}
	// reset one, then all
	changes = nil
	if err := m.ResetSettings("Achaea", "generic-map", "room_size"); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := m.Setting("Achaea", "generic-map", "room_size"); v != int64(3) || len(changes) != 1 || changes[0].Value != int64(3) {
		t.Errorf("reset one: %v %+v", v, changes)
	}
	if err := m.ResetSettings("Achaea", "generic-map"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("an empty settings file stays")
	}
	cancel()
	_, _ = m.SetSetting("Achaea", "generic-map", "style", "fancy")
	if len(changes) != 2 {
		t.Errorf("cancelled watcher still called: %+v", changes)
	}
	// a value a later schema refuses reads as the default
	_ = writeJSON(p, settingsFile{Schema: 1, Values: map[string]any{"room_size": 99, "style": "fancy"}})
	if v, _, _ := m.Setting("Achaea", "generic-map", "room_size"); v != int64(3) {
		t.Errorf("out-of-schema stored value: %v", v)
	}
	// uninstalling here removes its settings there
	done, _, gotErr := finish(t)
	m.Uninstall("Achaea", "generic-map", done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("uninstall left the world's settings")
	}
}

func TestSettingsGlobalAndHandle(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	addGlobalSettings(t, m, "notes", `[{"key": "colour", "type": "colour", "default": "#ffcc66"},
	  {"key": "size", "type": "number", "default": 1, "perWorld": true}]`)
	if _, err := m.SetSetting("Achaea", "notes", "colour", "#123"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.o.DataDir, "packages", "global", "notes.settings.json")); err != nil {
		t.Errorf("client-wide value not in the global file: %v", err)
	}
	if v, _, _ := m.Setting("Nexus", "notes", "colour"); v != "#112233" {
		t.Errorf("client-wide value not seen from another world: %v", v)
	}
	if _, err := m.SetSetting("", "notes", "size", 2.0); err == nil || !strings.Contains(err.Error(), "per world") {
		t.Errorf("per-world value without a world: %v", err)
	}
	if _, err := m.SetSetting("Achaea", "notes", "size", 2.0); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := m.Setting("Nexus", "notes", "size"); v != 1.0 {
		t.Errorf("per-world value leaked: %v", v)
	}
	// the package's handle: its own values, and changes where its world reads them
	h, ok := m.PackageSettings("Nexus", "pkg:notes")
	if !ok {
		t.Fatal("no handle")
	}
	if _, ok := m.PackageSettings("Nexus", "pkg:nothing"); ok {
		t.Error("handle for a package not in the library")
	}
	var seen []string
	cancel := h.Watch(func(k string, v any) { seen = append(seen, k+"="+pkg.Format(v)) })
	_, _ = m.SetSetting("Achaea", "notes", "size", 3.0) // Achaea's: not Nexus's business
	_, _ = m.SetSetting("Achaea", "notes", "colour", "#000")
	if _, err := h.Set("size", 4.0); err != nil {
		t.Fatal(err)
	}
	cancel()
	if strings.Join(seen, " ") != "colour=#000000 size=4" {
		t.Errorf("watch: %v", seen)
	}
	all, _ := h.All()
	if all["size"] != 4.0 || all["colour"] != "#000000" {
		t.Errorf("all: %v", all)
	}
	if v, err := h.Get("colour"); err != nil || v != "#000000" {
		t.Errorf("get: %v %v", v, err)
	}
	if _, err := h.Set("colour", "red"); err == nil {
		t.Error("handle set outside the schema")
	}
	sc, _ := h.Schema()
	if len(sc) != 2 || sc[0]["type"] != "colour" || sc[1]["perWorld"] != true {
		t.Errorf("schema: %v", sc)
	}
	if err := h.Reset(""); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.Get("size"); v != 1.0 {
		t.Errorf("reset: %v", v)
	}
	// client-wide view: the per-world one shows its default
	v, err := m.Settings("", "notes")
	if err != nil || v.Fields[0].World != "" || v.Fields[1].Value != 1.0 {
		t.Errorf("global view: %+v %v", v, err)
	}
}

func TestSettingsMudletPackageHasNone(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	install(t, m, "W", writePack(t, "pack", "1.0"))
	v, err := m.Settings("W", "pack")
	if err != nil || v.Note != NoSettingsNote || len(v.Fields) != 0 {
		t.Errorf("mudlet view: %+v %v", v, err)
	}
	if _, err := m.SetSetting("W", "pack", "x", 1.0); err == nil || !strings.Contains(err.Error(), "keeps its settings itself") {
		t.Errorf("mudlet set: %v", err)
	}
	if _, err := m.Settings("W", "nothing"); err == nil {
		t.Error("settings of a package not in the library")
	}
}

func TestPackageSettingsCommand(t *testing.T) {
	r := newCmdRig(t, "W", "V")
	if err := installSettingsWPK(t, r.m, "generic-map", mapSettings, "W", "V"); err != nil {
		t.Fatal(err)
	}
	out := r.run("W", "settings generic-map")
	for _, want := range []string{"generic-map settings in W:", "room_size", "3 (default)", "int, 1 to 9", "Room size",
		"choice: plain, fancy", "(secret: not set)"} {
		if !strings.Contains(out, want) {
			t.Errorf("list misses %q:\n%s", want, out)
		}
	}
	if out := r.run("W", "settings generic-map room_size 7"); !strings.Contains(out, "room_size in W: 7") {
		t.Errorf("set: %s", out)
	}
	if out := r.run("W", "settings generic-map show_exits=off style=FANCY"); !strings.Contains(out, "show_exits in W: off") || !strings.Contains(out, "style in W: fancy") {
		t.Errorf("key=value: %s", out)
	}
	if out := r.run("W", "settings generic-map room_size 12"); !strings.Contains(out, "1 to 9") {
		t.Errorf("out of range: %s", out)
	}
	if out := r.run("W", "settings generic-map token hunter2"); strings.Contains(out, "hunter2") || !strings.Contains(out, "secret") {
		t.Errorf("secret echoed: %s", out)
	}
	if out := r.run("W", "settings generic-map token"); strings.Contains(out, "hunter2") || !strings.Contains(out, "set, not shown") {
		t.Errorf("secret get: %s", out)
	}
	if out := r.run("W", "settings generic-map"); strings.Contains(out, "hunter2") || !strings.Contains(out, "7 ") {
		t.Errorf("list after: %s", out)
	}
	if out := r.run("W", "settings generic-map room_size"); !strings.Contains(out, "room_size in W: 7") {
		t.Errorf("get: %s", out)
	}
	if out := r.run("W", "settings generic-map -w V room_size"); !strings.Contains(out, "room_size in V: 3") {
		t.Errorf("-w: %s", out)
	}
	if out := r.run("W", "settings generic-map reset room_size"); !strings.Contains(out, "back to the default") {
		t.Errorf("reset one: %s", out)
	}
	if out := r.run("W", "settings generic-map reset"); !strings.Contains(out, "back to their defaults") {
		t.Errorf("reset: %s", out)
	}
	if out := r.run("", "settings generic-map"); !strings.Contains(out, "which world?") {
		t.Errorf("no world: %s", out)
	}
	if out := r.run("W", "info generic-map"); !strings.Contains(out, "room_size, show_exits, style, token (/package settings generic-map)") {
		t.Errorf("info: %s", out)
	}
	r.run("W", "install "+writePack(t, "pack", "1.0"))
	if out := r.run("W", "settings pack"); !strings.Contains(out, "keeps its settings itself") {
		t.Errorf("mudlet: %s", out)
	}
	if out := r.run("W", "settings nothing"); !strings.Contains(out, "no package") {
		t.Errorf("unknown: %s", out)
	}
}
