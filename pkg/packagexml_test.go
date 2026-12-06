// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"archive/tar"
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// tarEntry is one entry of a fixture archive.
type tarEntry struct {
	name string
	body string
	typ  byte // tar.TypeReg when zero
	link string
}

// buildArchive writes entries as a zstd-compressed tar, in the order given.
func buildArchive(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Mode: 0o644, Typeflag: typ, Linkname: e.link}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

const goodLayout = `<?xml version="1.0" encoding="UTF-8"?>
<layout format="1" id="example-main" version="1.0.0">
  <screen id="main" title="Main">
    <vbox gap="1c">
      <bar id="hp" value="{@Char.Vitals:hp}" max="{@Char.Vitals:maxhp}" label="Hit points"/>
      <textport id="text"/>
    </vbox>
  </screen>
</layout>
`

const goodJS = "// main.js\nwpmu.on('vitals', function (v) { return v.hp; });\n"
const goodLua = "-- main.lua\nlocal function vitals(v) return v.hp end\n"

// validDoc is a package that passes every rule; tests change one thing with strings.Replace.
const validDoc = `<?xml version="1.0" encoding="UTF-8"?>
<package id="example-vitals" version="1.2.0" format="1" scope="world">
  <title>Example vitals</title>
  <publisher name="Example Games" key="ed25519:4Qm"/>
  <requires edition="1" api="1">
    <feature>GNext.Layout</feature>
    <feature>GNext.Subscribe</feature>
  </requires>
  <entries>
    <entry lang="js" file="scripts/js/main.js" priority="1">
      <library id="cairn" version="^1.0"/>
    </entry>
    <entry lang="lua" file="scripts/lua/main.lua" priority="2"/>
  </entries>
  <subscribe pkg="Char.Vitals"/>
  <views>
    <view name="console" reads="Char.Vitals Space.Contacts">
      <layout file="layouts/console.xml" requires="graphical widgets"/>
      <layout file="layouts/console-tui.xml" requires="cell widgets"/>
    </view>
  </views>
  <routes>
    <route kind="ship" view="console" region="chrome"/>
    <route kind="room" id="transporter" view="console" priority="2"/>
  </routes>
  <permission name="media" reason="Play the alert sound"/>
</package>
`

// standardFiles are the files validDoc names, apart from package.xml.
func standardFiles() map[string]string {
	return map[string]string{
		"scripts/js/main.js":      goodJS,
		"scripts/lua/main.lua":    goodLua,
		"layouts/console.xml":     goodLayout,
		"layouts/console-tui.xml": goodLayout,
	}
}

// buildPackage makes an archive with package.xml first, then files in name order.
func buildPackage(t *testing.T, doc string, files map[string]string) []byte {
	t.Helper()
	entries := []tarEntry{{name: PackageXMLName, body: doc}}
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		entries = append(entries, tarEntry{name: n, body: files[n]})
	}
	return buildArchive(t, entries)
}

// testHost offers lua and js, the cairn library, the tokens and features validDoc needs.
func testHost() Host {
	return Host{
		Langs:    []string{"lua", "js"},
		Tokens:   []string{"graphical", "cell", "widgets"},
		Edition:  1,
		API:      1,
		Features: []string{"GNext.Layout", "GNext.Subscribe"},
		Library:  func(l LibraryRequire) bool { return l.ID == "cairn" },
	}
}

func replaceOnce(t *testing.T, s, old, new string) string {
	t.Helper()
	if strings.Count(s, old) != 1 {
		t.Fatalf("fixture text %q occurs %d times", old, strings.Count(s, old))
	}
	return strings.Replace(s, old, new, 1)
}

// replaceBetween replaces the text from the start tag through the end tag with repl.
func replaceBetween(t *testing.T, s, start, end, repl string) string {
	t.Helper()
	i := strings.Index(s, start)
	j := strings.Index(s, end)
	if i < 0 || j < 0 {
		t.Fatalf("fixture has no %s ... %s", start, end)
	}
	return s[:i] + repl + s[j+len(end):]
}

