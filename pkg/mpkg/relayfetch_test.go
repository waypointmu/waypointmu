// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

import (
	"context"
	"net/http"
	"testing"

	"github.com/waypointmu/gmcpkg"
)

// A client behind a relay, whose game is on another address: the offer's address is not reachable from here, so the
// relay fetches the bytes and passes them on. The client takes them only if their size and hash are the offer's.
func TestRelayPassesOfferedBytesOnWhenTheGameIsElsewhere(t *testing.T) {
	archive := []byte("an archive the game offered")
	o := gmcpkg.Offer{ID: "c/waypointmu/hud", Version: "1.0.0", Manifest: "m", Size: len(archive),
		SHA256: gmcpkg.Hash(archive), URL: "https://game.internal.example/offers/hud.mudcpk"}
	var asked []string
	relay := func(ctx context.Context, x gmcpkg.Offer) ([]byte, bool, error) {
		asked = append(asked, x.URL)
		return archive, false, nil
	}
	out, used, failed := fetchedForRelay(context.Background(), false, http.DefaultClient, "game.example:1791", relay, []gmcpkg.Offer{o})
	if len(failed) != 0 {
		t.Fatalf("the relay's bytes were refused: %v", failed)
	}
	if len(asked) != 1 {
		t.Fatalf("the relay was asked %d times, want once", len(asked))
	}
	_ = used // set only for a plain-http fetch, which this case is not
	if string(out[0].Data) != string(archive) || out[0].URL != "" {
		t.Fatalf("the bytes were not passed on, or an address stayed: %+v", out[0])
	}
}

// Bytes that are not the offered archive are refused, whichever relay passed them on: the client checks the size and
// the hash itself.
func TestRelayBytesAreCheckedByTheClient(t *testing.T) {
	o := gmcpkg.Offer{ID: "c/waypointmu/hud", Version: "1.0.0", Manifest: "m", Size: 5,
		SHA256: gmcpkg.Hash([]byte("right")), URL: "https://game.internal.example/offers/hud.mudcpk"}
	relay := func(ctx context.Context, x gmcpkg.Offer) ([]byte, bool, error) { return []byte("wrong"), false, nil }
	out, _, failed := fetchedForRelay(context.Background(), false, http.DefaultClient, "game.example:1791", relay, []gmcpkg.Offer{o})
	if len(failed) == 0 {
		t.Fatal("a relay's bytes with the wrong hash were accepted")
	}
	if out[0].Data != nil {
		t.Fatal("refused bytes were kept")
	}
}

// Plain http on the relay's machine is not allowed outside developer mode.
func TestRelayPlainHTTPRefusedOutsideDeveloperMode(t *testing.T) {
	archive := []byte("x")
	o := gmcpkg.Offer{ID: "c/waypointmu/hud", Version: "1.0.0", Manifest: "m", Size: 1,
		SHA256: gmcpkg.Hash(archive), URL: "https://game.internal.example/offers/hud.mudcpk"}
	relay := func(ctx context.Context, x gmcpkg.Offer) ([]byte, bool, error) { return archive, true, nil }
	_, _, failed := fetchedForRelay(context.Background(), false, http.DefaultClient, "game.example:1791", relay, []gmcpkg.Offer{o})
	if len(failed) == 0 {
		t.Fatal("bytes fetched over plain http were accepted outside developer mode")
	}
}
