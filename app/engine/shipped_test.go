// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/pkg"
)

// The object editor comes with the client: the first start installs it, with no question and no
// network, and it stays installed across starts.
func TestShippedPackagesAreInstalled(t *testing.T) {
	// the releases there are signed for a root: without a built-in one nothing of them is trusted
	if len(pkg.DefaultRoots) == 0 {
		t.Skip("no root is built in yet (pkg/std.go)")
	}
	src, err := filepath.Glob("../../../packages/packages/*.mudcpk")
	if err != nil || len(src) == 0 {
		t.Skip("the package repository checkout is not beside this one")
	}
	libs := t.TempDir()
	for _, f := range src {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(libs, filepath.Base(f)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WPMU_SHIPPED", libs)
	home, data := t.TempDir(), t.TempDir()
	start := func() {
		r := &recorder{}
		// a release number: cairn-gtf targets clients from 0.4.7
		e, err := New(Options{Emit: r, Version: "0.5.0", Home: home, DataDir: data, NoRC: true})
		if err != nil {
			t.Fatal(err)
		}
		e.Start()
		defer e.Close()
		// the libraries are in place before anything asks for them: nothing is left to download
		miss := e.missingNeeds()
		if !slices.ContainsFunc(src, func(f string) bool { return strings.HasPrefix(filepath.Base(f), "cairn-gtf-") }) {
			miss = slices.DeleteFunc(miss, func(n pkg.Need) bool { return n.ID == "cairn-gtf" }) // not published yet
		}
		if len(miss) != 0 {
			t.Fatalf("a start with the libraries shipped still misses %v", miss)
		}
		for range 100 {
			found := false
			_ = e.Do(func() {
				for _, it := range e.pkgManager().LibraryItems() {
					found = found || it.ID == "c/waypointmu/object-editor-client"
				}
			})
			if found {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the shipped object editor was not installed")
	}
	start()
	start() // and it stays installed
}
