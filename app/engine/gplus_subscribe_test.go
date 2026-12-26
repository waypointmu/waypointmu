// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// shipPackage reads Space.Ship.Status and Space.Power.
func shipPackage(t *testing.T) (archive []byte, manifest string) {
	t.Helper()
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for n, s := range map[string]string{
		"mudpackage.json": `{"format":1,"id":"mu/game/hud","kind":"world","version":"1.0.0","title":"HUD","scope":"world",
		  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
		  "profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
		"gmcp.xml": `<gmcp format="1"><subscribe pkg="Space.Ship.Status"/><subscribe pkg="Space.Power"/></gmcp>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	p, err := gmcpkg.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	return b, p.SHA
}

// A GMCP+ game's packages are subscribed to what their package asks for. The world's host is
// localhost and the game listens on 127.0.0.1 only, so ::1 is refused first where it is tried.
func TestGplusSubscribesShipData(t *testing.T) {
	archive, sha := shipPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "ship", Host: "localhost", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "subscribe", func() bool {
		for _, q := range e.PendingPackageConsents() {
			_ = e.AnswerPackageConsent(q.ID, true)
		}
		return strings.Contains(strings.Join(g.messages("GNext.Subscribe"), " "), "Space.Power")
	})
	if all := strings.Join(g.messages("GNext.Subscribe"), " "); !strings.Contains(all, "Space.Ship.Status") || r.has("no data for") {
		t.Fatalf("subscribed %s\n%s", all, r.dump())
	}
}
