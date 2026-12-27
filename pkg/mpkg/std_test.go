// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

type asked struct {
	list []Consent
	yes  bool
}

func (a *asked) Confirm(c Consent, f func(bool)) { a.list = append(a.list, c); f(a.yes) }

func (a *asked) last() string {
	c := a.list[len(a.list)-1]
	return c.Title + "\n" + c.Warn + "\n" + strings.Join(c.Lines, "\n")
}

func worldPkg(id, version, extra string) (string, map[string]string) {
	return `{"format":1,"id":"` + id + `","kind":"world","version":"` + version + `","title":"Vitals","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"permissions":[{"name":"lines","reason":"read your health"},{"name":"notify","reason":"warn you"}],
		"settings":[{"key":"low","type":"int","default":20},{"key":"token","type":"string","secret":true}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]` + extra + `}`,
		map[string]string{"main.lua": "v = '" + version + "'"}
}

// stdSetup is a manager whose data folder names a certified test repository.
func stdSetup(t *testing.T) (*Manager, *fakeTarget, *asked, *stdtest.Repo) {
	t.Helper()
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	data := t.TempDir()
	cfg, err := json.Marshal(map[string]any{"location": repo.Dir, "roots": []string{repo.RootFile}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, pkg.RepositoryFile), cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &asked{yes: true}
	ft := &fakeTarget{loaded: map[string]int{}}
	m := NewManager(Options{DataDir: data, Target: func(string) Target { return ft }, Global: func() Target { return ft }, Asker: a})
	return m, ft, a, repo
}

func ok(t *testing.T) (Done, *string) {
	t.Helper()
	msg := new(string)
	return func(s string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s %v", s, err)
		}
		*msg = s
	}, msg
}

