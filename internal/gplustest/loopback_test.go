// SPDX-License-Identifier: GPL-3.0-or-later

package gplustest

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Plain http is for a game being developed on this computer, in developer mode, and nothing else.
func TestHTTPOnlyFromThisComputerInDeveloperMode(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	var fetched int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		fetched++
		if q.URL.Path == "/moved" {
			http.Redirect(w, q, "/pack.mudcpk", http.StatusFound)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	for name, c := range map[string]struct {
		developer bool
		game, url string
		runs      bool
	}{
		"developer on this computer": {true, "127.0.0.1", srv.URL + "/pack.mudcpk", true},
		"by the name localhost":      {true, "localhost", srv.URL + "/pack.mudcpk", true},
		"developer off":              {false, "127.0.0.1", srv.URL + "/pack.mudcpk", false},
		"a game elsewhere":           {true, "mud.example.org", srv.URL + "/pack.mudcpk", false},
		"an address elsewhere":       {true, "127.0.0.1", "http://192.0.2.1/pack.mudcpk", false},
		"a redirect":                 {true, "127.0.0.1", srv.URL + "/moved", false},
	} {
		r := newRig(t, true, perm.PushAutomatic)
		if c.developer {
			r.pm.SetDeveloper("w", true, r.asker, nil)
		}
		r.client.Detach("s1")
		if _, err := r.client.Attach("s1", "w", c.game, 4000); err != nil {
			t.Fatal(err)
		}
		r.asker.asked = nil
		fetched = 0
		r.welcome(t, []any{map[string]any{"id": "mu/game/hud", "version": "1.0.0", "manifest_sha256": sha,
			"sha256": gmcpkg.Hash(archive), "size": len(archive), "url": c.url}})
		w, _ := r.client.World("s1")
		state := strings.Join(r.game.got("GNext.Package.State"), " ")
		if got := len(w.Packages()) == 1; got != c.runs {
			t.Errorf("%s: runs %v: %s %v", name, got, state, r.shown)
			continue
		}
		said := slices.ContainsFunc(r.asker.asked, func(q mpkg.Consent) bool { return slices.Contains(q.Lines, mpkg.HTTPNote) })
		if said != c.runs {
			t.Errorf("%s: the question mentions http: %v %+v", name, said, r.asker.asked)
		}
		if !c.developer && fetched != 0 {
			t.Errorf("%s: fetched", name)
		}
	}
}