func TestPackageXMLValid(t *testing.T) {
	m, err := ReadPackage(buildPackage(t, validDoc, standardFiles()), testHost())
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "example-vitals" || m.Version != "1.2.0" || m.Title != "Example vitals" || m.Format != "1" {
		t.Errorf("identity: %+v", m)
	}
	if m.Kind != "world-package" || m.Scope.Default("") != ScopeWorld {
		t.Errorf("kind %q scope %v", m.Kind, m.Scope)
	}
	if m.Publisher == nil || m.Publisher.Name != "Example Games" {
		t.Errorf("publisher %+v", m.Publisher)
	}
	// js (priority 1) runs: its cairn requirement resolves
	if m.Entry != "scripts/js/main.js" || m.Lang != "js" || m.EntryNotRun != "" {
		t.Errorf("entry %q lang %q notrun %q", m.Entry, m.Lang, m.EntryNotRun)
	}
	if len(m.Entries) != 2 || m.Subscribe[0] != "Char.Vitals" {
		t.Errorf("entries %+v subscribe %v", m.Entries, m.Subscribe)
	}
	if len(m.Permissions) != 1 || m.Permissions[0] != "media" || m.PermissionReasons["media"] == "" {
		t.Errorf("permissions %v %v", m.Permissions, m.PermissionReasons)
	}
	v := m.Views[0]
	if v.Name != "console" || len(v.Reads) != 2 || v.Reads[1] != "Space.Contacts" || len(v.Layouts) != 2 || v.Layouts[0].Audience != "all" {
		t.Errorf("view %+v", v)
	}
	if len(m.Routes) != 2 || m.Routes[0].Region != "chrome" || m.Routes[1].Region != "main" || m.Routes[1].ID != "transporter" || m.Routes[1].Priority != 2 {
		t.Errorf("routes %+v", m.Routes)
	}
	if len(m.Files) != 5 {
		t.Errorf("files %d, want 5", len(m.Files))
	}
}

func TestGlobalPackageMayDeclareClientReach(t *testing.T) {
	doc := replaceOnce(t, validDoc, `scope="world"`, `scope="global"`)
	doc = replaceOnce(t, doc, `<permission name="media" reason="Play the alert sound"/>`,
		`<permission name="ui:commands" reason="Add a command"/>`)
	m, err := ReadPackage(buildPackage(t, doc, standardFiles()), testHost())
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != "extension" || m.Scope.Default("") != ScopeGlobal {
		t.Errorf("kind %q scope %v", m.Kind, m.Scope)
	}
}

func TestWorldPackageDeclaringClientReachRefused(t *testing.T) {
	for _, name := range []string{"ui:commands", "ui:client", "worlds:all"} {
		doc := replaceOnce(t, validDoc, `<permission name="media" reason="Play the alert sound"/>`,
			`<permission name="`+name+`" reason="x"/>`)
		_, err := ReadPackage(buildPackage(t, doc, standardFiles()), testHost())
		if err == nil || !strings.Contains(err.Error(), "Client reach") {
			t.Errorf("%s in a world package: err %v", name, err)
		}
	}
}

func TestPermissionVocabulary(t *testing.T) {
	ok := []string{"net:example.org", "fs:read:saves", "fs:write:saves", "notify", "media", "process", "ui:menu"}
	bad := []string{"net:", "fs:read:", "store", "gmcp:Char", "ui:window", "sound"}
	for _, p := range ok {
		if err := checkPermission(p, ScopeWorld); err != nil {
			t.Errorf("%s refused: %v", p, err)
		}
	}
	for _, p := range bad {
		if err := checkPermission(p, ScopeGlobal); err == nil {
			t.Errorf("%s accepted", p)
		}
	}
	doc := replaceOnce(t, validDoc, `name="media"`, `name="teleport"`)
	if _, err := ReadPackage(buildPackage(t, doc, standardFiles()), testHost()); err == nil || !strings.Contains(err.Error(), "unknown permission") {
		t.Errorf("unknown permission: %v", err)
	}
}