func TestStdInstallUpdateRollbackUninstall(t *testing.T) {
	m, ft, a, repo := stdSetup(t)
	const id = "c/waypointmu/vitals"
	repo.Add(worldPkg(id, "1.0.0", ""))

	// nothing of the standard installed: nothing is made on disk
	if len(m.List("W")) != 0 || len(m.LibraryItems()) != 0 {
		t.Fatal("not empty")
	}
	if _, err := os.Stat(pkg.StdDir(m.o.DataDir)); !os.IsNotExist(err) {
		t.Fatal("the folder was made by listing")
	}

	a.yes = false
	var refused error
	m.Install(Request{World: "W", Arg: id}, func(_ string, err error) { refused = err })
	if refused == nil || len(m.List("W")) != 0 || ft.loaded[id] != 0 {
		t.Fatalf("declined: %v %v", refused, m.List("W"))
	}
	a.yes = true
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	if ft.loaded[id] != 1 || !strings.Contains(*msg, "active in W") {
		t.Fatalf("installed: %q %v", *msg, ft.loaded)
	}
	for _, want := range []string{"1.0.0", "read your health", "system notifications", "allowed by installing"} {
		if !strings.Contains(a.last(), want) {
			t.Errorf("the question lacks %q:\n%s", want, a.last())
		}
	}
	r, found := m.Get("W", id)
	if !found || !r.Enabled || r.Kind != KindStd || r.Version != "1.0.0" || r.Origin != OriginStdRepo {
		t.Fatalf("record: %+v %v", r, found)
	}
	if st, why := m.ActivationState("W", id); st != ActRunning {
		t.Fatalf("state: %s %s", st, why)
	}
	items := m.LibraryItems()
	if len(items) != 1 || items[0].ID != id || items[0].State != LibActive || len(items[0].ActiveIn) != 1 {
		t.Fatalf("library: %+v", items)
	}

	// permissions: declared and allowed at install, declared and asked, not declared
	p := m.Principal("W", OwnerOf(id))
	pm := perm.NewManager(perm.Options{Records: m, Asker: always{}})
	if d := pm.Check(p, perm.SessionLines); d != perm.Allow {
		t.Errorf("lines: %v", d)
	}
	// a quiet read also sends: "lines" alone does not give it
	if d := pm.Check(p, perm.SessionCapture); d != perm.Deny {
		t.Errorf("capture with lines only: %v", d)
	}
	if d := pm.Check(p, perm.SessionSend); d != perm.Deny {
		t.Errorf("send was not declared: %v", d)
	}
	if d := pm.Check(p, perm.Notify); d != perm.Ask {
		t.Errorf("notify: %v", d)
	}
	pm.Request(p, perm.Notify, "", func(bool) {})
	if g, _ := m.GrantsOf("W", id); strings.Join(g, ",") != "session:lines,notify" && strings.Join(g, ",") != "notify,session:lines" {
		t.Errorf("grants: %v", g)
	}
	// kept with the package: another permission manager (a new run) sees it
	if d := perm.NewManager(perm.Options{Records: m}).Check(p, perm.Notify); d != perm.Allow {
		t.Errorf("notify after a restart: %v", d)
	}
	if _, err := m.Revoke("W", id, "notify"); err != nil {
		t.Fatal(err)
	}
	if d := pm.Check(p, perm.Notify); d != perm.Ask {
		t.Errorf("notify after revoke: %v", d)
	}

	// settings, with the secret masked
	if v, err := m.SetSettingText("W", id, "low", "35"); err != nil || v != int64(35) {
		t.Fatalf("set: %v %v", v, err)
	}
	if _, err := m.SetSettingText("W", id, "token", "hunter2"); err != nil {
		t.Fatal(err)
	}
	view, err := m.Settings("W", id)
	if err != nil || len(view.Fields) != 2 || view.Fields[0].Value != int64(35) || !view.Fields[0].IsSet {
		t.Fatalf("view: %v %+v", err, view)
	}
	if view.Fields[1].Value != nil || !view.Fields[1].IsSet {
		t.Errorf("the secret is shown: %+v", view.Fields[1])
	}
	if ps, found := m.PackageSettings("W", OwnerOf(id)); !found {
		t.Error("no settings for the package itself")
	} else if v, err := ps.Get("token"); err != nil || v != "hunter2" {
		t.Errorf("the package's own secret: %v %v", v, err)
	}

	// update, then rollback, which keeps the choices and pins
	repo.Add(worldPkg(id, "1.1.0", ""))
	done, msg = ok(t)
	m.Update("W", id, done)
	if r, _ := m.Get("W", id); r.Version != "1.1.0" || ft.loaded[id] != 1 {
		t.Fatalf("update: %q %+v %v", *msg, r, ft.loaded)
	}
	if e, _ := m.Entry(id); len(e.Versions) != 2 {
		t.Fatalf("the previous version is not kept: %+v", e.Versions)
	}
	if _, err := m.Rollback("W", id); err != nil {
		t.Fatal(err)
	}
	if r, _ := m.Get("W", id); r.Version != "1.0.0" || !r.Enabled || ft.loaded[id] != 1 {
		t.Fatalf("rollback: %+v", r)
	}
	if e, _ := m.Entry(id); e.Pinned != "1.0.0" {
		t.Fatalf("not pinned: %q", e.Pinned)
	}
	done, msg = ok(t)
	m.Update("W", id, done)
	if !strings.Contains(*msg, "pinned") {
		t.Fatalf("a pinned package updated: %q", *msg)
	}
	if _, err := m.Pin(id, ""); err != nil {
		t.Fatal(err)
	}

	// off, on, suspend, resume
	if _, err := m.Disable("W", id); err != nil || ft.loaded[id] != 0 {
		t.Fatal(err, ft.loaded)
	}
	if st, _ := m.ActivationState("W", id); st != ActInactive {
		t.Fatal(st)
	}
	if _, err := m.Enable("W", id); err != nil || ft.loaded[id] != 1 {
		t.Fatal(err, ft.loaded)
	}
	if _, err := m.Suspend(id, "user"); err != nil || ft.loaded[id] != 0 {
		t.Fatal(err, ft.loaded)
	}
	m.Attach("W", ft)
	if ft.loaded[id] != 0 {
		t.Fatal("a suspended package ran")
	}
	if _, err := m.Resume(id); err != nil {
		t.Fatal(err)
	}
	// a new runtime starts it again
	ft.loaded = map[string]int{}
	m.Attach("W", ft)
	if ft.loaded[id] != 1 {
		t.Fatal("not started on attach", ft.loaded)
	}

	// auto-add, and "here" keeps the copy another world uses
	if err := m.SetAutoAdd(id, &AutoAddRule{All: true}); err != nil {
		t.Fatal(err)
	}
	m.Attach("V", ft)
	if r, found := m.Get("V", id); !found || r.Origin != "rule" {
		t.Fatalf("rule: %+v %v", r, found)
	}
	done, msg = ok(t)
	m.RemoveFromWorld("V", id, done)
	m.Attach("V", ft)
	if _, found := m.Get("V", id); found || !strings.Contains(*msg, "stays") {
		t.Fatalf("removed from V: %q", *msg)
	}
	if err := m.SetAutoAdd(id, nil); err != nil {
		t.Fatal(err)
	}
	done, msg = ok(t)
	m.UninstallEverywhere(id, false, done)
	if len(m.LibraryItems()) != 0 || len(m.List("W")) != 0 {
		t.Fatalf("uninstalled: %q %+v", *msg, m.LibraryItems())
	}
}

