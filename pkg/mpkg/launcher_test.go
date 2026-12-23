// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLauncher(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mudpackage.json"), []byte(`{"launcher":[
 {"id":"a","label":"Layouts...","command":"/favlayouts","icon":"layout","order":5},
 {"id":"a","label":"dup","command":"/x"},
 {"id":"b","label":"","command":"/x"},
 {"id":"c","label":"Bad icon","command":"/x","icon":"Not A Token"},
 {"id":"d","label":"Settings","command":"settings","group":"App"}]}`), 0o644)
	got := ReadLauncher(dir)
	if len(got) != 2 || got[0].ID != "a" || *got[0].Order != 5 || got[1].ID != "d" || got[1].Command != "settings" {
		t.Fatalf("got %+v", got)
	}
	if ReadLauncher(t.TempDir()) != nil || ReadLauncher("") != nil {
		t.Fatal("a folder with no manifest declares nothing")
	}
}
