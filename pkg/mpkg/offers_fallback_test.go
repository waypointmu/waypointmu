// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
)

// Where the connection is a relay's, a game's signed packages are asked about the first time and then install
// by themselves while the same game key signs.
func TestSignedAsksFirstTime(t *testing.T) {
	b := newSignedBench(t, time.Time{})
	b.m.o.AskFirst = func(string) bool { return true }
	first := b.release("core", "1.0.0", "")
	b.offer(signedOrigin, false, first)
	b.wantAsk("", "core", "")
	b.said("first time")
	b.m.forgetStdDeclines("W", signedOrigin, []gmcpkg.Change{{ID: "mu/typhon/core"}})
	b.a.yes = true
	b.offer(signedOrigin, false, first)
	if len(b.a.list) == 0 || b.version("core") != "1.0.0" {
		t.Fatalf("asked %d, version %q", len(b.a.list), b.version("core"))
	}
	b.a.yes = false
	b.offer(signedOrigin, false, b.release("core", "1.1.0", ""))
	if len(b.a.list) != 0 || b.version("core") != "1.1.0" {
		t.Fatalf("asked %d, version %q, %q", len(b.a.list), b.version("core"), b.lines)
	}
	// another key on record for the game: asked again
	said, err := b.m.gameYes()
	if err != nil {
		t.Fatal(err)
	}
	if err := said.SetPin(signedOrigin, "ed25519:other"); err != nil {
		t.Fatal(err)
	}
	b.offer(signedOrigin, false, b.release("core", "1.2.0", ""))
	b.wantAsk("", "core", "1.1.0")
}

// The relay is used only when the direct download cannot be, and no message shows the signed query.
func TestOfferFallback(t *testing.T) {
	b := newSignedBench(t, time.Time{})
	data := b.release("core", "1.0.0", "")
	p, err := gmcpkg.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	o := gmcpkg.Offer{ID: p.Manifest.ID, Version: p.Manifest.Version, Manifest: p.SHA, Size: len(data), SHA256: gmcpkg.Hash(data),
		URL: "https://mud.example:4443/gnext/blob/" + gmcpkg.Hash(data) + ".mudcpk?k=SECRET"}
	through, fail := 0, error(nil)
	b.m.o.RelayFallback = func(string) *Fallback {
		return &Fallback{
			Refused: func(context.Context, gmcpkg.Offer) bool { return true },
			Fetch: func(context.Context, gmcpkg.Offer) ([]byte, bool, error) {
				through++
				if fail != nil {
					return nil, false, fail
				}
				return data, false, nil
			},
		}
	}
	run := func() (got []OfferResult) {
		b.lines, b.a.list = nil, nil
		b.m.InstallOffers("W", signedOrigin, false, []gmcpkg.Offer{o}, perm.PushAsk, nil, func(r []OfferResult) { got = r })
		return got
	}
	fail = errors.New("no: " + o.URL)
	got := run()
	all := strings.Join(b.lines, "\n")
	for _, r := range got {
		all += "\n" + r.Detail + r.Line
	}
	if through != 1 || strings.Contains(all, "SECRET") || !strings.Contains(all, "through the relay") {
		t.Fatalf("%d fetches, %q", through, all)
	}
	fail = nil
	run()
	if through != 2 || b.version("core") != "1.0.0" {
		t.Fatalf("%d fetches, version %q, %q", through, b.version("core"), b.lines)
	}
}
