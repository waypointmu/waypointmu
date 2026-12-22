// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"encoding/base64"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// Rig tags for the contract scenarios (contract_test.go): what a case's fake hosts provide.

func init() {
	jsRigs["http"] = func(g *jsRig) {
		srv := httpFixture()
		g.t.Cleanup(srv.Close)
		g.e.vars["httpURL"] = srv.URL
		g.opts.Fetch = func(perm.Principal) *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) }
	}
	luaRigs["http"] = func(g *luaRig) {
		srv := httpFixture()
		g.t.Cleanup(srv.Close)
		g.vars["httpURL"] = srv.URL
		loop := core.NewLoop(core.LoopOptions{})
		g.t.Cleanup(func() { _ = loop.Close() })
		h := &contractHTTPHost{fakeHost: g.h}
		h.g = &fetch.Gate{Loop: loop, Perm: perm.NewManager(perm.Options{Asker: denyAsker{}}),
			Client: func(perm.Principal) *fetch.Client { return fetch.New(fetch.Config{AllowHTTP: true}) }}
		g.host = h
		g.settle = func() {
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
				loop.RunUntilIdle()
				if atomic.LoadInt32(&h.inflight) == 0 {
					g.h.advance(0) // a resumed script is scheduled on the host's clock
					return
				}
			}
		}
		g.post = append(g.post, func() { h.rt = g.r })
	}
	jsRigs["media"] = func(g *jsRig) {
		g.opts.Media = &fakeMedia{e: g.e}
	}
	jsRigs["storage"] = func(g *jsRig) {
		st := js.NewStores(g.t.TempDir())
		g.opts.Storage = st.Open
		dir := filepath.Join(st.Dir(perm.Principal{Kind: perm.WorldPkg, ID: "contract", World: "w"}), "files")
		g.e.vars["filesDir"] = dir
		g.hostOps["write"] = func(_ int, text string, data map[string]any) error {
			name, _ := data["path"].(string)
			_ = os.MkdirAll(dir, 0o755)
			b := []byte(text)
			if enc, ok := data["base64"].(string); ok {
				b, _ = base64.StdEncoding.DecodeString(enc)
			}
			return os.WriteFile(filepath.Join(dir, name), b, 0o644)
		}
		g.hostOps["read"] = func(_ int, _ string, data map[string]any) error {
			name, _ := data["path"].(string)
			b, err := os.ReadFile(filepath.Join(dir, name))
			g.e.record("host:read", name, string(b), err == nil)
			return nil
		}
	}
}

