// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelayWorldKey(t *testing.T) {
	k := RelayWorld("StarTrekkin.net", 1701, "Nexus-tailscale")
	if k != "startrekkin.net:1701 @Nexus-tailscale" {
		t.Fatalf("key %q", k)
	}
	host, port, relay, ok := ParseRelayWorld(k)
	if !ok || host != "startrekkin.net" || port != 1701 || relay != "Nexus-tailscale" {
		t.Fatalf("parse %q %d %q %v", host, port, relay, ok)
	}
	if h, p, _, ok := ParseRelayWorld(RelayWorld("::1", 4000, "r")); !ok || h != "::1" || p != 4000 {
		t.Errorf("ipv6: %q %d %v", h, p, ok)
	}
	for _, plain := range []string{"Achaea", "startrekkin.net:1701", "a @b", "h:0 @r", "h:99999 @r", "h:01 @r", ":1 @r", "h:1 @", "h:1 @ r", "@sq1/abc"} {
		if IsRelayWorld(plain) {
			t.Errorf("%q taken for a relay key", plain)
		}
	}
	// the folder of a relay key is apart from every plain name and from other relays and hosts
	got := SafeWorld(k)
	if got != "@nexus-tailscale+startrekkin.net+1701" {
		t.Errorf("SafeWorld %q", got)
	}
	if SafeWorld("startrekkin.net_1701__nexus-tailscale") == got || strings.ContainsAny(SafeWorld("a+b@c"), "+@") {
		t.Error("a plain name can make a relay key's folder")
	}
	if SafeWorld(RelayWorld("b.c", 1, "a")) == SafeWorld(RelayWorld("c", 1, "a.b")) {
		t.Error("relay and host run together")
	}
	if SafeWorld(RelayWorld("h", 1, "r")) == SafeWorld(RelayWorld("h", 1, "s")) {
		t.Error("two relays share a folder")
	}
}

// An attached world's packages install on this computer under its relay key, apart from a
// direct connection to the same game.
func TestRelayWorldActivation(t *testing.T) {
	m, ft, _ := newTestManager(t, answer(true))
	src := filepath.Join(t.TempDir(), "pack.mpackage")
	if err := os.WriteFile(src, makeZip(t, map[string]string{"config.lua": "mpackage='pack'", "pack.xml": sampleXML}), 0o644); err != nil {
		t.Fatal(err)
	}
	w := RelayWorld("startrekkin.net", 1701, "Nexus-tailscale")
	var gotErr error
	m.Install(Request{World: w, Arg: src}, func(_ string, err error) { gotErr = err })
	if gotErr != nil || ft.loaded["pack"] != 1 {
		t.Fatalf("install: %v %v", gotErr, ft.loaded)
	}
	if r, ok := m.Get(w, "pack"); !ok || !r.Enabled {
		t.Fatalf("record %+v %v", r, ok)
	}
	if len(m.List("startrekkin.net:1701")) != 0 || len(m.List("startrekkin")) != 0 {
		t.Error("a direct connection to the game sees the attached world's packages")
	}
	if _, err := os.Stat(filepath.Join(m.o.DataDir, "packages", "@nexus-tailscale+startrekkin.net+1701", "index.json")); err != nil {
		t.Errorf("index: %v", err)
	}
	// it survives a restart, and the world's activation state reads back by the key
	m2 := NewManager(Options{DataDir: m.o.DataDir})
	if len(m2.List(w)) != 1 {
		t.Errorf("persisted: %v", m2.List(w))
	}
	if st, _ := m2.ActivationState(w, "pack"); st == "" {
		t.Error("no activation state")
	}
}
