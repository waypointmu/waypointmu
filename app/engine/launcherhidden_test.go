// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"reflect"
	"testing"

	"github.com/waypointmu/waypointmu/ledger"
)

// The hidden launcher ids round-trip through state.json's gui section, trimmed, de-duplicated and
// sorted; an empty list removes the key; wpmu's tui section is left alone.
func TestLauncherHiddenRoundTrip(t *testing.T) {
	dir := t.TempDir()
	e := &Engine{data: dir}
	if got := e.LauncherHidden(); len(got) != 0 {
		t.Fatalf("default %v", got)
	}
	if err := e.SetLauncherHidden([]string{" b/s/2 ", "a/s/1", "b/s/2", ""}); err != nil {
		t.Fatal(err)
	}
	want := []string{"a/s/1", "b/s/2"}
	if got := (&Engine{data: dir}).LauncherHidden(); !reflect.DeepEqual(got, want) {
		t.Fatalf("read back %v want %v", got, want)
	}
	if _, ok := ledger.Open(dir).Get(ledger.TUI, "launcher", "hidden"); ok {
		t.Fatal("wrote wpmu's section")
	}
	if err := e.SetLauncherHidden(nil); err != nil {
		t.Fatal(err)
	}
	if got := e.LauncherHidden(); len(got) != 0 {
		t.Fatalf("cleared %v", got)
	}
	if _, ok := ledger.Open(dir).Get(ledger.GUI, "launcher", "hidden"); ok {
		t.Fatal("key kept after clearing")
	}
	if err := (&Engine{}).SetLauncherHidden([]string{"dev/x/y/z"}); err != nil {
		t.Fatalf("no data folder: %v", err)
	}
}
