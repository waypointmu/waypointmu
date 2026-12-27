// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gplus"
)

// What a game can drive over GMCP+, a package can drive itself: with a game that speaks none, an installed
// package puts up its own screen (gnext.present), fills it (gnext.publish) and hears its buttons.
func TestPackageDrivesItsOwnScreen(t *testing.T) {
	for lang, src := range map[string]string{
		"lua": `function start(api)
		  gnext:on("data", "UI", function(ui) if ui and ui.pressed then wpmu.echo("pressed " .. ui.pressed .. " shown=" .. tostring(gnext:shown())) end end)
		  gnext:publish("hud", { hp = 70 })
		  wpmu.echo("presented " .. tostring(gnext:present({ { kind = "room", id = "bridge" } })))
		end`,
		"js": `export function start() {
		  gnext.on("data", "UI", (ui) => { if (ui && ui.pressed) wpmu.echo("pressed " + ui.pressed + " shown=" + gnext.shown()); });
		  gnext.publish("hud", { hp: 70 });
		  wpmu.echo("presented " + gnext.present([{ kind: "room", id: "bridge" }]));
		}`,
	} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			heardGame(t, s, "gm")
			key, err := gmcpkg.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, text := range map[string]string{
				"mudpackage.json": `{"format":1,"id":"dev/me/console","kind":"world","version":"1.0.0","title":"Console","scope":"world",
				  "targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"},
				    {"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
				  "profiles":{"gmcp-plus":{"file":"gmcp.xml"}},
				  "entries":[{"lang":"` + lang + `","file":"main.` + lang + `","priority":1}]}`,
				"gmcp.xml": `<gmcp format="1"><routes><route kind="room" view="hud"/></routes>
				  <views><view name="hud"><layout file="hud.layout.xml" requires=""/></view></views></gmcp>`,
				"hud.layout.xml": `<layout format="1" id="hud" version="1"><screen id="hud">
				  <bar id="hp" value="{@hud:hp}" max="100" label="HP"/>
				  <button id="go" text="Go"><on event="click" set="UI:pressed" to="go"/></button>
				  <textport/></screen></layout>`,
				"main." + lang: src,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := s.e.PackageInstallData("gm", "p.mudcpk", base64.StdEncoding.EncodeToString(b))
				done <- err
			}()
			eventually(t, s.r, "the install question", func() bool { return len(s.e.PendingPackageConsents()) > 0 })
			if err := s.e.AnswerPackageConsent(s.e.PendingPackageConsents()[0].ID, true); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			eventually(t, s.r, "the package to present", func() bool { return strings.Contains(s.r.dump(), "presented true") })

			var bar, button *gplus.Node
			var presentation string
			eventually(t, s.r, "the package's own screen", func() bool {
				v, err := s.e.GplusState("gm")
				if err != nil || v.Model == nil || len(v.Model.Screens) != 1 {
					return false
				}
				presentation = v.Model.Presentation
				for _, n := range v.Model.Screens[0].Nodes {
					switch n.Widget {
					case "bar":
						bar = n
					case "button":
						button = n
					}
				}
				return bar != nil && button != nil
			})
			if presentation != gplus.Immersive {
				t.Fatal("presentation:", presentation)
			}
			if bar.Props["value"] != float64(70) {
				t.Fatalf("the bar's value: %#v", bar.Props)
			}
			if err := s.e.GplusActivate("gm", gplus.Event{Target: button.ID, Event: "click"}); err != nil {
				t.Fatal(err)
			}
			// no window has said: the script is told the screen is not seen
			eventually(t, s.r, "the script hears the button", func() bool { return strings.Contains(s.r.dump(), "pressed go shown=false") })
			// gnext.shown follows what the window says: shown, then hidden with the hide key
			for _, on := range []bool{true, false} {
				if err := s.e.GplusShown("gm", on); err != nil {
					t.Fatal(err)
				}
				before := strings.Count(s.r.dump(), "shown="+strconv.FormatBool(on))
				if err := s.e.GplusActivate("gm", gplus.Event{Target: button.ID, Event: "click"}); err != nil {
					t.Fatal(err)
				}
				eventually(t, s.r, "gnext.shown "+strconv.FormatBool(on), func() bool { return strings.Count(s.r.dump(), "shown="+strconv.FormatBool(on)) > before })
			}
		})
	}
}
