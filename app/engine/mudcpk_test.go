// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// A .mudcpk dropped on the window opens the install question, and the Package Manager, the
// World manager, their version buttons, the settings page and the permission table work on it.
func TestDroppedMudcpkThroughTheScreens(t *testing.T) {
	e, r, _ := newPrefsEngine(t)
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	var world string
	_ = e.Do(func() { world = e.order[0].id() })
	pack := func(id, lang, version, src string) (name, b64 string) {
		p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"`+id+`","kind":"world","version":"`+version+`","title":"Vitals","scope":"world",
			"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
			"permissions":[{"name":"lines","reason":"read your health"}],
			"settings":[{"key":"low","type":"int","default":20}],
			"entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`, map[string]string{"main." + lang: src})
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return "vitals.mudcpk", base64.StdEncoding.EncodeToString(b)
	}
	// answer the consent dialog as the window does, and return what it showed
	install := func(run func() (string, error)) PkgConsent {
		t.Helper()
		done := make(chan error, 1)
		go func() {
			_, err := run()
			done <- err
		}()
		var q PkgConsent
		eventually(t, r, "the install question", func() bool {
			l := e.PendingPackageConsents()
			if len(l) > 0 {
				q = l[0]
			}
			return len(l) > 0
		})
		if err := e.AnswerPackageConsent(q.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		return q
	}
	name, data := pack("dev/me/vitals", "lua", "1.0.0", `function start() wpmu.echo("vitals one is here") end`)
	q := install(func() (string, error) { return e.PackageInstallData(world, name, data) })
	if q.Kind != mpkg.KindStd || !strings.Contains(q.Title, "dev/me/vitals") || !strings.Contains(strings.Join(q.Lines, "\n"), "read your health") {
		t.Fatalf("question: %+v", q)
	}
	eventually(t, r, "the package's line", func() bool { return r.has("vitals one is here") })

	find := func() LibItem {
		t.Helper()
		for _, it := range e.Library([]string{world}) {
			if it.ID == "dev/me/vitals" {
				return it
			}
		}
		t.Fatalf("not in the library: %+v", e.Library([]string{world}))
		return LibItem{}
	}
	it := find()
	if it.Kind != mpkg.KindStd || it.Title != "Vitals" || it.Version != "1.0.0" || it.StateText != "Running" || it.Where != world || !it.CanWorld {
		t.Fatalf("library item: %+v", it)
	}
	if rows := e.WorldPackages(world).Packages; len(rows) != 1 || rows[0].ID != "dev/me/vitals" || rows[0].State != mpkg.ActRunning {
		t.Fatalf("world section: %+v", rows)
	}
	if l := e.PackageList(world); len(l) != 1 || !l[0].Enabled {
		t.Fatalf("list: %+v", l)
	}

	// settings
	if v, err := e.SetPackageSetting(world, "dev/me/vitals", "low", "33"); err != nil || len(v.Fields) != 1 || v.Fields[0].Value != int64(33) {
		t.Fatalf("settings: %v %+v", err, v)
	}
	// data section
	if d, err := e.PackageData(world, "dev/me/vitals"); err != nil || d.Dir == "" {
		t.Fatalf("data: %v %+v", err, d)
	}
	if _, err := e.ResetPackageData(world, "dev/me/vitals"); err != nil {
		t.Fatal(err)
	}
	// the permission granted at install shows in the table and can be revoked
	grants := e.Grants()
	if len(grants) != 1 || grants[0].Subject != "dev/me/vitals" || grants[0].Cap != string(perm.SessionLines) {
		t.Fatalf("grants: %+v", grants)
	}
	if err := e.RevokeGrant(grants[0]); err != nil || len(e.Grants()) != 0 {
		t.Fatal(err, e.Grants())
	}

	// an update by dropping the newer file, then the buttons: rollback and unpin
	name, data = pack("dev/me/vitals", "lua", "1.1.0", `function start() wpmu.echo("vitals two is here") end`)
	install(func() (string, error) { return e.PackageInstallData(world, name, data) })
	ver := find().Worlds[0].Ver
	if ver == nil || ver.Running != "1.1.0" || ver.RollbackTo != "1.0.0" || ver.RollbackNo != "" || ver.PinNo != "" || ver.UpdateNo != "" {
		t.Fatalf("version controls: %+v", ver)
	}
	if _, err := e.LibraryOp(LibOp{Op: "rollback", ID: "dev/me/vitals", World: world}); err != nil {
		t.Fatal(err)
	}
	if it := find(); it.Version != "1.0.0" || it.Pinned != "1.0.0" {
		t.Fatalf("after rollback: %+v", it)
	}
	if _, err := e.LibraryOp(LibOp{Op: "pin", ID: "dev/me/vitals", World: world, Arg: "off"}); err != nil || find().Pinned != "" {
		t.Fatal(err)
	}
	for _, op := range []string{"deactivate", "activate", "reload", "suspend", "resume"} {
		if _, err := e.LibraryOp(LibOp{Op: op, ID: "dev/me/vitals", World: world}); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	if _, err := e.LibraryOp(LibOp{Op: "autoadd", ID: "dev/me/vitals", Arg: "all"}); err != nil || find().AutoAdd == nil || !find().AutoAdd.All {
		t.Fatal(err)
	}
	if _, err := e.LibraryOp(LibOp{Op: "uninstall", ID: "dev/me/vitals"}); err != nil {
		t.Fatal(err)
	}
	for _, it := range e.Library([]string{world}) {
		if it.ID == "dev/me/vitals" {
			t.Fatalf("still there: %+v", it)
		}
	}

	// a JavaScript package gets its realm
	name, data = pack("dev/me/js", "js", "1.0.0", `export function start() {}`)
	install(func() (string, error) { return e.PackageInstallData(world, name, data) })
	eventually(t, r, "the JavaScript realm", func() bool {
		ok := false
		_ = e.Do(func() {
			rs, err := e.jsRuntimes()
			if err == nil {
				_, ok = rs.World(world).Realm("dev/me/js")
			}
		})
		return ok
	})
}

// A package's first use of "input" is the window's own permission question, in either language;
// nothing is given until it is answered.
func TestStdInputAsksInTheWindow(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		t.Run(lang, func(t *testing.T) {
			e, r, _ := newPrefsEngine(t)
			author, err := gmcpkg.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			var world string
			_ = e.Do(func() { world = e.order[0].id() })
			src := map[string]string{"lua": `function start(api) api.on("input", function() end) api.log("info", "ear started") end`,
				"js": `export function start(api) { api.on("input", () => {}); }`}[lang]
			p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"dev/me/ear","kind":"world","version":"1.0.0","title":"Ear","scope":"world",
				"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
				"permissions":[{"name":"input","reason":"expand your aliases"}],
				"entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`, map[string]string{"main." + lang: src})
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := e.PackageInstallData(world, "ear.mudcpk", base64.StdEncoding.EncodeToString(b))
				done <- err
			}()
			eventually(t, r, "the install question", func() bool { return len(e.PendingPackageConsents()) > 0 })
			if err := e.AnswerPackageConsent(e.PendingPackageConsents()[0].ID, true); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "the permission question", func() bool { return len(e.PendingPermissions()) > 0 })
			q := e.PendingPermissions()
			if len(q) != 1 || q[0].Subject != "dev/me/ear" || q[0].Cap != "input" || q[0].Why != "expand your aliases" || !strings.Contains(q[0].Wording, "read and change what you type") {
				t.Fatalf("question: %+v", q)
			}
			if len(e.Grants()) != 0 {
				t.Fatalf("granted unasked: %+v", e.Grants())
			}
			if err := e.AnswerPermission(q[0].ID, "always"); err != nil {
				t.Fatal(err)
			}
			if g := e.Grants(); len(g) != 1 || g[0].Cap != "input" {
				t.Fatalf("grants: %+v", g)
			}
		})
	}
}
