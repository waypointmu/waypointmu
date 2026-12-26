// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package gplustest

// A game's package and the libraries its manifest asks for: they come from the library
// repository, with what those need in turn, in the one install question. cairn is the client's
// own unless the range asks for more.

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/headless"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
	"github.com/waypointmu/waypointmu/ui/mud3d"
)

const anyEngine = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}]`

// newerCairn is the client's own cairn laid out as a library package, calling itself 9.0.0.
func newerCairn(t *testing.T, repo *stdtest.Repo, lang string) {
	t.Helper()
	files := map[string]string{}
	module := "cairn.js"
	newer := func(s string) string { return strings.Replace(s, `"`+stdlib.Sources[lang].Version+`"`, `"9.0.0"`, 1) }
	if lang == "js" {
		files[module] = newer(stdlib.JS())
	} else {
		module = "cairn/init.lua"
		src := os.DirFS("../../pkg/stdlib/cairn/lua")
		if err := fs.WalkDir(src, ".", func(name string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				var b []byte
				b, err = fs.ReadFile(src, name)
				files["cairn/"+name] = newer(string(b))
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	repo.Add(`{"format":1,"id":"c/waypointmu/cairn-`+lang+`","kind":"library","version":"9.0.0","title":"cairn",`+anyEngine+`,
		"abi":{"name":"cairn","version":18},"provides":[{"id":"cairn","lang":"`+lang+`","module":"`+module+`","version":"9.0.0"}]}`, files)
}

// libraries is a repository with a library "greet" that needs a library "util", and a newer cairn.
func libraries(t *testing.T, lang string) *stdtest.Repo {
	t.Helper()
	repo := stdtest.New(t)
	lib := func(name, requires, module, source string) {
		repo.Add(`{"format":1,"id":"c/waypointmu/`+name+`-`+lang+`","kind":"library","version":"1.0.0","title":"`+name+`",`+anyEngine+`,`+requires+`
			"provides":[{"id":"`+name+`","lang":"`+lang+`","module":"`+module+`","version":"1.0.0"}]}`, map[string]string{module: source})
	}
	needs := `"requires":[{"id":"c/waypointmu/util-` + lang + `","version":"^1.0"}],`
	if lang == "lua" {
		lib("util", "", "util.lua", `return { word = "hello" }`)
		lib("greet", needs, "greet.lua", `return { hail = require("util").word .. " captain" }`)
	} else {
		lib("util", "", "util.js", `export const word = "hello";`)
		lib("greet", needs, "greet.js", `import { word } from "util"; export const hail = word + " captain";`)
	}
	newerCairn(t, repo, lang)
	return repo
}

var shipMain = map[string]string{
	"lua": `local cairn, greet = require("cairn"), require("greet")
function start(api)
  cairn.wm:window({ id = "viewscreen", role = "viewscreen" }, cairn.mud3d.view({ model = "ship.mud3d", heading = 30, size = 400 }))
  api:log("info", greet.hail .. " with cairn " .. cairn.version)
end`,
	"js": `import * as cairn from "cairn";
import { hail } from "greet";
export function start(api) {
  cairn.wm.window({ id: "viewscreen", role: "viewscreen" }, cairn.mud3d.view({ model: "ship.mud3d", heading: 30, size: 400 }));
  api.log("info", hail + " with cairn " + cairn.version);
}`,
}

// shipRelease is the game's package, signed with a key of its own and holding no cairn.
func shipRelease(t *testing.T, lang, cairn string) (archive []byte, sha string) {
	t.Helper()
	model, err := os.ReadFile("../../ui/mud3d/testdata/ship.mud3d")
	if err != nil {
		t.Fatal(err)
	}
	dir := stdtest.Source(t, `{"format":1,"id":"mu/game/ship","kind":"world","version":"1.0.0","title":"Ship","scope":"world",
	  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
	  "entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1,
	    "libraries":[{"id":"cairn","version":"`+cairn+`"},{"id":"greet","version":"^1.0"}]}],
	  "profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`, map[string]string{
		"main." + lang: shipMain[lang], "ship.mud3d": string(model),
		"gmcp.xml":     `<gmcp format="1"><routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.layout.xml" requires=""/></view></views></gmcp>`,
		"v.layout.xml": `<layout format="1" id="v" version="1"><screen id="v"><viewscreen id="vs" fallback="label" label="Ahead"/><textport/></screen></layout>`,
	})
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, err = gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	p, err := gmcpkg.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	return archive, p.SHA
}

