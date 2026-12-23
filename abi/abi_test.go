// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the generated files in testdata/")

func TestTableIsWellFormed(t *testing.T) {
	es := Table()
	if len(es) < 9 {
		t.Fatalf("only %d entries", len(es))
	}
	seen := map[string]bool{}
	for _, e := range es {
		if seen[e.Path] {
			t.Errorf("duplicate %s", e.Path)
		}
		seen[e.Path] = true
		if e.TierOf() == Legacy || e.TierOf() == Native {
			continue
		}
		if (e.Doc == "" || e.PermDoc == "") && e.TierOf() != Adapter {
			t.Errorf("%s: a description and a permission line are required", e.Path)
		}
		if e.Kind != Sync && e.Kind != Async && e.Kind != Stub {
			t.Errorf("%s: kind %q", e.Path, e.Kind)
		}
		for _, p := range e.Params {
			if p.Name == "" || p.Type == "" {
				t.Errorf("%s: a parameter needs a name and a type", e.Path)
			}
		}
	}
	if !sort.SliceIsSorted(es, func(i, j int) bool { return es[i].Path < es[j].Path }) {
		t.Error("Table() is not sorted")
	}
}

// The table (migrated entries and the legacy list) is exactly the JS API golden: the complete list of the API.
func TestTableEqualsGolden(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "lang", "js", "testdata", "api.golden"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && (f[0] == "sync" || f[0] == "async" || f[0] == "stub") {
			want[l] = true
		}
	}
	have := map[string]bool{}
	for _, s := range Shapes() {
		have[s] = true
	}
	for s := range want {
		if !have[s] {
			t.Errorf("golden entry not in the table: %s", s)
		}
	}
	for s := range have {
		if !want[s] {
			t.Errorf("table entry not in the golden: %s", s)
		}
	}
}

// Every shape line is in the JS API golden (the golden is generated from the same entries at run
// time; this catches a table whose shape the golden has not seen: bump the API version, update).
func TestShapesAreInTheGolden(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "lang", "js", "testdata", "api.golden"))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		have[l] = true
	}
	for _, s := range Shapes() {
		if !have[s] {
			t.Errorf("golden has no line %q", s)
		}
	}
}

// The generated declarations are valid TypeScript (checked with tsc where it is installed).
func TestGeneratedDTSTypeChecks(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		t.Skip("tsc is not installed")
	}
	out, err := exec.Command(tsc, "--noEmit", "--strict", "--target", "es2020", filepath.Join("testdata", "wpmu-abi.d.ts")).CombinedOutput()
	if err != nil {
		t.Fatalf("tsc: %v\n%s", err, out)
	}
}

func TestGeneratedFilesAreCurrent(t *testing.T) {
	for name, got := range map[string]string{"wpmu-abi.d.ts": DTS(), "wpmu-abi.lua": LuaAnnotations()} {
		p := filepath.Join("testdata", name)
		if *update {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(p)
		if err != nil || string(want) != got {
			t.Errorf("%s is out of date: go test ./abi -update", p)
		}
	}
}

// A Native entry names a contract that exists and records both languages' forms (or why Lua has none).
func TestNativeEntriesHaveContractsAndForms(t *testing.T) {
	pending := map[string]bool{}
	for _, e := range Table() {
		if e.TierOf() != Native {
			continue
		}
		c, ok := ContractByName(e.Contract)
		if !ok {
			t.Errorf("%s: contract %q does not exist", e.Path, e.Contract)
		}
		if c.Test == "" {
			pending[e.Contract] = true
		}
		if e.Why == "" || e.Forms["js"] == "" {
			t.Errorf("%s: a Native entry records its reason and its JS form", e.Path)
		}
		if e.Forms["lua"] == "" && e.NoLua == "" {
			t.Errorf("%s: a Native entry records its Lua form or why Lua has none", e.Path)
		}
	}
	t.Logf("contracts without an automated test yet: %d of %d", len(pending), len(Contracts))
}

// Every entry that needs an engine-side shape (a Shaped or Adapter entry, a handle, a callback) is in a family.
func TestShapedEntriesAreInAFamily(t *testing.T) {
	for _, e := range Table() {
		if (e.TierOf() == Shaped || e.TierOf() == Adapter) && FamilyOf(e) == FamPlain {
			t.Errorf("%s: a %s entry with no family (set Entry.Family)", e.Path, e.TierOf())
		}
	}
	t.Logf("families: %v", FamilyCounts())
}