type always struct{}

func (always) Ask(_ perm.Question, f func(perm.Answer)) { f(perm.AllowAlways) }

// A package file by an unknown author asks to trust it; the waypointmu/ names are refused
// unless the configured root vouches for them, from a file or from a repository the player added.
func TestStdFilesAndReservedNames(t *testing.T) {
	m, ft, a, _ := stdSetup(t)
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	man, files := worldPkg("dev/someone/vitals", "1.0.0", "")
	p := stdtest.File(t, author, "vitals.mudcpk", man, files)
	done, msg := ok(t)
	m.Install(Request{World: "W", Arg: p}, done)
	if ft.loaded["dev/someone/vitals"] != 1 || !strings.Contains(a.last(), "trusts its author") {
		t.Fatalf("%q %v\n%s", *msg, ft.loaded, a.last())
	}
	if r, _ := m.Get("W", "dev/someone/vitals"); r.Origin != OriginFile || r.Source != p {
		t.Fatalf("record: %+v", r)
	}

	man, files = worldPkg("c/waypointmu/impostor", "1.0.0", "")
	p = stdtest.File(t, author, "impostor.mudcpk", man, files)
	var got error
	n := len(a.list)
	m.Install(Request{World: "W", Arg: p}, func(_ string, err error) { got = err })
	if got == nil || !strings.Contains(got.Error(), "reserved") && !strings.Contains(got.Error(), "waypointmu") {
		t.Fatalf("a waypointmu/ file by a stranger: %v", got)
	}
	if len(a.list) != n || ft.loaded["c/waypointmu/impostor"] != 0 {
		t.Fatal("it was offered")
	}

	// the retired formats are refused by name
	for _, f := range []string{"old.wpk", "old.gnpk"} {
		m.Install(Request{World: "W", Arg: f}, func(_ string, err error) { got = err })
		if got == nil || !strings.Contains(got.Error(), "retired") {
			t.Errorf("%s: %v", f, got)
		}
	}
}