func offer(t *testing.T, r *rig, archive []byte, sha string) {
	t.Helper()
	r.welcome(t, []any{map[string]any{"id": "mu/game/ship", "version": "1.0.0", "manifest_sha256": sha, "size": len(archive),
		"sha256": gmcpkg.Hash(archive)}})
	// inline, in the sizes a game sends
	const part = 64 << 10
	of := (len(archive) + part - 1) / part
	for i := range of {
		r.feed(t, "GNext.Package.Chunk", map[string]any{"id": "mu/game/ship", "version": "1.0.0", "n": i + 1, "of": of,
			"data": base64.StdEncoding.EncodeToString(archive[i*part : min(len(archive), (i+1)*part)])})
	}
	// the repository is read off the loop
	for end := time.Now().Add(10 * time.Second); len(r.game.got("GNext.Package.State")) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
}

type screen struct {
	mu   sync.Mutex
	seen []string
	logs []string
}

func (s *screen) Emit(_ string, data any) {
	b, _ := json.Marshal(data)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, string(b))
}

// run loads the installed package into the headless engine and waits for the ship's picture.
func run(t *testing.T, data string) []string {
	t.Helper()
	s := &screen{}
	h, err := headless.New(headless.Options{Emit: s, DataDir: data, World: "w", Report: func(x headless.Report) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.logs = append(s.logs, x.Text)
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := h.Load(headless.Spec{ID: "mu/game/ship"}); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		s.mu.Lock()
		drawn := slices.ContainsFunc(s.seen, func(e string) bool { return strings.Contains(e, "az=30") })
		logs := slices.Clone(s.logs)
		s.mu.Unlock()
		if drawn {
			if mud3d.Shared.Stats().Models == 0 {
				t.Error("no model is held")
			}
			return logs
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no ship drawn:\n%s", strings.Join(s.logs, "\n"))
	return nil
}

func TestGamePackageWithLibraries(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		repo := libraries(t, lang)
		for name, c := range map[string]struct {
			cairn, runs string
			installs    []string
		}{
			"built in": {"^0.9", stdlib.Sources[lang].Version, []string{"greet", "util"}},
			"newer":    {">=9.0.0", "9.0.0", []string{"cairn", "greet", "util"}},
		} {
			t.Run(lang+" "+name, func(t *testing.T) {
				data := repo.DataDir()
				r := newRigIn(t, data, true, perm.PushAsk)
				archive, sha := shipRelease(t, lang, c.cairn)
				offer(t, r, archive, sha)
				if len(r.asker.asked) != 2 || !r.asker.asked[1].Offer {
					t.Fatalf("questions %+v\n%v\n%v", r.asker.asked, r.game.sent, r.shown)
				}
				var also []string
				for _, l := range r.asker.asked[1].Lines {
					if rest, ok := strings.CutPrefix(l, "Also installs c/waypointmu/"); ok {
						also = append(also, rest[:strings.Index(rest, "-")])
					}
				}
				slices.Sort(also)
				if !slices.Equal(also, c.installs) {
					t.Fatalf("also installs %v:\n%s", also, strings.Join(r.asker.asked[1].Lines, "\n"))
				}
				t.Log(strings.Join(r.asker.asked[1].Lines, "\n"))
				want := "hello captain with cairn " + c.runs
				if lang == "lua" {
					if got := strings.Join(r.lua.logs, "\n"); !strings.Contains(got, want) {
						t.Errorf("in the client's runtime: %s\n%v", got, r.shown)
					}
				}
				if logs := run(t, data); !slices.Contains(logs, want) {
					t.Errorf("headless: %q", logs)
				}
			})
		}
		t.Run(lang+" none to be had", func(t *testing.T) {
			r := newRigIn(t, repo.DataDir(), true, perm.PushAsk)
			archive, sha := shipRelease(t, lang, ">=10.0.0")
			offer(t, r, archive, sha)
			want := "library cairn >=10.0.0: this client has cairn " + stdlib.Sources[lang].Version + " built in, and no source has one that fits"
			if got := strings.Join(r.shown, "\n"); !strings.Contains(got, want) {
				t.Errorf("shown %q", got)
			}
			if state := strings.Join(r.game.got("GNext.Package.State"), " "); !strings.Contains(state, `"refused"`) {
				t.Error(state)
			}
		})
	}
}
