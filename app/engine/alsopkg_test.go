// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// A package of two languages (gmcpkg.Entry.Also) is one package: what starts, stops and restarts it does so
// with both scripts, and only they share its private events.

import (
	"encoding/base64"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

var alsoScripts = map[string]string{
	"lua": `%start%
wpmu.events.on("probe", function() wpmu.echo("probe lua") wpmu.pkg.raise("ping", "lua") end)
wpmu.pkg.on("ping", function(from) if from ~= "lua" then wpmu.echo("lua heard " .. from) end end)
wpmu.pkg.on("early-js", function() wpmu.echo("lua got early") end)
wpmu.pkg.raise("early-lua")
wpmu.echo("lua up")
%end%`,
	"js": `%start%
wpmu.events.on("probe", () => { wpmu.echo("probe js"); wpmu.pkg.raise("ping", "js"); });
wpmu.pkg.on("ping", (from) => { if (from !== "js") wpmu.echo("js heard " + from); });
wpmu.pkg.on("early-lua", () => wpmu.echo("js got early"));
wpmu.pkg.raise("early-js");
wpmu.echo("js up");
%end%`,
}

func alsoScript(lang string) string {
	around := map[string][2]string{"lua": {"return { start = function()", "end }"}, "js": {"export function start() {", "}"}}[lang]
	return strings.NewReplacer("%start%", around[0], "%end%", around[1]).Replace(alsoScripts[lang])
}

func TestTwoLanguagePackage(t *testing.T) {
	for _, order := range [][2]string{{"lua", "js"}, {"js", "lua"}} {
		entry, also := order[0], order[1]
		t.Run(entry+" then "+also, func(t *testing.T) {
			e, r, _ := newPrefsEngine(t)
			author, err := gmcpkg.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			var world string
			_ = e.Do(func() { world = e.order[0].id() })
			install := func(id, entrySrc, alsoSrc string) error {
				t.Helper()
				p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"`+id+`","kind":"world","version":"1.0.0","title":"Two","scope":"world",
					"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
					"entries":[{"lang":"`+entry+`","file":"a.`+entry+`","priority":1,"requires":["entry-also"],"also":[{"lang":"`+also+`","file":"b.`+also+`"}]}]}`,
					map[string]string{"a." + entry: entrySrc, "b." + also: alsoSrc})
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := e.PackageInstallData(world, "two.mudcpk", base64.StdEncoding.EncodeToString(b))
					done <- err
				}()
				eventually(t, r, "the install question", func() bool { return len(e.PendingPackageConsents()) > 0 })
				if err := e.AnswerPackageConsent(e.PendingPackageConsents()[0].ID, true); err != nil {
					t.Fatal(err)
				}
				return <-done
			}
			// probe returns who answers: the public event reaches both scripts, each then greets the other
			probe := func() string {
				t.Helper()
				time.Sleep(100 * time.Millisecond) // JavaScript loads after the call that starts it
				before := len(strings.Split(r.dump(), "\n"))
				_ = e.Do(func() { e.sc.bus.Raise(world, "probe") })
				time.Sleep(100 * time.Millisecond)
				var got []string
				for _, line := range strings.Split(r.dump(), "\n")[before:] {
					for _, w := range []string{"probe lua", "probe js", "lua heard js", "js heard lua"} {
						if strings.Contains(line, w) {
							got = append(got, w)
						}
					}
				}
				slices.Sort(got)
				return strings.Join(got, ", ")
			}
			const both, none = "js heard lua, lua heard js, probe js, probe lua", ""
			check := func(step, want string) {
				t.Helper()
				if got := probe(); got != want {
					t.Fatalf("%s: %q, want %q\n%s", step, got, want, r.dump())
				}
			}

			if err := install("dev/me/two", alsoScript(entry), alsoScript(also)); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "both scripts", func() bool { return r.has("lua up") && r.has("js up") })
			if d := r.dump(); strings.Index(d, entry+" up") > strings.Index(d, also+" up") {
				t.Errorf("the entry runs first:\n%s", d)
			}
			// what the entry raised before the also script listened reaches it, however late that one loads
			eventually(t, r, "the early events", func() bool { return r.has("lua got early") && r.has("js got early") })
			check("installed", both)
			op := func(name string) {
				t.Helper()
				if _, err := e.LibraryOp(LibOp{Op: name, ID: "dev/me/two", World: world}); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			for _, s := range []struct{ op, want string }{{"deactivate", none}, {"activate", both}, {"reload", both}, {"suspend", none}, {"resume", both}, {"reload", both}} {
				op(s.op)
				check(s.op, s.want)
			}
			_ = e.Do(func() { e.cmdScripts("off") })
			check("scripts off", none)
			e.PlayerSend(world, "/scripts on")
			check("scripts on", both)
			// the world's Lua state starts again
			_ = e.Do(func() { e.luaStop(world) })
			_ = e.Do(func() { e.luaRuntime(world) })
			check("new Lua state", both)
			op("uninstall")
			check("uninstalled", none)

			// a script of also that does not load stops the whole package
			err = install("dev/me/broken", alsoScript(entry), map[string]string{"lua": "syntax(", "js": "export function start( {"}[also])
			check("broken", none)
			var state, why string
			_ = e.Do(func() { s, w := e.pkgManager().ActivationState(world, "dev/me/broken"); state, why = string(s), w })
			if state == "running" || !strings.Contains(why, "also b."+also) && also == "lua" {
				t.Errorf("state %q %q (install: %v)", state, why, err)
			}
			t.Log(err, state, why)
		})
	}
}