// httpFixture serves what the scenarios ask for: /ok is a text, /json a JSON body, /echo the request.
func httpFixture() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"a":1}`)
		case "/gone":
			http.NotFound(w, r)
		case "/echo":
			b, _ := io.ReadAll(r.Body)
			io.WriteString(w, r.Method+" "+r.Header.Get("X-Test")+" "+string(b))
		default:
			io.WriteString(w, "hello")
		}
	}))
}

// contractHTTPHost is Lua's HTTPHost over a real fetch.Gate, counting what is in flight.
type contractHTTPHost struct {
	*fakeHost
	g        *fetch.Gate
	inflight int32
}

func (h *contractHTTPHost) HTTP(world, owner string, req fetch.Request, progress func(fetch.Progress), done func(fetch.Response, error)) {
	atomic.AddInt32(&h.inflight, 1)
	p := perm.Principal{Kind: perm.User, World: world}
	h.g.Do(p, req, "test", progress, func(r fetch.Response, err error) {
		done(r, err)
		atomic.AddInt32(&h.inflight, -1)
	})
}

// fakeMedia plays nothing and records what it was asked.
type fakeMedia struct {
	e *jsContractEngine
	n int
}

func (m *fakeMedia) Play(world string, req js.MediaRequest) (string, error) {
	m.n++
	m.e.record("host:media.play", len(req.Data), req.Volume, req.Loop)
	return "h" + string(rune('0'+m.n)), nil
}
func (m *fakeMedia) Stop(world, handle string) error {
	m.e.record("host:media.stop", handle)
	return nil
}

// pkgSettingsContractHost gives Lua scripts of package "mapper" its settings (the same fake the JS side uses).
type pkgSettingsContractHost struct {
	*fakeHost
	ps *fakePkgSettings
}

func (h *pkgSettingsContractHost) PkgSettings(world, owner string) (PkgSettings, bool) {
	if owner != "pkg:mapper" {
		return nil, false
	}
	return h.ps, true
}

func newFakeSettings() *fakePkgSettings {
	return &fakePkgSettings{vals: map[string]any{"room_size": int64(3), "token": "s3cret"}, watches: map[int]func(string, any){}}
}

func init() {
	// "pkg": the script is the package "mapper", which has settings room_size (1 to 9) and token
	jsRigs["pkg"] = func(g *jsRig) {
		ps := newFakeSettings()
		g.owner = perm.Principal{Kind: perm.WorldPkg, ID: "mapper"}
		g.opts.PkgSettings = func(world string, p perm.Principal) (js.PkgSettings, bool) {
			if p.ID != "mapper" {
				return nil, false
			}
			return ps, true
		}
	}
	luaRigs["pkg"] = func(g *luaRig) {
		g.owner = "pkg:mapper"
		g.host = &pkgSettingsContractHost{fakeHost: g.h, ps: newFakeSettings()}
	}
	// "pkg-nosettings": a package whose client has no settings service
	jsRigs["pkg-nosettings"] = func(g *jsRig) { g.owner = perm.Principal{Kind: perm.WorldPkg, ID: "mapper"} }
	luaRigs["pkg-nosettings"] = func(g *luaRig) { g.owner = "pkg:mapper" }
}

// newContractWM is the window manager of world "w" with one gui head, for the "wm" and "menus" tags.
func newContractWM(t *testing.T) *wm.WM {
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 100, H: 30})
	return m
}

// menuContractHost makes Lua's menus those of a wm.Menus (menu_test.go's host with the console as the package).
type menuContractHost struct {
	*fakeHost
	menus *wm.Menus
}

func (h *menuContractHost) MenuTarget(world, owner string) (wm.MenuTarget, bool) {
	return wm.MenuTarget{Set: h.menus.World("w"), Owner: ui.Owner("pkg:" + owner), Package: owner}, true
}

func init() {
	jsRigs["wm"] = func(g *jsRig) {
		m := newContractWM(g.t)
		g.opts.WM = func(string) *wm.WM { return m }
		g.opts.UI = m.Trees()
		g.opts.Session = func(w string) string { return "s-" + w }
	}
	luaRigs["storage"] = func(g *luaRig) {} // Lua scripts read what they are handed; only JS packages have files here
	luaRigs["wm"] = func(g *luaRig) {
		m := newContractWM(g.t)
		g.post = append(g.post, func() { g.r.SetWM(func(string) *wm.WM { return m }) })
	}
	jsRigs["menus"] = func(g *jsRig) {
		m := newContractWM(g.t)
		menus := wm.NewMenus(nil)
		menus.Attach("w", m.Commands())
		g.opts.WM = func(string) *wm.WM { return m }
		g.e.menus = menus
	}
	luaRigs["menus"] = func(g *luaRig) {
		menus := wm.NewMenus(nil)
		menus.Attach("w", wm.NewCommandSet(nil, nil))
		g.host = &menuContractHost{fakeHost: g.h, menus: menus}
		g.menus = menus
	}
}

func init() {
	// "prompt": the client's dialog asks the player; the scenario answers with the host operation "answer" (text, ok)
	jsRigs["prompt"] = func(g *jsRig) {
		var pending func(string, bool)
		g.opts.Prompt = func(world, pkg string, p core.PromptSpec, done func(string, bool)) error {
			g.e.record("host:prompt", p.Title, p.Label, p.Value)
			pending = done
			return nil
		}
		g.hostOps["answer"] = func(_ int, text string, d map[string]any) error {
			ok, _ := d["ok"].(bool)
			pending(text, ok)
			return nil
		}
	}
	luaRigs["prompt"] = func(g *luaRig) {
		var pending func(string, bool)
		var e *luaContractEngine
		g.opts.Prompt = func(world, pkg string, p core.PromptSpec, done func(string, bool)) error {
			e.record("host:prompt", p.Title, p.Label, p.Value)
			pending = done
			return nil
		}
		g.hostOps["answer"] = func(_ int, text string, d map[string]any) error {
			ok, _ := d["ok"].(bool)
			pending(text, ok)
			return nil
		}
		g.bind = func(x *luaContractEngine) { e = x }
	}
}

func init() {
	// "gmcp": the client has a GMCP state; the scenario feeds the world's messages with the host operation "gmcp" (text)
	jsRigs["gmcp"] = func(g *jsRig) {
		gs := gmcp.New(gmcp.Options{})
		g.opts.GMCP = gs
		g.hostOps["gmcp"] = func(_ int, text string, _ map[string]any) error {
			_, err := gs.Feed("w", []byte(text))
			return err
		}
	}
}
