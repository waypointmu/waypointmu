// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The contract guard. Every entry whose implementation each engine brings itself (Native,
// Adapter) or that only some engines bind (ClientOnly) names a contract (or has one by its path),
// and that contract is run by an automated test: a scenario file whose steps call the entry in
// every engine that binds it, or a test of its own that names the entry's method.

func readAll(t *testing.T, dir, glob string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("..", dir, glob))
	var b strings.Builder
	for _, f := range files {
		x, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(x)
	}
	return b.String()
}

func TestScenarioFilesAreNamedForContracts(t *testing.T) {
	for _, n := range ScenarioContracts() {
		if _, ok := ContractByName(n); !ok {
			t.Errorf("testdata/contracts/%s.json: no contract of that name in contracts.go", n)
		}
		if len(Scenarios(n)) == 0 {
			t.Errorf("testdata/contracts/%s.json has no cases", n)
		}
		for _, c := range Scenarios(n) {
			if len(c.Steps) == 0 {
				t.Errorf("%s/%s: no steps", n, c.Name)
			}
			for i, s := range c.Steps {
				if s.Call == "" && s.Host == "" && s.Calls == "" {
					t.Errorf("%s/%s step %d: a step needs call, host or calls", n, c.Name, i)
				}
				if s.Call != "" && s.Expect == nil && s.Lua == nil && s.JS == nil && s.Later {
					t.Errorf("%s/%s step %d: a call that finishes later says what it gives", n, c.Name, i)
				}
			}
		}
	}
}

func TestEveryContractCaseHasARunner(t *testing.T) {
	lua := readAll(t, "lang/lua", "contract_test.go")
	js := readAll(t, "lang/js", "contract_test.go")
	for _, n := range []string{"TestContractScenariosJS", "TestContractScenariosLua"} {
		if !strings.Contains(lua, "func "+n+"(") {
			t.Errorf("lang/lua/contract_test.go has no %s", n)
		}
	}
	if !strings.Contains(js, "func TestContractScenariosClient(") {
		t.Error("lang/js/contract_test.go has no TestContractScenariosClient")
	}
	// a case with a "client" rig runs in lang/js (the only runner with a client-level extension); the others in lang/lua
	for _, n := range ScenarioContracts() {
		for _, c := range Scenarios(n) {
			client := false
			for _, r := range c.Rig {
				client = client || strings.HasPrefix(r, "client")
			}
			if client && c.Runs("lua") && len(c.Engines) != 1 {
				t.Errorf("%s/%s: a client-level case is JS only (engines: [\"js\"])", n, c.Name)
			}
		}
	}
}

// Every native, adapter and client-only entry is covered by an automated contract test: a scenario step that calls it (in
// Lua too where Lua has a twin), or a named test that mentions its method.
func TestEveryNativeAdapterAndClientOnlyEntryHasAnAutomatedContract(t *testing.T) {
	covered := map[string]map[string]map[string]bool{}
	for _, n := range ScenarioContracts() {
		covered[n] = CoveredPaths(n)
	}
	gfxTests := readAll(t, "lang/lua", "gfx_parity_test.go") + readAll(t, "lang/js", "api_gfx_test.go")
	var missing []string
	for _, e := range Table() {
		if !e.NeedsContract() {
			continue
		}
		name := e.ContractName()
		c, ok := ContractByName(name)
		if !ok {
			t.Errorf("%s: contract %q does not exist", e.Path, name)
			continue
		}
		if c.Test == "" {
			t.Errorf("%s: contract %q has no automated test", e.Path, name)
			continue
		}
		if c.Test == "TestContractScenarios" {
			cov := covered[name]
			if cov == nil {
				t.Errorf("%s: contract %q names the scenarios but has no testdata/contracts/%s.json", e.Path, name, name)
				continue
			}
			if !cov["js"][e.Path] {
				missing = append(missing, e.Path+" (js)")
			}
			if e.HasLuaTwin() && !cov["lua"][e.Path] {
				missing = append(missing, e.Path+" (lua)")
			}
			continue
		}
		// a test of its own: it names the entry's method
		method := e.Path[strings.LastIndex(e.Path, ".")+1:]
		if !strings.Contains(gfxTests, method) {
			t.Errorf("%s: %s does not mention %q", e.Path, c.Test, method)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d entries have no contract scenario step: %s", len(missing), strings.Join(missing, ", "))
	}
}
