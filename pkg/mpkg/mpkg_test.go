// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/fetch"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

const sampleXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
	<TriggerPackage>
		<TriggerGroup isActive="yes" isFolder="yes" isTempTrigger="no" isMultiline="no">
			<name>group</name><script></script>
			<regexCodeList /><regexCodePropertyList />
			<Trigger isActive="yes" isFolder="no" isMultiline="yes" isFilterTrigger="no" isColorizerTrigger="yes">
				<name>hp</name><script>echo("x&#27;y")</script>
				<conditonLineDelta>2</conditonLineDelta><mStayOpen>1</mStayOpen>
				<mCommand>look</mCommand><mFgColor>#ff0000</mFgColor><mBgColor>#000000</mBgColor>
				<regexCodeList><string>^HP: (\d+)</string><string>ANSI_COLORS_F{001}_B{IGNORE}</string></regexCodeList>
				<regexCodePropertyList><integer>1</integer><integer>6</integer></regexCodePropertyList>
			</Trigger>
		</TriggerGroup>
	</TriggerPackage>
	<TimerPackage><Timer isActive="yes" isFolder="no" isTempTimer="no" isOffsetTimer="no"><name>t</name><script>x=1</script><command></command><time>00:01:02.500</time></Timer></TimerPackage>
	<AliasPackage><Alias isActive="yes" isFolder="no"><name>a</name><script>send("hi")</script><command></command><regex>^hi$</regex></Alias></AliasPackage>
	<ActionPackage><ActionGroup isActive="yes" isFolder="yes" isPushButton="no"><name>bar</name><Action isActive="yes" isFolder="no" isPushButton="yes"><name>b</name><commandButtonUp>up</commandButtonUp><commandButtonDown>down</commandButtonDown></Action></ActionGroup></ActionPackage>
	<ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>function s() end</script><eventHandlerList><string>gmcp.Char</string></eventHandlerList></Script></ScriptPackage>
	<KeyPackage><Key isActive="yes" isFolder="no"><name>k</name><script></script><command>north</command><keyCode>16777235</keyCode><keyModifier>0</keyModifier></Key></KeyPackage>
	<VariablePackage><HiddenVariables/><Variable><name>v</name><keyType>4</keyType><value>7</value><valueType>3</valueType></Variable></VariablePackage>
	<HelpPackage><helpURL></helpURL></HelpPackage>
