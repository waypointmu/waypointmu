// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"bufio"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

var update = flag.Bool("update", false, "rewrite testdata/api.golden (only together with a core.APIVersion bump)")

// TestAPIShapeGolden fails when the JS API's shape changes without core.APIVersion being bumped
// and the golden being updated: the bytecode cache and packages depend on the version.
func TestAPIShapeGolden(t *testing.T) {
	const golden = "testdata/api.golden"
	got := APIShape()
	want, err := os.ReadFile(golden)
	if err != nil && !*update {
		t.Fatal(err)
	}
	if string(want) == got {
		return
	}
	goldenVersion := ""
	if s := bufio.NewScanner(strings.NewReader(string(want))); s.Scan() {
		goldenVersion = s.Text()
	}
	bumped := goldenVersion != strings.SplitN(got, "\n", 2)[0]
	if *update {
		if !bumped && len(want) > 0 {
			t.Fatalf("the API shape changed but core.APIVersion is still %d: bump it, then run with -update", core.APIVersion)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !bumped {
		t.Fatalf("the JS API shape changed without bumping core.APIVersion (%d). Bump it, then run go test ./lang/js -run TestAPIShapeGolden -update.\n--- golden\n%s--- now\n%s", core.APIVersion, want, got)
	}
	t.Fatalf("core.APIVersion was bumped; refresh the golden with go test ./lang/js -run TestAPIShapeGolden -update")
}

// The prelude is generated from the table, so every entry is reachable from JavaScript.
func TestPreludeCoversTheTable(t *testing.T) {
	p := prelude()
	for _, e := range API {
		if !strings.Contains(p, `"`+e.Path+`"`) {
			t.Errorf("prelude misses %s", e.Path)
		}
		switch e.Kind {
		case Sync:
			if syncFns[e.Path] == nil {
				t.Errorf("no Go function for sync %s", e.Path)
			}
		case Async:
			if asyncFns[e.Path] == nil {
				t.Errorf("no Go function for async %s", e.Path)
			}
		}
	}
}
