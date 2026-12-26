// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package certpin_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/net/certpin"
)

// A web address is refused until its certificate is accepted, accepted afterwards, and a different
// certificate there is a change. Nothing is remembered by the refusal itself.
func TestGuardTransport(t *testing.T) {
	host, port, fp, _ := server(t)
	_, other, _, _ := server(t)
	st, _ := certpin.Open(filepath.Join(t.TempDir(), certpin.FileName))
	var heard []*certpin.Error
	get := func(p string) error {
		tr := &http.Transport{}
		certpin.GuardTransport(tr, st.Fingerprint, func(e *certpin.Error) { heard = append(heard, e) })
		res, err := (&http.Client{Transport: tr}).Get("https://" + certpin.Address(host, p))
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	err := get(port)
	ce, ok := certpin.AsError(err)
	if !ok || ce.Reason != certpin.Untrusted || ce.Fingerprint != fp || ce.Address != certpin.Address(host, port) || len(heard) != 1 {
		t.Fatalf("first contact: %v", err)
	}
	if len(st.Accepted()) != 0 {
		t.Fatal("remembered without being accepted")
	}
	if err := st.Trust(host, port, fp); err != nil {
		t.Fatal(err)
	}
	if err := get(port); err != nil {
		t.Fatal("accepted certificate refused:", err)
	}
	if st.Probe(context.Background(), host, port) != nil {
		t.Fatal("probe of an accepted certificate")
	}
	if e := st.Probe(context.Background(), host, other); e == nil || e.Reason != certpin.Untrusted {
		t.Fatal("another port of the host must be asked about:", e)
	}
	wrong := "00" + fp[2:]
	if err := st.Trust(host, port, wrong); err != nil {
		t.Fatal(err)
	}
	if ce, ok = certpin.AsError(get(port)); !ok || ce.Reason != certpin.Changed || ce.Pinned != wrong {
		t.Fatalf("changed: %+v", ce)
	}
}

// Pins an older version filed by world name are found by address; the newest wins, the world
// entry stays for programs that read by name, and forgetting the address drops both.
func TestCarryOverWorldPins(t *testing.T) {
	path := filepath.Join(t.TempDir(), certpin.FileName)
	st, _ := certpin.Open(path)
	old := "AA" + certpin.Fingerprint(nil)[2:]
	if err := st.Set("My World", certpin.Pin{Fingerprint: old, Host: "Game.example", Port: "4201"}); err != nil {
		t.Fatal(err)
	}
	st, _ = certpin.Open(path)
	if st.Fingerprint("game.example", "4201") != old || st.Fingerprint("game.example", "4202") != "" {
		t.Fatal("not carried over")
	}
	if l := st.Accepted(); len(l) != 1 {
		t.Fatal(l)
	}
	if err := st.Trust("game.example", "4201", certpin.Fingerprint(nil)); err != nil {
		t.Fatal(err)
	}
	if p, ok := st.Get("my world"); !ok || p.Fingerprint != certpin.Fingerprint(nil) {
		t.Fatal("world entry not kept up to date", p)
	}
	if had, err := st.Forget("game.example", "4201"); !had || err != nil {
		t.Fatal(had, err)
	}
	st, _ = certpin.Open(path)
	if st.Fingerprint("game.example", "4201") != "" || len(st.Worlds()) != 0 {
		t.Fatal("forgotten pin came back")
	}
}
