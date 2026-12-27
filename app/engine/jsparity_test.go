// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// The same package written in both languages.
var parityEntries = map[string]string{
	"lua": `function start(api)
  api.on("connect", function() api.send("hello from the package") end)
  api.on("disconnect", function() api.log("warn", "saw the disconnect") end)
  api.on("line", function(text) if text == "Bridge" then api.send("pong") end end)
  api.on("command", "greet", function(rest) api.send("say hi " .. rest) end)
  api.on("input", function(text) if text == "n" then return "north" end end)
end`,
	"js": `export function start(api) {
  api.on("connect", () => api.send("hello from the package"));
  api.on("disconnect", () => api.log("warn", "saw the disconnect"));
  api.on("line", (text) => { if (text === "Bridge") api.send("pong"); });
  api.on("command", "greet", (rest) => api.send("say hi " + rest));
  api.on("input", (text) => { if (text === "n") return "north"; });
}`,
}

// An installed package gets lines, typed input and the connection events, and sends, whichever
// language it is written in.
func TestStdPackageParity(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		t.Run(lang, func(t *testing.T) {
			t.Setenv("TFLIBDIR", "")
			key, err := gmcpkg.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			file := stdtest.File(t, key, "p.mudcpk", `{"format":1,"id":"dev/me/parity","kind":"world","version":"1.0.0","title":"Parity","scope":"world",
				"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
				"permissions":[{"name":"lines","reason":"r"},{"name":"send","reason":"r"},{"name":"input","reason":"r"}],
				"entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`, map[string]string{"main." + lang: parityEntries[lang]})
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			home, data := t.TempDir(), t.TempDir()
			start := func() (*Engine, *recorder, *fakeGame, string) {
				r := &recorder{}
				e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: data, NoRC: true})
				if err != nil {
					t.Fatal(err)
				}
				e.Start()
				g := newFakeGame(t)
				info, err := e.Connect(WorldSpec{ID: "w1", Name: "game", Host: "127.0.0.1", Port: g.port()})
				if err != nil {
					t.Fatal(err)
				}
				eventually(t, r, "greeting", func() bool { return r.has("game|game|Welcome") })
				return e, r, g, info.ID
			}
			use := func(e *Engine, r *recorder, g *fakeGame, w string) {
				t.Helper()
				e.Head().SendLine(w, "look") // the game answers "Bridge"
				eventually(t, r, "the line listener's send", func() bool { return g.received("pong") })
				e.Head().SendLine(w, "greet all")
				eventually(t, r, "the command's send", func() bool { return g.received("say hi all") })
				e.Head().SendLine(w, "n")
				eventually(t, r, "the replaced input", func() bool { return g.received("north") })
				if g.received("n") || g.received("greet all") {
					t.Fatal("a line the package took reached the game")
				}
				e.Head().SendLine(w, "quit")
				eventually(t, r, "the disconnect event", func() bool { return r.has("saw the disconnect") })
			}

			e, r, g, w := start()
			done := make(chan error, 1)
			go func() {
				_, err := e.PackageInstallData(w, "p.mudcpk", base64.StdEncoding.EncodeToString(raw))
				done <- err
			}()
			eventually(t, r, "the install question", func() bool { return len(e.PendingPackageConsents()) > 0 })
			if err := e.AnswerPackageConsent(e.PendingPackageConsents()[0].ID, true); err != nil {
				t.Fatal(err)
			}
			<-done // the package cannot start yet: "input" is not given by installing
			_ = e.Do(func() {
				s, err := e.pkgManager().Std()
				if err == nil {
					yes := true
					err = s.SetGrant(w, "dev/me/parity", w, "input", &yes)
				}
				if err != nil {
					t.Error(err)
				}
				e.Packages().Package(w, "-d dev/me/parity")
				e.Packages().Package(w, "-e dev/me/parity")
			})
			time.Sleep(200 * time.Millisecond) // a JavaScript package loads off the call
			use(e, r, g, w)
			e.Close()

			// the next start: the package is loaded by the connection and still hears it
			e, r, g, w = start()
			t.Cleanup(e.Close)
			eventually(t, r, "the connect event", func() bool { return g.received("hello from the package") })
			use(e, r, g, w)
		})
	}
}
