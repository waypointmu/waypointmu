//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// An installed JavaScript package is started by its activation in a session: the package manager
// loads it through the world's JavaScript target (mpkg.Options.JS), its realm gets the manifest's
// <subscribe> list and the session's GNext client, and start(gnext) runs with gnext.package.id and
// gnext.world set; gnext.subscribe to the declared package is accepted.
func TestInstalledJSPackageStartsInSession(t *testing.T) {
	g := newRig(t, nil)
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: &gnTx{}})
	gc := gnext.New(gm, gnext.Options{Clock: g.clk})
	g.rs.o.GNext = gc
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := gm.Feed("w", []byte(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)); err != nil {
		t.Fatal(err)
	}

	const src = `export function start(gnext) {
  let sub = "ok";
  try { gnext.subscribe("Space.Contacts"); } catch (e) { sub = String(e.message); }
  wpmu.events.raise("started", gnext.package.id, gnext.world, sub);
}`
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), JS: func(w string) mpkg.Target { return g.rs.PackageTarget(w) }})
	if _, err := m.Library().Add(mpkg.NewCopy{ID: "contacts", Kind: mpkg.KindWPK, Version: mpkg.LibVersion{Version: "1", SHA256: "aa",
		Lang: "js", Entry: "main.js", Subscribe: []string{"Space.Contacts"}},
		Fill: func(d string) error {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, "main.js"), []byte(src), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}

	var msg string
	var aerr error
	done := false
	m.Activate("w", "contacts", mpkg.ActivateOptions{}, func(s string, err error) { msg, aerr, done = s, err, true })
	g.loop.RunUntilIdle()
	if !done || aerr != nil {
		t.Fatalf("activate: done=%v err=%v msg=%q logs %v", done, aerr, msg, g.logs)
	}
	if strings.Contains(msg, "waits") || strings.Contains(msg, "no JavaScript") {
		t.Fatalf("package did not load: %q; logs %v", msg, g.logs)
	}
	r, ok := g.bus.find("started")
	if !ok {
		t.Fatalf("start did not run; msg %q logs %v", msg, g.logs)
	}
	if r.args[0] != "contacts" || r.args[1] != "w" {
		t.Fatalf("start(gnext) saw package %v world %v", r.args[0], r.args[1])
	}
	if r.args[2] != "ok" {
		t.Fatalf("declared package refused: %v", r.args[2])
	}
}