</MudletPackage>`

func TestParse(t *testing.T) {
	d, err := Parse(strings.NewReader(sampleXML))
	if err != nil {
		t.Fatal(err)
	}
	tr := d.Triggers[0].Children[0]
	if tr.Name != "hp" || !tr.Multiline || tr.Delta != 2 || tr.StayOpen != 1 || tr.Command != "look" || !tr.Colorizer {
		t.Errorf("trigger: %+v", tr)
	}
	if len(tr.Patterns) != 2 || tr.Patterns[0].Type != PatRegex || tr.Patterns[1].Type != PatColor {
		t.Errorf("patterns: %+v", tr.Patterns)
	}
	if tr.Script != "echo(\"x\x1by\")" {
		t.Errorf("control character: %q", tr.Script)
	}
	if d.Timers[0].Interval != 62*time.Second+500*time.Millisecond {
		t.Errorf("timer: %v", d.Timers[0].Interval)
	}
	if d.Aliases[0].Regex != "^hi$" || d.Scripts[0].Handlers[0] != "gmcp.Char" || d.Keys[0].KeyCode != 16777235 {
		t.Errorf("alias/script/key: %+v %+v %+v", d.Aliases[0], d.Scripts[0], d.Keys[0])
	}
	b := d.Buttons[0].Children[0]
	if !b.Push || b.Command != "up" || b.ButtonDown != "down" {
		t.Errorf("button: %+v", b)
	}
	if d.Variables[0].Name != "v" || d.Variables[0].ValueType != 3 {
		t.Errorf("variables: %+v", d.Variables)
	}
	if len(d.Ignored) != 1 || d.Ignored[0] != "HelpPackage" {
		t.Errorf("ignored: %v", d.Ignored)
	}
	c := d.Count()
	if c[KindTrigger] != 2 || c[KindAction] != 2 || c["variable"] != 1 {
		t.Errorf("count: %v", c)
	}
}

func TestConfigAndNames(t *testing.T) {
	info, err := ReadConfig("mpackage = [[My Pack.mpackage]]\nversion = 1.5\ntitle = 'T'\nlocal x = 3\nfunction f() end")
	if err != nil {
		t.Fatal(err)
	}
	if info["mpackage"] != "My Pack.mpackage" || info["version"] != "1.5" || info["title"] != "T" {
		t.Errorf("info: %v", info)
	}
	if _, err := ReadConfig("while true do end"); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("endless config: %v", err)
	}
	if _, err := ReadConfig("io.open('x')"); err == nil {
		t.Error("io should be absent")
	}
	if SanitizeName("dir/x.zip.xml") != "x" || SanitizeName(`a\b.mpackage`) != "ab" || SanitizeName(".x.zipml") != "" {
		t.Errorf("sanitize: %q %q %q", SanitizeName("dir/x.zip.xml"), SanitizeName(`a\b.mpackage`), SanitizeName(".x.zipml"))
	}
	for _, bad := range []string{"", "..", "packages", "a/b"} {
		if CheckName(bad) == nil {
			t.Errorf("CheckName(%q) should refuse", bad)
		}
	}
	if Slug("AbandonedRealms -  Gui Add-on") != "abandonedrealms-gui-add-on" {
		t.Errorf("slug: %s", Slug("AbandonedRealms -  Gui Add-on"))
	}
}

func makeZip(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArchive(t *testing.T) {
	data := makeZip(t, map[string]string{"config.lua": "mpackage='renamed'\nversion='2'", "pack.xml": sampleXML, "img/a.png": "png"})
	a, err := ReadArchive("pack.mpackage", data)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "renamed" || a.Info["version"] != "2" || len(a.Docs) != 1 || string(a.Files["img/a.png"]) != "png" {
		t.Errorf("archive: %s %v %d", a.Name, a.Info, len(a.Docs))
	}
	if _, err := ReadArchive("evil.zip", makeZip(t, map[string]string{"../x.xml": sampleXML})); err == nil {
		t.Error("escaping path accepted")
	}
	if _, err := ReadArchive("none.zip", makeZip(t, map[string]string{"sub/x.xml": sampleXML})); err == nil {
		t.Error("archive without a root document accepted")
	}
	dir := t.TempDir()
	if err := a.Unpack(dir); err != nil {
		t.Fatal(err)
	}
	b, err := ReadFolder(dir)
	if err != nil || b.Name != "renamed" || len(b.Docs) != 1 {
		t.Fatalf("folder: %v %+v", err, b)
	}
}

// fakeTarget records what the manager loads.
type fakeTarget struct {
	loaded map[string]int
	events []string
}

func (f *fakeTarget) Mudlet() bool { return true }
func (f *fakeTarget) LoadMudlet(r Record, a *Archive, install bool) error {
	f.loaded[r.Name]++
	if install {
		f.events = append(f.events, "install "+r.Name)
	}
	return nil
}
func (f *fakeTarget) LoadWPK(r Record, src []byte) error { f.loaded[r.Name]++; return nil }
func (f *fakeTarget) Unload(r Record, uninstall bool) {
	delete(f.loaded, r.Name)
	if uninstall {
		f.events = append(f.events, "uninstall "+r.Name)
	}
}
func (f *fakeTarget) Owned(owner string) map[string]int {
	return map[string]int{"triggers": f.loaded[strings.TrimPrefix(owner, "pkg:")]}
}

type answer bool

func (a answer) Confirm(c Consent, f func(bool)) { f(bool(a)) }

func newTestManager(t *testing.T, ask Asker) (*Manager, *fakeTarget, *[]string) {
	dir := t.TempDir()
	ft := &fakeTarget{loaded: map[string]int{}}
	var out []string
	m := NewManager(Options{DataDir: dir, Target: func(string) Target { return ft }, Asker: ask,
		Output: func(w, s string) { out = append(out, s) }})
	return m, ft, &out
}

func TestManagerLifecycle(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := filepath.Join(t.TempDir(), "pack.mpackage")
	if err := os.WriteFile(src, makeZip(t, map[string]string{"config.lua": "mpackage='pack'", "pack.xml": sampleXML}), 0o644); err != nil {
		t.Fatal(err)
	}
	var msg string
	var gotErr error
	m.Install(Request{World: "W", Arg: src}, func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil || !strings.Contains(msg, "Installed the Mudlet package pack") {
		t.Fatalf("install: %q %v", msg, gotErr)
	}
	r, ok := m.Get("W", "pack")
	if !ok || r.Origin != OriginFile || !r.Enabled || r.SHA256 == "" || ft.loaded["pack"] != 1 {
		t.Fatalf("record: %+v %v", r, ft.loaded)
	}
	if _, err := os.Stat(filepath.Join(r.Path, "pack.xml")); err != nil {
		t.Errorf("not unpacked: %v", err)
	}
	if st, err := os.Stat(m.DataDir("W", "pack")); err != nil || !st.IsDir() {
		t.Errorf("no data folder: %v", err)
	}
	// a second install of the same name is refused
	m.Install(Request{World: "W", Arg: src}, func(s string, err error) { gotErr = err })
	if gotErr == nil {
		t.Error("duplicate install accepted")
	}
	if _, err := m.Disable("W", "pack"); err != nil || ft.loaded["pack"] != 0 {
		t.Errorf("disable: %v %v", err, ft.loaded)
	}
	if _, err := m.Enable("W", "pack"); err != nil || ft.loaded["pack"] != 1 {
		t.Errorf("enable: %v %v", err, ft.loaded)
	}
	if _, err := m.Reload("W", "pack"); err != nil || ft.loaded["pack"] != 1 {
		t.Errorf("reload: %v %v", err, ft.loaded)
	}
	// the list survives a restart
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	if len(m2.List("W")) != 1 {
		t.Errorf("persisted: %v", m2.List("W"))
	}
	m.Uninstall("W", "pack", func(s string, err error) { msg, gotErr = s, err })
	if gotErr != nil || !strings.Contains(msg, "Nothing it made is left") {
		t.Errorf("uninstall: %q %v", msg, gotErr)
	}
	if _, err := os.Stat(m.DataDir("W", "pack")); !os.IsNotExist(err) {
		t.Errorf("folder left: %v", err)
	}
	if strings.Join(ft.events, ",") != "install pack,uninstall pack" {
		t.Errorf("events: %v", ft.events)
	}
}

func TestDeclineAndText(t *testing.T) {
	m, ft, out := newTestManager(t, nil) // the text prompt of Commands
	src := filepath.Join(t.TempDir(), "x.xml")
	_ = os.WriteFile(src, []byte(sampleXML), 0o644)
	c := m.Commands()
	c.Package("W", "install "+src)
	joined := strings.Join(*out, "\n")
	if !strings.Contains(joined, "not signed") || !strings.Contains(joined, "/package yes") || !strings.Contains(joined, src) {
		t.Fatalf("prompt: %s", joined)
	}
	c.Package("W", "no")
	if len(m.List("W")) != 0 || len(ft.loaded) != 0 {
		t.Error("declined install went ahead")
	}
	c.Package("W", "install "+src)
	c.Package("W", "yes")
	if len(m.List("W")) != 1 || ft.loaded["x"] != 1 {
		t.Errorf("accepted install: %v %v", m.List("W"), ft.loaded)
	}
	*out = nil
	c.Package("W", "list")
	if !strings.Contains(strings.Join(*out, "\n"), "x ") {
		t.Errorf("list: %v", *out)
	}
}

func TestLinkAndAccess(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	dir := filepath.Join(t.TempDir(), "mine")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "mine.xml"), []byte(sampleXML), 0o644)
	var gotErr error
	m.Link("W", dir, func(_ string, err error) { gotErr = err })
	if gotErr != nil || ft.loaded["mine"] != 1 {
		t.Fatalf("link: %v %v", gotErr, ft.loaded)
	}
	if err := m.Access("W", "mine", "/profile/other.txt", true); err == nil {
		t.Error("write outside its folder allowed")
	}
	if _, err := m.Grant("W", "mine", "fs:write:/profile/shared"); err != nil {
		t.Fatal(err)
	}
	if err := m.Access("W", "mine", "/profile/shared/a.txt", false); err != nil {
		t.Errorf("granted read refused: %v", err)
	}
	m.Uninstall("W", "mine", func(_ string, err error) { gotErr = err })
	if _, err := os.Stat(filepath.Join(dir, "mine.xml")); err != nil || gotErr != nil {
		t.Errorf("a linked package's folder must stay: %v %v", err, gotErr)
	}
}

// A world whose runtime starts on first use (as the clients' Target does: a new Lua state attaches
// the world's packages): linking or enabling a package there runs it once, as installed.
func TestLinkAndEnableStartTheRuntimeOnce(t *testing.T) {
	var m *Manager
	var ft *fakeTarget
	m = NewManager(Options{DataDir: t.TempDir(), Asker: answer(true), Target: func(w string) Target {
		if ft == nil {
			ft = &fakeTarget{loaded: map[string]int{}}
			m.Attach(w, ft)
		}
		return ft
	}})
	dir := filepath.Join(t.TempDir(), "mine")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "mine.xml"), []byte(sampleXML), 0o644)
	var gotErr error
	m.Link("W", dir, func(_ string, err error) { gotErr = err })
	if gotErr != nil || ft.loaded["mine"] != 1 || strings.Join(ft.events, ",") != "install mine" {
		t.Fatalf("link: %v loaded %v events %v", gotErr, ft.loaded, ft.events)
	}
	if _, err := m.Disable("W", "mine"); err != nil {
		t.Fatal(err)
	}
	ft = nil // the runtime stopped
	m.Detach("W")
	if _, err := m.Enable("W", "mine"); err != nil {
		t.Fatal(err)
	}
	if ft.loaded["mine"] != 1 {
		t.Errorf("enable: loaded %v", ft.loaded)
	}
}

func TestRepoAndOffer(t *testing.T) {
	pkgZip := makeZip(t, map[string]string{"config.lua": "mpackage='echo'\nversion='1'", "echo.xml": sampleXML})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			_, _ = w.Write([]byte(`{"name":"mpkg","updated":"x","packages":[{"mpackage":"echo","title":"Echo","version":"1","filename":"echo.mpackage","author":"m","description":"test triggers"}]}`))
		case "/files/echo.mpackage", "/gui/echo.mpackage":
			_, _ = w.Write(pkgZip)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	ft := &fakeTarget{loaded: map[string]int{}}
	var out []string
	pol := perm.PushNever
	m := NewManager(Options{DataDir: dir, Target: func(string) Target { return ft }, Asker: answer(true),
		Fetch:        func() *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) },
		RepoIndexURL: srv.URL + "/index.json", RepoFileURL: srv.URL + "/files/",
		PushPolicy: func(string) perm.PushPolicy { return pol }, Output: func(_, s string) { out = append(out, s) }})
	m.RepoIndex("W", false, func(ix *RepoIndex, err error) {
		if err != nil || len(ix.Search("trigger")) != 1 {
			t.Fatalf("index: %v", err)
		}
	})
	if _, err := os.Stat(filepath.Join(dir, "packages", "w", "mpkg.packages.json")); err != nil {
		t.Errorf("index not cached per world: %v", err)
	}
	m.Commands().MudletRepo("W", "install echo")
	if r, ok := m.Get("W", "echo"); !ok || r.Origin != OriginRepo || ft.loaded["echo"] != 1 {
		t.Fatalf("repo install: %+v %v %v", r, ft.loaded, out)
	}
	// a game's offer under Never: one notice, nothing installed
	m.Offer("W2", GameOffer{Version: "3", URL: srv.URL + "/gui/echo.mpackage"})
	m.Offer("W2", GameOffer{Version: "3", URL: srv.URL + "/gui/echo.mpackage"})
	n := 0
	for _, s := range out {
		if strings.Contains(s, "offers a Mudlet interface") {
			n++
		}
	}
	if n != 1 || len(m.List("W2")) != 0 {
		t.Errorf("never: %d notices, %v", n, m.List("W2"))
	}
	pol = perm.PushAutomatic
	m.Offer("W2", GameOffer{Version: "3", URL: srv.URL + "/gui/echo.mpackage"})
	if r, ok := m.Get("W2", "echo"); !ok || r.Origin != OriginGame || r.Version != "1" {
		t.Errorf("automatic: %+v", r)
	}
}
