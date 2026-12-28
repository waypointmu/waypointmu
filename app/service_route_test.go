// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"testing"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

// A pasted address becomes a world; what connections show is kept; a form that leaves the new fields out keeps them.
func TestSavedWorldRoute(t *testing.T) {
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w, err := cfg.SaveWorld(config.World{Name: "w", Host: "telnet://mud.example:4000", Encoding: "auto", Via: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	if w.Host != "mud.example" || w.Port != 4000 || w.Connect != "auto" || w.TLS {
		t.Fatalf("%+v", w)
	}
	for _, n := range []engine.ConnectionNote{
		{Name: "w", Host: "mud.example", Port: 4000, Kind: engine.KindPlain},
		{WorldID: w.ID, Host: "mud.example", Port: 4000, OfferedTLS: 4001},
	} {
		if kept, err := saveConnection(cfg, n); !kept || err != nil {
			t.Fatal(kept, err)
		}
	}
	w.Connect, w.LastEndpoint, w.Endpoints = "", "", nil // an older form
	w, err = cfg.SaveWorld(w)
	if err != nil {
		t.Fatal(err)
	}
	r := routeOf(w)
	if r == nil || r.Choice != "auto" || r.Last != "plain" || len(r.Endpoints) != 2 || r.Endpoints[1].Port != 4001 {
		t.Fatalf("%+v %+v", w, r)
	}
}

// A form that changes a world's address hands the old one's endpoints and history back: none of it follows.
func TestSavedWorldRouteMoved(t *testing.T) {
	cfg, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w, err := cfg.SaveWorld(config.World{Name: "w", Host: "wss://old.example/telnet", Encoding: "auto", Via: "direct"})
	if err != nil {
		t.Fatal(err)
	}
	w.LastEndpoint, w.EncryptedSeen = "wss", true
	if w, err = cfg.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	w.Host = "new.example"
	if w, err = cfg.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	if len(w.Endpoints) != 0 || w.LastEndpoint != "" || w.EncryptedSeen || w.Connect != "auto" {
		t.Fatalf("%+v", w)
	}
}