// oldScript is a package installed from a .wpk by an earlier client, with a setting and a pin.
func oldScript(t *testing.T, m *Manager, name string) {
	t.Helper()
	specs, err := pkg.ParseSettings(json.RawMessage(`[{"key":"low","type":"int","default":20}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.lib.Add(NewCopy{ID: name, Kind: KindWPK, Scope: ScopeWorld, Scopes: []string{ScopeWorld}, Trust: TrustUser,
		Version: LibVersion{Version: "0.9.0", SHA256: "ab", Lang: "lua", Entry: "init.lua", Origin: OriginRegistry, Settings: specs},
		Fill: func(d string) error {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, "init.lua"), []byte("x = 1"), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}
	m.Activate("W", name, ActivateOptions{}, func(string, error) {})
	if _, err := m.SetSetting("W", name, "low", 42); err != nil {
		t.Fatal(err)
	}
}

func TestStdReplacesRetiredPackage(t *testing.T) {
	m, ft, a, repo := stdSetup(t)
	oldScript(t, m, "vitals")
	if st, why := m.ActivationState("W", "vitals"); st != ActWaiting || !strings.Contains(why, "retired") || ft.loaded["vitals"] != 0 {
		t.Fatalf("the old one: %s %q %v", st, why, ft.loaded)
	}
	lib, _ := os.ReadFile(m.lib.Path())
	repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	if rep, err := m.MigrationPreview(); err != nil || !rep.DryRun || len(rep.Packages) == 0 {
		t.Fatalf("preview: %v %+v", err, rep)
	}
	if now, _ := os.ReadFile(m.lib.Path()); string(now) != string(lib) {
		t.Fatal("the preview changed the earlier library")
	}
	done, msg := ok(t)
	m.Update("W", "vitals", done)
	if !strings.Contains(a.last(), "retired-format") {
		t.Errorf("the question:\n%s", a.last())
	}
	r, found := m.Get("W", "c/waypointmu/vitals")
	if !found || !r.Enabled || ft.loaded["c/waypointmu/vitals"] != 1 {
		t.Fatalf("replacement: %q %+v %v %v", *msg, r, found, ft.loaded)
	}
	if v, _, err := m.Setting("W", "c/waypointmu/vitals", "low"); err != nil || v != int64(42) {
		t.Fatalf("the setting did not carry over: %v %v", v, err)
	}
	// the old one is no longer listed, and its files are still there
	if _, found := m.Get("W", "vitals"); found && len(m.List("W")) != 1 {
		t.Fatalf("listed twice: %+v", m.List("W"))
	}
	if e, _ := m.lib.Entry("vitals"); e.ReplacedBy != "c/waypointmu/vitals" {
		t.Fatalf("not marked: %+v", e)
	}
	if e, _ := m.lib.Entry("vitals"); len(e.Versions) == 0 {
		t.Fatal("the old files were removed")
	}
}

// A repository the player added can never supply a replacement, or any waypointmu/ package,
// whatever it names, even one the player trusts to run code.
func TestStdReplacementOnlyFromTheCertifiedRepository(t *testing.T) {
	for _, roots := range []string{"the configured test root", "no trusted root"} {
		t.Run(roots, func(t *testing.T) {
			m, ft, a, repo := stdSetup(t)
			oldScript(t, m, "vitals")
			// the configured repository works but does not offer the replacement
			repo.Add(worldPkg("c/waypointmu/other", "1.0.0", ""))
			g, err := m.Std()
			if err != nil {
				t.Fatal(err)
			}
			dir, fp := stdtest.Uncertified(t, first(worldPkg("c/waypointmu/vitals", "9.0.0", "")), second(worldPkg("c/waypointmu/vitals", "9.0.0", "")))
			if roots == "no trusted root" {
				if err := os.Remove(filepath.Join(m.o.DataDir, pkg.RepositoryFile)); err != nil {
					t.Fatal(err)
				}
				old := pkg.DefaultRoots
				pkg.DefaultRoots = nil
				t.Cleanup(func() { pkg.DefaultRoots = old })
				m2 := NewManager(m.o)
				m = m2
				if g, err = m.Std(); err != nil {
					t.Fatal(err)
				}
			}
			_, err = g.AddSource(t.Context(), gmcpkg.SourceConfig{Name: "stranger", Location: dir, Fingerprint: fp, TrustCode: true})
			t.Logf("adding the stranger's repository: %v", err)
			var got error
			n := len(a.list)
			m.Update("W", "vitals", func(_ string, err error) { got = err })
			if got == nil || len(a.list) != n || ft.loaded["c/waypointmu/vitals"] != 0 {
				t.Fatalf("replaced from an untrusted source: %v", got)
			}
			t.Logf("replacement refused: %v", got)
			got = nil
			m.Install(Request{World: "W", Arg: "c/waypointmu/vitals"}, func(_ string, err error) { got = err })
			if got == nil || len(a.list) != n || ft.loaded["c/waypointmu/vitals"] != 0 {
				t.Fatalf("installed a reserved name from an untrusted source: %v", got)
			}
			t.Logf("install refused: %v", got)
			if v, _, err := m.Setting("W", "vitals", "low"); err != nil || v != int64(42) {
				t.Fatalf("the old settings: %v %v", v, err)
			}
		})
	}
}

func first(a string, _ map[string]string) string             { return a }
func second(_ string, b map[string]string) map[string]string { return b }

// The manager's Runner.Stop with no world stops a package everywhere, and is harmless.
func TestStdStopEverywhere(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: "c/waypointmu/vitals"}, done)
	if err := m.Stop("", "c/waypointmu/vitals"); err != nil || ft.loaded["c/waypointmu/vitals"] != 0 || len(m.Running("W")) != 0 {
		t.Fatal(err, ft.loaded)
	}
	if err := m.Stop("", "c/waypointmu/vitals"); err != nil {
		t.Fatal(err)
	}
}

// Code that loses its right to run is stopped at once.
func TestStdStopsWhatLosesItsRights(t *testing.T) {
	m, ft, a, repo := stdSetup(t)
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	man, files := worldPkg("dev/someone/vitals", "1.0.0", "")
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: stdtest.File(t, author, "v.mudcpk", man, files)}, done)
	repo.Add(worldPkg("c/waypointmu/other", "1.0.0", ""))
	if ft.loaded["dev/someone/vitals"] != 1 {
		t.Fatal(ft.loaded)
	}
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ForgetFileTrust("dev/someone/vitals"); err != nil {
		t.Fatal(err)
	}
	m.stdChanged()
	m.stdRecheck()
	if st, why := m.ActivationState("W", "dev/someone/vitals"); ft.loaded["dev/someone/vitals"] != 0 || st != ActFailed || !strings.Contains(why, "stopped") {
		t.Fatal(ft.loaded, st, why)
	}
	_ = a
}

func TestStdPackageCommands(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	var out []string
	m.o.Output = func(_, s string) { out = append(out, s) }
	repo.Add(worldPkg("c/waypointmu/vitals", "1.0.0", ""))
	c := m.Commands()
	say := func(args string) string {
		out = nil
		c.Package("W", args)
		return strings.Join(out, "\n")
	}
	check := func(args string, want ...string) {
		t.Helper()
		got := say(args)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("/package %s lacks %q:\n%s", args, w, got)
			}
		}
	}
	check("install c/waypointmu/vitals", "Installed c/waypointmu/vitals 1.0.0")
	check("search vitals", "c/waypointmu/vitals")
	check("source", "waypointmu")
	check("list", "c/waypointmu/vitals", "mudcpk", "running")
	check("-l", "c/waypointmu/vitals")
	check("info c/waypointmu/vitals", "1.0.0", "session:lines")
	check("settings c/waypointmu/vitals low 30", "30")
	check("settings c/waypointmu/vitals", "low", "30")
	check("grants c/waypointmu/vitals", "session:lines")
	check("revoke c/waypointmu/vitals lines", "no longer has")
	check("pin c/waypointmu/vitals", "pinned to 1.0.0")
	check("pin c/waypointmu/vitals off", "no longer pinned")
	check("-d c/waypointmu/vitals", "switched off")
	check("-e c/waypointmu/vitals", "running")
	check("reload c/waypointmu/vitals", "reloaded")
	check("order c/waypointmu/vitals first")
	check("scope c/waypointmu/vitals", "world scope")
	check("update c/waypointmu/vitals", "newest")
	check("rollback c/waypointmu/vitals", "no previous version")
	check("migrate", "nothing is changed")
	check("uninstall c/waypointmu/vitals", "Uninstalled")
	if len(m.LibraryItems()) != 0 || ft.loaded["c/waypointmu/vitals"] != 0 {
		t.Error("left behind")
	}
}

// An updated Mudlet package keeps the version before, so rollback works; uninstalling it
// removes both.
func TestMudletRollbackAfterUpdate(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := writePack(t, "gui", "1")
	install(t, m, "W", src)
	for _, v := range []string{"2", "3"} {
		b, err := os.ReadFile(writePack(t, "gui", v))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src, b, 0o644); err != nil {
			t.Fatal(err)
		}
		done, _ := ok(t)
		m.Update("W", "gui", done)
	}
	e, _ := m.Library().Entry("gui")
	if len(e.Versions) != 2 {
		t.Fatalf("kept: %d", len(e.Versions))
	}
	if _, err := m.Rollback("W", "gui"); err != nil {
		t.Fatal(err)
	}
	if r, _ := m.Get("W", "gui"); r.Version != "2" || ft.loaded["gui"] == 0 {
		t.Fatalf("rolled back to %q %v", r.Version, ft.loaded)
	}
	done, _ := ok(t)
	m.Uninstall("W", "gui", done)
	if e, found := m.Library().Entry("gui"); found && len(e.Versions) != 0 {
		t.Fatalf("left behind: %d", len(e.Versions))
	}
}

// cairn for Lua also names Mudlet, which has no sandbox. Here it runs in the sandbox of each
// package that requires it, so installing one must not say it has full access. A package that
// says that of this engine is still told of.
func TestStdLibraryAlsoForAnUnsandboxedClientIsNotWarned(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	repo.Add(`{"format":1,"id":"c/waypointmu/cairn-lua","kind":"library","version":"1.0.0","title":"cairn",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"},{"platform":"mudlet","versions":">=5.0","sandbox":"none"}],
		"provides":[{"id":"cairn","lang":"lua","version":"1.0.0","module":"cairn/init.lua"}]}`, map[string]string{"cairn/init.lua": "return {}"})
	repo.Add(`{"format":1,"id":"c/waypointmu/user","kind":"world","version":"1.0.0","title":"User","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1,"libraries":[{"id":"cairn","version":"^1.0"}]}]}`,
		map[string]string{"main.lua": "require('cairn')"})
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: "c/waypointmu/user"}, done)
	if q := a.last(); !strings.Contains(q, "Also installs c/waypointmu/cairn-lua") || strings.Contains(q, "FULL access") {
		t.Fatalf("question:\n%s", q)
	}

	repo.Add(`{"format":1,"id":"c/waypointmu/loose","kind":"world","version":"1.0.0","title":"Loose","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"none"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`, map[string]string{"main.lua": ""})
	done, _ = ok(t)
	m.Install(Request{World: "W", Arg: "c/waypointmu/loose"}, done)
	if q := a.last(); !strings.Contains(q, "FULL access") {
		t.Fatalf("question:\n%s", q)
	}
}