func TestPackageXMLRefusals(t *testing.T) {
	cases := []struct {
		name  string
		doc   string
		files func(map[string]string)
		want  string
	}{
		{"bad id", replaceOnce(t, validDoc, `id="example-vitals"`, `id="Example Vitals"`), nil, "does not match"},
		{"bad version", replaceOnce(t, validDoc, `version="1.2.0"`, `version="1.2"`), nil, "not semver"},
		{"format 2", replaceOnce(t, validDoc, `format="1"`, `format="2"`), nil, "format"},
		{"bad scope", replaceOnce(t, validDoc, `scope="world"`, `scope="local"`), nil, `scope "local"`},
		{"missing entry file", validDoc, func(f map[string]string) { delete(f, "scripts/lua/main.lua") }, "entry file"},
		{"missing layout file", validDoc, func(f map[string]string) { delete(f, "layouts/console-tui.xml") }, "layout file"},
		{"layout format 2", validDoc, func(f map[string]string) {
			f["layouts/console.xml"] = strings.Replace(goodLayout, `format="1"`, `format="2"`, 1)
		}, "layout format"},
		{"unmet edition", replaceOnce(t, validDoc, `edition="1"`, `edition="2"`), nil, "edition"},
		{"unmet feature", replaceOnce(t, validDoc, `<feature>GNext.Subscribe</feature>`, `<feature>GNext.Mapper</feature>`), nil, "GNext.Mapper"},
		{"route names a missing view", replaceOnce(t, validDoc, `view="console" region="chrome"`, `view="ghost" region="chrome"`), nil, "ghost"},
		{"entry language", replaceOnce(t, validDoc, `lang="lua"`, `lang="tf"`), nil, "want lua or js"},
		{"widgets file missing", replaceOnce(t, validDoc, `<subscribe pkg="Char.Vitals"/>`, `<subscribe pkg="Char.Vitals"/><widgets file="widgets.xml"/>`), nil, "widgets file"},
		{"view without layout", replaceBetween(t, validDoc, "<views>", "</views>", `<views><view name="empty"/></views>`), nil, "no layout"},
		{"bad library range", replaceOnce(t, validDoc, `version="^1.0"`, `version="latest"`), nil, "library"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := standardFiles()
			if c.files != nil {
				c.files(files)
			}
			_, err := ReadPackage(buildPackage(t, c.doc, files), testHost())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want one containing %q", err, c.want)
			}
		})
	}
}

func TestAnnouncedIDAndVersionMustMatch(t *testing.T) {
	h := testHost()
	h.AnnouncedVersion = "1.2.1"
	if _, err := ReadPackage(buildPackage(t, validDoc, standardFiles()), h); err == nil {
		t.Fatal("version differing from the announced one accepted")
	}
	h.AnnouncedVersion = "1.2.0"
	h.AnnouncedID = "other"
	if _, err := ReadPackage(buildPackage(t, validDoc, standardFiles()), h); err == nil {
		t.Fatal("id differing from the announced one accepted")
	}
}

// entryDoc is validDoc with its <entries> replaced.
func entryDoc(t *testing.T, entries string) string {
	t.Helper()
	i := strings.Index(validDoc, "<entries>")
	j := strings.Index(validDoc, "</entries>") + len("</entries>")
	return validDoc[:i] + "<entries>" + entries + "</entries>" + validDoc[j:]
}

func TestEntrySelection(t *testing.T) {
	jsCairn := `<entry lang="js" file="scripts/js/main.js" priority="1"><library id="cairn" version="^1.0"/></entry>`
	lua := `<entry lang="lua" file="scripts/lua/main.lua" priority="2"/>`
	cases := []struct {
		name      string
		entries   string
		host      func(*Host)
		wantFile  string
		wantNotOK string // EntryNotRun when no entry runs
	}{
		{name: "lowest priority runs", entries: jsCairn + lua, wantFile: "scripts/js/main.js"},
		{name: "language the client cannot run is skipped", entries: jsCairn + lua,
			host: func(h *Host) { h.Langs = []string{"lua"} }, wantFile: "scripts/lua/main.lua"},
		{name: "missing required library falls to the next entry", entries: jsCairn + lua,
			host: func(h *Host) { h.Library = nil }, wantFile: "scripts/lua/main.lua"},
		{name: "optional library does not block", entries: `<entry lang="lua" file="scripts/lua/main.lua"><library id="other" version="^1.0" optional="true"/></entry>`,
			host: func(h *Host) { h.Library = nil }, wantFile: "scripts/lua/main.lua"},
		{name: "tokens the client lacks skip an entry", entries: `<entry lang="js" file="scripts/js/main.js" requires="truecolor" priority="1"/>` + lua,
			wantFile: "scripts/lua/main.lua"},
		{name: "ties go to document order", entries: `<entry lang="lua" file="scripts/lua/main.lua" priority="1"/>` +
			`<entry lang="js" file="scripts/js/main.js" priority="1"/>`, wantFile: "scripts/lua/main.lua"},
		{name: "no entry runs, layouts still run", entries: jsCairn,
			host: func(h *Host) { h.Library = nil }, wantNotOK: "missing_library"},
		{name: "no entry runs for a language, layouts still run", entries: jsCairn,
			host: func(h *Host) { h.Langs = []string{"lua"} }, wantNotOK: "not_implemented"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := testHost()
			if c.host != nil {
				c.host(&h)
			}
			m, err := ReadPackage(buildPackage(t, entryDoc(t, c.entries), standardFiles()), h)
			if err != nil {
				t.Fatal(err)
			}
			if m.Entry != c.wantFile || m.EntryNotRun != c.wantNotOK {
				t.Fatalf("entry %q notrun %q, want %q notrun %q", m.Entry, m.EntryNotRun, c.wantFile, c.wantNotOK)
			}
		})
	}
}

