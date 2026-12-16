// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArrangementRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "w.json")
	now := time.Now()
	in := `{"edges":{"right":{"depth":{"frac":0.3},"slots":[{"fr":1,"tabs":["a","b"],"shown":"b"}]}},"widgets":{"regions":["left"]}}`
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(in), now); err != nil {
		t.Fatal(err)
	}
	out, err := ReadArrangement(nil, path, "", "gui")
	if err != nil || !strings.Contains(string(out), `"tabs":["a","b"]`) || !strings.Contains(string(out), `"regions"`) {
		t.Fatalf("%s %v", out, err)
	}
	if other, _ := ReadArrangement(nil, path, "", "tui"); strings.Contains(string(other), "tabs") {
		t.Fatalf("the other front's changed: %s", other)
	}
	for _, bad := range []string{`null`, `3`, `{"edges":{"middle":{}}}`} {
		if SetArrangement(nil, path, "w", "", "gui", []byte(bad), now) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if err := SetArrangement(nil, path, "w", "", "gui", []byte(`{}`), now); err != nil {
		t.Fatal(err)
	}
	if out, _ := ReadArrangement(nil, path, "", "gui"); string(out) != "{}" {
		t.Fatalf("not emptied: %s", out)
	}
}