type pendingAsk struct {
	q  []perm.Question
	do []func(perm.Answer)
}

func (p *pendingAsk) Ask(q perm.Question, f func(perm.Answer)) {
	p.q, p.do = append(p.q, q), append(p.do, f)
}

// "input" is asked through the client's permission prompt when first used: once at a time, never
// for what was not declared, and nothing is given without a yes.
func TestStdInputAsksTheClient(t *testing.T) {
	m, _, a, repo := stdSetup(t)
	ask := &pendingAsk{}
	pm := perm.NewManager(perm.Options{Records: m, Asker: ask})
	m.o.Perms = func() *perm.Manager { return pm }
	const id = "c/waypointmu/ear"
	man, files := worldPkg(id, "1.0.0", "")
	man = strings.Replace(man, `{"name":"notify","reason":"warn you"}`, `{"name":"input","reason":"expand your aliases"}`, 1)
	repo.Add(man, files)
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	for _, want := range []string{"read the text the game sends (allowed by installing)", "read and change what you type", "asked when it is first used"} {
		if !strings.Contains(a.last(), want) {
			t.Errorf("the question lacks %q:\n%s", want, a.last())
		}
	}
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	r, _ := m.stdGet("W", id)
	h, err := m.stdHost(g, "W", r)
	if err != nil {
		t.Fatal(err)
	}
	if h.Allowed("input") || len(ask.q) != 0 {
		t.Fatalf("before use: %v", ask.q)
	}
	if !h.Ask("input") || !h.Ask("input") || len(ask.q) != 1 || h.Allowed("input") {
		t.Fatalf("asking: %d %v", len(ask.q), h.Allowed("input"))
	}
	if q := ask.q[0]; q.Cap != perm.PlayerInput || q.Why != "expand your aliases" || q.Principal.ID != id {
		t.Fatalf("question: %+v", q)
	}
	ask.do[0](perm.AllowOnce)
	if !h.Allowed("input") {
		t.Fatal("a yes for this session was not kept")
	}
	if h.Ask("ui:commands") || h.Ask("send") || len(ask.q) != 1 {
		t.Fatal("asked about something not declared")
	}

	// a new run: a no keeps it refused, a yes-always is remembered with the package
	pm = perm.NewManager(perm.Options{Records: m, Asker: ask})
	h.Ask("input")
	ask.do[1](perm.DenyAnswer)
	if h.Allowed("input") || h.Ask("input") || len(ask.q) != 2 {
		t.Fatal("after a no")
	}
	pm = perm.NewManager(perm.Options{Records: m, Asker: ask})
	h.Ask("input")
	ask.do[2](perm.AllowAlways)
	if yes, _ := g.Allowed("W", id, "input"); !yes {
		t.Fatal("not remembered")
	}
}