func TestPackageWithNoEntryAndNoLayoutRefused(t *testing.T) {
	// one js entry that needs cairn, and no views or routes: nothing to run and nothing to show
	doc := entryDoc(t, `<entry lang="js" file="scripts/js/main.js"><library id="cairn" version="^1.0"/></entry>`)
	doc = replaceBetween(t, doc, "<views>", "</views>", "")
	doc = replaceBetween(t, doc, "<routes>", "</routes>", "")
	h := testHost()
	h.Library = nil
	_, err := ReadPackage(buildPackage(t, doc, standardFiles()), h)
	if err == nil || !strings.Contains(err.Error(), "missing_library") {
		t.Fatalf("err %v, want refused with missing_library", err)
	}
}

func TestRoutesDefaults(t *testing.T) {
	m, err := ReadPackage(buildPackage(t, validDoc, standardFiles()), testHost())
	if err != nil {
		t.Fatal(err)
	}
	if m.Routes[0].Kind != "ship" || m.Routes[0].ID != "" || m.Routes[0].Priority != 0 {
		t.Errorf("route %+v", m.Routes[0])
	}
}

func TestArchiveFormatRules(t *testing.T) {
	both := []tarEntry{{name: ManifestJSONName, body: "{}"}, {name: PackageXMLName, body: validDoc}}
	if _, err := ReadPackage(buildArchive(t, both), testHost()); err == nil || !strings.Contains(err.Error(), "both") {
		t.Errorf("both formats: %v", err)
	}
	if _, err := ReadPackage(buildArchive(t, []tarEntry{{name: "readme.txt", body: "x"}}), testHost()); err == nil || !strings.Contains(err.Error(), "neither") {
		t.Errorf("neither format: %v", err)
	}
	second := []tarEntry{{name: "scripts/js/main.js", body: goodJS}, {name: PackageXMLName, body: validDoc}}
	if _, err := ReadPackage(buildArchive(t, second), testHost()); err == nil || !strings.Contains(err.Error(), "first entry") {
		t.Errorf("package.xml not first: %v", err)
	}
	if !IsPackageName("a.gnpk") || !IsPackageName("a.WPK") || IsPackageName("a.zip") {
		t.Error("extensions")
	}
}

func TestArchiveRejections(t *testing.T) {
	base := func(extra ...tarEntry) []byte {
		return buildArchive(t, append([]tarEntry{{name: PackageXMLName, body: validDoc}}, extra...))
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"symlink", base(tarEntry{name: "scripts/x", typ: tar.TypeSymlink, link: "/etc/passwd"}), "not a regular file"},
		{"dot-dot", base(tarEntry{name: "a/../b", body: "x"}), "bad file name"},
		{"leading slash", base(tarEntry{name: "/abs", body: "x"}), "bad file name"},
		{"bad character", base(tarEntry{name: "a b.txt", body: "x"}), "bad file name"},
		{"duplicate", base(tarEntry{name: "a.txt", body: "x"}, tarEntry{name: "a.txt", body: "y"}), "listed twice"},
		{"ratio", base(tarEntry{name: "data/zeros.bin", body: strings.Repeat("a", 2<<20)}), "times its archive size"},
		{"script size", base(tarEntry{name: "scripts/js/big.js", body: strings.Repeat("x", MaxScriptModule+1)}), "larger than"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ReadPackage(c.data, testHost())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want one containing %q", err, c.want)
			}
		})
	}
	// random bytes do not compress, so the archive is larger than the limit
	noise := make([]byte, MaxPackageArchive+1<<10)
	rand.New(rand.NewSource(1)).Read(noise)
	if _, err := ReadPackage(base(tarEntry{name: "data/noise.bin", body: string(noise)}), testHost()); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("archive over the size limit: %v", err)
	}
	var many []tarEntry
	for i := 0; i <= MaxPackageFiles; i++ {
		many = append(many, tarEntry{name: "d/f" + strconv.Itoa(i), body: "x"})
	}
	if _, err := ReadPackage(base(many...), testHost()); err == nil {
		t.Fatal("more files than the limit accepted")
	}
}

