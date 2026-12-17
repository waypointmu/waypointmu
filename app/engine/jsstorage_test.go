// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// localStorage and wpmu.store reach the package's storage in the shared data folder
// (<data>/js-storage, per world) and survive a restart of the engine.
func TestJSStorageWiredAndKept(t *testing.T) {
	g := newMultiGame(t, "Hi\r\n")
	home := t.TempDir()
	start := func() (*Engine, *recorder) {
		r := &recorder{}
		e, err := New(Options{Emit: r, Version: "test", Home: home, NoRC: true})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		if _, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port()}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "connected", func() bool { return r.has("% Connected") })
		return e, r
	}
	e, r := start()
	e.Head().SendLine("w", `/js localStorage.setItem("k", "kept"); wpmu.store.set("s", {n: 7}).then(() => wpmu.log.info("stored " + localStorage.getItem("k")), e => wpmu.log.info("failed " + e))`)
	eventually(t, r, "stored", func() bool { return r.has("stored kept") })
	e.Close()
	if _, err := os.Stat(filepath.Join(e.data, "js-storage", "w")); err != nil {
		t.Fatal(err)
	}

	e2, r2 := start()
	t.Cleanup(e2.Close)
	e2.Head().SendLine("w", `/js wpmu.store.get("s").then(v => wpmu.log.info("again " + localStorage.getItem("k") + " " + v.n))`)
	eventually(t, r2, "kept", func() bool { return r2.has("again kept 7") })
}
