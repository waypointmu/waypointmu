// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadProfileOnlyNeedsTheGMCPFile(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readProfile(dir, ""); err == nil {
		t.Fatal("a missing file was accepted")
	}
	put("gmcp.json", `{"format":1,"kind":"gmcp","subscribe":["A.B"],"listen":["C.*"],"look":{"id":"x","title":"X"},"widgetDefs":"gone.json"}`)
	g, err := readProfile(dir, "gmcp.json")
	if err != nil || g.Look == nil || len(g.Subscribe) != 1 || len(g.Listen) != 1 {
		t.Fatal(g, err)
	}
	put("gmcp.json", `{`)
	if _, err := readProfile(dir, "gmcp.json"); err == nil {
		t.Fatal("a damaged file was accepted")
	}
}