func TestManifestJSONStillReads(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "stdlib.tf"), []byte("/def x = y\n"), 0o644)
	data, _, err := Pack(src, WPKManifest{ID: "tf-lib", Version: "5.0.8", Kind: "library"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := ReadPackage(data, testHost())
	if err != nil || m.ID != "tf-lib" || m.Kind != "library" || m.Entry != "" {
		t.Fatalf("manifest.json archive: %+v %v", m, err)
	}
	if _, err := Unpack(data, filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatal(err)
	}
}

func TestUnpackPackageWritesPackageXML(t *testing.T) {
	data := buildPackage(t, validDoc, standardFiles())
	dst := filepath.Join(t.TempDir(), "pkg")
	m, err := UnpackPackage(data, dst, testHost())
	if err != nil || m.Entry != "scripts/js/main.js" {
		t.Fatal(err, m.Entry)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "scripts", "js", "main.js")); err != nil || string(b) != goodJS {
		t.Fatal("entry not written", err)
	}
	if _, err := os.Stat(filepath.Join(dst, PackageXMLName)); err != nil {
		t.Fatal("package.xml not written")
	}
}

func TestParseLayout(t *testing.T) {
	l, err := ParseLayout([]byte(goodLayout))
	if err != nil || l.ID != "example-main" || l.Version != "1.0.0" || len(l.Screens) != 1 || l.Screens[0] != "main" {
		t.Fatalf("layout %+v %v", l, err)
	}
	for _, bad := range []string{
		`<layout format="2" id="a" version="1.0.0"><screen id="m"/></layout>`,
		`<layout id="a" version="1.0.0"><screen id="m"/></layout>`,
		`<layout format="1" id="a" version="1.0"><screen id="m"/></layout>`,
		`<layout format="1" id="a" version="1.0.0"></layout>`,
		`<package format="1"/>`,
	} {
		if _, err := ParseLayout([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestSoundMap(t *testing.T) {
	evs, err := ParseSoundMap([]byte(`<sounds format="1">
  <event name="alert.red" file="sounds/red-alert.ogg" priority="8" volume="0.8"/>
  <event name="weapon.phaser" file="sounds/phaser.wav" priority="5"/>
  <event name="ui.select" file="sounds/click.ogg" on_stop="ui.release"/>
</sounds>`))
	if err != nil || len(evs) != 3 {
		t.Fatal(err, evs)
	}
	if evs[0].Priority == nil || *evs[0].Priority != 8 || evs[0].Volume == nil || *evs[0].Volume != 0.8 {
		t.Errorf("alert.red %+v", evs[0])
	}
	if evs[1].Volume != nil || evs[2].Priority != nil || evs[2].OnStop != "ui.release" {
		t.Errorf("defaults %+v %+v", evs[1], evs[2])
	}
	if _, err := ParseSoundMap([]byte(`<sounds format="1"><event file="a.ogg"/></sounds>`)); err == nil {
		t.Error("event without a name accepted")
	}
	if _, err := ParseSoundMap([]byte(`<sounds format="2"/>`)); err == nil {
		t.Error("format 2 accepted")
	}
}

func TestSoundFileMissingIsReportedNotRefused(t *testing.T) {
	files := standardFiles()
	files["sounds/map.xml"] = `<sounds format="1"><event name="alert.red" file="sounds/red-alert.ogg"/></sounds>`
	m, err := ReadPackage(buildPackage(t, validDoc, files), testHost())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sounds) != 1 || len(m.Reports) != 1 || !strings.Contains(m.Reports[0], "red-alert.ogg") {
		t.Fatalf("sounds %+v reports %v", m.Sounds, m.Reports)
	}
}
