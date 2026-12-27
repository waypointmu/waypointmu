// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

const signedOrigin = "mud.example:4201"

type signedBench struct {
	t      *testing.T
	m      *Manager
	a      *asked
	game   *stdtest.Game
	author gmcpkg.Key
	on     bool
	lines  []string
}

func newSignedBench(t *testing.T, certUntil time.Time) *signedBench {
	t.Helper()
	m, _, a, repo := stdSetup(t)
	repo.Add(worldPkg("c/waypointmu/unused", "1.0.0", "")) // publishes the repository the trust list lies in
	b := &signedBench{t: t, m: m, a: a, on: true, game: repo.Game(signedOrigin, certUntil)}
	var err error
	if b.author, err = gmcpkg.NewKey(); err != nil {
		t.Fatal(err)
	}
	m.o.AutoInstallSigned = func(string) bool { return b.on }
	m.o.Output = func(_, s string) { b.lines = append(b.lines, s) }
	a.yes = false // any question is answered no
	return b
}

func signedManifest(name, version, extra string) (string, map[string]string) {
	return `{"format":1,"id":"mu/typhon/` + name + `","kind":"world","version":"` + version + `","title":"` + name + `","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]` + extra + `}`, map[string]string{"main.lua": "v = '" + version + "'"}
}

func (b *signedBench) release(name, version, extra string) []byte {
	manifest, files := signedManifest(name, version, extra)
	return b.game.Release(b.author, manifest, files)
}

func (b *signedBench) offer(origin string, relayed bool, archives ...[]byte) []OfferResult {
	b.t.Helper()
	var offers []gmcpkg.Offer
	for _, data := range archives {
		p, err := gmcpkg.Open(data)
		if err != nil {
			b.t.Fatal(err)
		}
		offers = append(offers, gmcpkg.Offer{ID: p.Manifest.ID, Version: p.Manifest.Version, Manifest: p.SHA, Data: data, Size: len(data)})
	}
	var got []OfferResult
	b.lines, b.a.list = nil, nil
	b.m.InstallOffers("W", origin, relayed, offers, perm.PushAsk, nil, func(r []OfferResult) { got = r })
	return got
}

func (b *signedBench) version(name string) string {
	r, ok := b.m.stdGet("W", "mu/typhon/"+name)
	if !ok {
		return ""
	}
	return r.Version
}

func (b *signedBench) said(want string) {
	b.t.Helper()
	if !strings.Contains(strings.Join(b.lines, "\n"), want) {
		b.t.Errorf("no line with %q in %q", want, b.lines)
	}
}

// wantAsk: the player was asked, and with the no nothing was put in place.
func (b *signedBench) wantAsk(why, name, version string) {
	b.t.Helper()
	if len(b.a.list) == 0 {
		b.t.Fatalf("not asked; lines %q", b.lines)
	}
	if why != "" {
		b.said(why)
	}
	if got := b.version(name); got != version {
		b.t.Errorf("%s is %q, want %q", name, got, version)
	}
}

// What the game signed installs and updates with no question, and says so.
func TestGameSignedInstallsWithoutAsking(t *testing.T) {
	b := newSignedBench(t, time.Time{})
	send := `,"permissions":[{"name":"send","reason":"its buttons"}]`
	core := b.release("core", "1.0.0", send)
	look := b.release("look", "1.0.0", `,"requires":[{"id":"mu/typhon/core","version":"^1.0"}]`)
	res := b.offer(signedOrigin, false, core, look)
	if len(b.a.list) != 0 {
		t.Fatalf("asked: %s; lines %q", b.a.last(), b.lines)
	}
	for _, r := range res {
		if r.State != OfferRunning {
			t.Errorf("%+v", r)
		}
	}
	b.said("Downloading 2 packages (")
	b.said("Installed from " + signedOrigin + ", signed by the game: ")
	res = b.offer(signedOrigin, false, b.release("core", "1.1.0", send))
	if len(b.a.list) != 0 || b.version("core") != "1.1.0" {
		t.Fatalf("update: %+v %q", res, b.lines)
	}
	b.said("updated from 1.0.0")
}

