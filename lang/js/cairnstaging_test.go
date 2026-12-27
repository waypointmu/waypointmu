//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// With $WPMU_STAGING set to the rehearsal folder, the staged cairn-js loads in the engine as a
// declared library and makes a window.
func TestStagingCairnLoads(t *testing.T) {
	dir := os.Getenv("WPMU_STAGING")
	if dir == "" {
		t.Skip("set WPMU_STAGING to the rehearsal folder")
	}
	t.Setenv("WPMU_REPOSITORY", filepath.Join(dir, "repo"))
	t.Setenv("WPMU_REPOSITORY_ROOT", filepath.Join(dir, "test-keys", "root-1.json"))
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	g := newUIRig(t)
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), Asker: yesAsker{}, JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	m.Install(mpkg.Request{World: "w", Arg: stdtest.File(t, key, "c.mudcpk",
		`{"format":1,"id":"dev/me/usescairn","kind":"world","version":"1.0.0","title":"C","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":">=0.0.0","sandbox":"enforced"}],
		"entries":[{"lang":"js","file":"main.js","priority":1,"libraries":[{"id":"cairn","version":"^0.9"}]}]}`,
		map[string]string{"main.js": `import * as cairn from "cairn"; export function start() { cairn.wm.window({ id: "cw", title: "C" }, cairn.Stack({}, cairn.Label({ text: "hello" }))); wpmu.events.raise("started", typeof cairn.Label, Object.keys(cairn).length); }`})},
		func(msg string, err error) {
			if err != nil {
				t.Fatal(msg, err)
			}
		})
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("started")
	if !ok || r.args[0] != "function" {
		st, why := m.ActivationState("w", "dev/me/usescairn")
		t.Fatalf("%s %s\n%s", st, why, strings.Join(g.logs, "\n"))
	}
	t.Logf("cairn loaded with %v exports", r.args[1])
	if !slices.ContainsFunc(g.wms["w"].Windows(""), func(w *wm.Window) bool { return w.Spec.ID == "cw" }) {
		t.Fatalf("no window:\n%s", strings.Join(g.logs, "\n"))
	}
}