// A package the runtime switched off after hard breaches says so in its state, stays off across a
// restart of the client, and only an explicit enable runs it again (and clears the mark).
func TestStdBreachedStaysOffUntilEnabled(t *testing.T) {
	m, ft, _, repo := stdSetup(t)
	const id = "c/waypointmu/vitals"
	repo.Add(worldPkg(id, "1.0.0", ""))
	done, _ := ok(t)
	m.Install(Request{World: "W", Arg: id}, done)
	if st, _ := m.ActivationState("W", id); st != ActRunning || ft.loaded[id] != 1 {
		t.Fatalf("not running: %s %v", st, ft.loaded)
	}
	if err := m.MarkBreached("W", id); err != nil {
		t.Fatal(err)
	}
	st, why := m.ActivationState("W", id)
	if st != ActBreached || !strings.Contains(why, "breaches") || ft.loaded[id] != 0 {
		t.Fatalf("after the breaches: %q %q %v", st, why, ft.loaded)
	}

	// a new run of the client: the same data folder, nothing starts it
	ft2 := &fakeTarget{loaded: map[string]int{}}
	m2 := NewManager(Options{DataDir: m.o.DataDir, Target: func(string) Target { return ft2 }, Global: func() Target { return ft2 }, Asker: &asked{yes: true}})
	m2.Attach("W", ft2)
	if st, _ := m2.ActivationState("W", id); st != ActBreached || ft2.loaded[id] != 0 {
		t.Fatalf("after a restart: %q %v", st, ft2.loaded)
	}

	// an explicit enable revives it
	msg, err := m2.ReEnable("W", id)
	if err != nil || !strings.Contains(msg, "running") {
		t.Fatalf("enable: %q %v", msg, err)
	}
	if st, _ := m2.ActivationState("W", id); st != ActRunning || ft2.loaded[id] != 1 {
		t.Fatalf("after enable: %q %v", st, ft2.loaded)
	}
}