func TestGameSignedStillAsks(t *testing.T) {
	t.Run("setting off", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.on = false
		b.offer(signedOrigin, false, b.release("core", "1.0.0", ""))
		b.wantAsk("", "core", "")
	})
	t.Run("one not approved by the game", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		manifest, files := signedManifest("extra", "1.0.0", "")
		manifest = strings.Replace(manifest, "mu/typhon/", "c/someone/", 1)
		b.offer(signedOrigin, false, b.release("core", "1.0.0", ""), b.game.Unapproved(b.author, manifest, files))
		b.wantAsk("is not approved by a current certificate of this game", "core", "")
	})
	t.Run("relayed", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.offer(signedOrigin, true, b.release("core", "1.0.0", ""))
		if b.version("core") != "" {
			t.Fatal("installed through a relay")
		}
	})
	t.Run("another address", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		res := b.offer("other.example:4201", false, b.release("core", "1.0.0", ""))
		if b.version("core") != "" || len(res) != 1 || res[0].State != OfferRefused {
			t.Fatalf("%+v %q", res, b.lines)
		}
	})
	t.Run("expired certificate", func(t *testing.T) {
		b := newSignedBench(t, time.Now().Add(-time.Minute))
		res := b.offer(signedOrigin, false, b.release("core", "1.0.0", ""))
		t.Logf("expired: asked %d, %+v, %q", len(b.a.list), res, b.lines)
		if b.version("core") != "" {
			t.Fatalf("installed: %q", b.lines)
		}
	})
	t.Run("revoked certificate", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		core := b.release("core", "1.0.0", "")
		b.game.Revoke()
		b.offer(signedOrigin, false, core)
		if b.version("core") != "" {
			t.Fatalf("installed: %q", b.lines)
		}
	})
	t.Run("more than the sandbox", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.offer(signedOrigin, false, b.release("core", "1.0.0", `,"permissions":[{"name":"notify","reason":"warn you"}]`))
		b.wantAsk("asks to", "core", "")
	})
	t.Run("another publisher key", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.offer(signedOrigin, false, b.release("core", "1.0.0", ""))
		var err error
		if b.author, err = gmcpkg.NewKey(); err != nil {
			t.Fatal(err)
		}
		b.offer(signedOrigin, false, b.release("core", "1.1.0", ""))
		b.wantAsk("signed with another key", "core", "1.0.0")
	})
	t.Run("removed", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		core := b.release("core", "1.0.0", "")
		b.offer(signedOrigin, false, core)
		done, _ := ok(t)
		b.m.Uninstall("W", "mu/typhon/core", done)
		b.offer(signedOrigin, false, core)
		b.wantAsk("you removed, switched off or declined", "core", "")
		b.offer(signedOrigin, false, b.release("core", "1.1.0", ""))
		b.wantAsk("you removed, switched off or declined", "core", "")
	})
	t.Run("removed everywhere", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.offer(signedOrigin, false, b.release("core", "1.0.0", ""))
		done, _ := ok(t)
		b.m.UninstallEverywhere("mu/typhon/core", false, done)
		b.offer(signedOrigin, false, b.release("core", "1.1.0", ""))
		b.wantAsk("you removed, switched off or declined", "core", "")
	})
	t.Run("declined, then taken", func(t *testing.T) {
		b := newSignedBench(t, time.Time{})
		b.on = false
		b.offer(signedOrigin, false, b.release("core", "1.0.0", ""))
		b.on = true
		b.offer(signedOrigin, false, b.release("core", "1.1.0", ""))
		b.wantAsk("you removed, switched off or declined", "core", "")
		b.a.yes = true
		b.offer(signedOrigin, false, b.release("core", "1.2.0", ""))
		b.wantAsk("", "core", "1.2.0")
		b.a.yes = false
		b.offer(signedOrigin, false, b.release("core", "1.3.0", ""))
		if len(b.a.list) != 0 || b.version("core") != "1.3.0" {
			t.Fatalf("asked again after a yes: %q", b.lines)
		}
	})
}
