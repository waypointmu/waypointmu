// SPDX-License-Identifier: GPL-3.0-or-later

package abi

// A Contract is a language-neutral scenario every engine's own implementation of a Native entry
// must satisfy (inputs, expected results and effects), so equivalence is tested, not claimed. Test
// names the Go test that runs it: "TestContractScenarios" is the scenario file of the same name
// (abi/testdata/contracts/<name>.json, run by TestContractScenariosJS and TestContractScenariosLua in
// lang/lua and TestContractScenariosClient in lang/js); any other name is a test of its own whose
// source names every path it covers. "" means described only, which the guard refuses for a contract an entry names.
type Contract struct {
	Name     string
	Scenario string
	Test     string
}

// Contracts are the scenarios, by area.
var Contracts = []Contract{
	{"gfx-sketch", "The same drawing calls in the same order present byte-identical frames in JS and Lua.", "TestGfxLuaAndJSPresentIdenticalFrames"},
	{"ui-raw", "A primitive of ui/wm/raw.go gives the same result through either engine's RawHost (the Go code is shared).", "TestContractScenarios"},
	{"json", "JSON reads and writes the same text in both engines: key order, [] against {}, numbers and errors.", "TestContractScenarios"},
	{"ui-el", "Elements created, set, bound and queried through wpmu.ui.el give the same tree and values in both engines.", "TestContractScenarios"},
	{"ui-target", "Items on windows and regions: the same address grammar, limits and permissions in both engines.", "TestContractScenarios"},
	{"slots", "Shell slot entries: the same specs, limits and errors.", "TestContractScenarios"},
	{"menu", "Menu items and sections add, update, list and remove the same way.", "TestContractScenarios"},
	{"dialog", "Dialogs prompt and deliver the same values and cancellations.", "TestContractScenarios"},
	{"screen", "Screens register, show and post the same events.", "TestContractScenarios"},
	{"exec", "The exec allowlist allows and refuses the same programs (client-level only).", "TestContractScenarios"},
	{"sessions", "Session calls reach the same host and answer the same.", "TestContractScenarios"},
	{"worlds-fields", "World fields register, read and write the same values (client-level only).", "TestContractScenarios"},
	{"items", "The item tree: add, get, find, enable, remove behave the same for the same inputs.", ""},
	{"scripts", "Triggers, timers, events and line edits fire in the same order with the same arguments.", "TestContractScenarios"},
	{"protocols", "GMCP subscriptions deliver the same messages.", "TestContractScenarios"},
	{"pkg", "Package settings read, write and notify the same.", "TestContractScenarios"},
	{"io", "Files, stores, requests and media give the same results.", "TestContractScenarios"},
	{"worlds", "The world list: names, ids and groups, for client-level extensions only.", "TestContractScenarios"},
	{"arrangement", "Window arrangements saved by builds before API 41 (client-level import).", "TestContractScenarios"},
	{"dom", "A dom document is made and worked on the same way (the tree is the shared Go code).", "TestContractScenarios"},
	{"misc", "Calls without an area of their own answer the same.", "TestContractScenarios"},
}

// ContractName is the contract an entry answers to: the one it names, else the one its path implies (contractOf).
func (e *Entry) ContractName() string {
	if e.Contract != "" {
		return e.Contract
	}
	return contractOf(e.Path)
}

// NeedsContract reports whether the entry is one whose implementation each engine has to bring
// itself (Native, Adapter) or that only some engines bind (ClientOnly): its contract needs an automated test.
func (e *Entry) NeedsContract() bool {
	t := e.TierOf()
	return t == Native || t == Adapter || e.ClientOnly
}

// HasLuaTwin reports whether Lua binds the entry (the contract tests then run it in Lua too).
func (e *Entry) HasLuaTwin() bool { return !e.ClientOnly && e.NoLua == "" }

// ContractByName finds a contract.
func ContractByName(name string) (Contract, bool) {
	for _, c := range Contracts {
		if c.Name == name {
			return c, true
		}
	}
	return Contract{}, false
}
