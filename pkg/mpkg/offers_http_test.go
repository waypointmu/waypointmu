// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
)

// Plain http offers outside developer mode are refused with one line between them.
func TestPlainHTTPOffersOneLine(t *testing.T) {
	m := NewManager(Options{DataDir: t.TempDir()})
	offers := []gmcpkg.Offer{
		{ID: "dev/a/one", Version: "1.0.0", URL: "http://game.test/one"},
		{ID: "dev/a/two", Version: "1.0.0", URL: "http://game.test/two"},
	}
	var got []OfferResult
	m.InstallOffers("w", "game.test:4201", false, offers, perm.PushAsk, nil, func(r []OfferResult) { got = r })
	if len(got) != 2 {
		t.Fatal(got)
	}
	lines := 0
	for _, r := range got {
		if r.State != OfferRefused || r.Detail != "" {
			t.Fatal(r)
		}
		if strings.Contains(r.Line, "not an https address") {
			lines++
		}
	}
	if lines != 1 {
		t.Fatal(got)
	}
}
