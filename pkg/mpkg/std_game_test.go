// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
)

// Part II, section 3: a world package offered by the game it runs in reads and sends there without declaring
// "lines" or "send", and gets nothing else by it. The same package installed another way gets neither.
func TestStdGamesOwnPackageNeedsNoLinesOrSend(t *testing.T) {
	const id = "c/waypointmu/hud"
	manifest := `{"format":1,"id":"` + id + `","kind":"world","version":"1.0.0","title":"Hud","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`
	files := map[string]string{"main.lua": "v = 1"}
	for _, offered := range []bool{true, false} {
		m, _, _, repo := stdSetup(t)
		repo.Add(manifest, files) // names the root and keys the client knows
		if offered {
			data := repo.Archive(manifest, files)
			var got []OfferResult
			p, err := gmcpkg.Open(data)
			if err != nil {
				t.Fatal(err)
			}
			m.InstallOffers("W", "game.test:4201", false, []gmcpkg.Offer{{ID: id, Version: "1.0.0", Manifest: p.SHA, Data: data}}, perm.PushAsk, nil,
				func(r []OfferResult) { got = r })
			if r, found := m.Get("W", id); !found || !r.Enabled {
				t.Fatalf("offer: %+v", got)
			}
		} else {
			done, _ := ok(t)
			m.Install(Request{World: "W", Arg: id}, done)
		}
		for c, want := range map[perm.Capability]bool{perm.SessionLines: offered, perm.SessionSend: offered, perm.SessionCapture: offered, perm.PlayerInput: false} {
			d, _ := m.Decide(perm.Principal{ID: id, World: "W"}, c)
			if (d == perm.Allow) != want {
				t.Errorf("offered %v: %s is %v", offered, c, d)
			}
		}
	}
}
