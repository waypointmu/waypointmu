// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A quick connection's arrangement is filed by the game's address, and saving the connection as a
// world takes it along.
func TestGplusSaveQuickConnectionKeepsArrangement(t *testing.T) {
	archive, sha := hudPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	info, err := e.Connect(WorldSpec{Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the package", func() bool {
		for _, q := range e.PendingPackageConsents() {
			_ = e.AnswerPackageConsent(q.ID, true)
		}
		return len(g.messages("GNext.Package.State")) > 0
	})
	e.Exec(info.ID, "/widget view widgets")
	if err := e.SetSessionWorld(info.ID, "w1", "", "My Game"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(e.DataDir(), "My_Game.gndata.json"))
	if err != nil || !strings.Contains(string(b), "widgets") {
		t.Fatalf("%s %v\n%s", b, err, r.dump())
	}
}
