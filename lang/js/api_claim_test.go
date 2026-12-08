// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
)

// A claim delivers each message of its namespace as it arrives, until released; sha256 and
// base64ToText take one string or parts.
func TestGMCPClaimAndBytes(t *testing.T) {
	gs := gmcp.New(gmcp.Options{})
	g := newRig(t, func(o *Options) { o.GMCP = gs })
	g.mustLoad("w", "p", `export function start() {
  const h = wpmu.gmcp.claim("Feed", (pkg, data) => {
    wpmu.events.raise("got", pkg, data.n);
    if (data.n === 2) wpmu.gmcp.release(h);
  });
  wpmu.events.raise("bytes",
    wpmu.crypto.sha256("abc"),
    wpmu.crypto.sha256({base64: ["YWI=", "Yw=="]}),
    wpmu.encoding.base64ToText(["aGVs", "bG8="]));
}`)
	b, ok := g.bus.find("bytes")
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if !ok || b.args[0] != abc || b.args[1] != abc || b.args[2] != "hello" {
		t.Fatalf("bytes: %v %v (logs %v)", ok, b.args, g.logs)
	}
	for _, m := range []string{`Feed.One {"n":1}`, `Other {"n":9}`, `Feed.Two {"n":2}`, `Feed.One {"n":3}`} {
		if _, err := gs.Feed("w", []byte(m)); err != nil {
			t.Fatal(err)
		}
		g.loop.RunUntilIdle()
	}
	var got []float64
	for _, r := range g.bus.got {
		if r.name == "got" {
			got = append(got, r.args[1].(float64))
		}
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("claimed messages: %v (logs %v)", got, g.logs)
	}
}
