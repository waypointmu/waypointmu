// SPDX-License-Identifier: GPL-3.0-or-later

package abi

// A Contract is a language-neutral scenario every engine's own implementation of a Native entry
// must satisfy (inputs, expected results and effects), so equivalence is tested, not claimed. Test
// names the Go test that runs it in both engines; "" means the scenario is described but not yet
// automated (the guard counts those; the number only goes down).
type Contract struct {
	Name     string
	Scenario string
	Test     string
}

// Contracts are the scenarios, by area.
var Contracts = []Contract{
	{"gfx-sketch", "The same drawing calls in the same order present byte-identical frames in JS and Lua.", "TestGfxLuaAndJSPresentIdenticalFrames"},
	{"ui-raw", "A primitive of ui/wm/raw.go gives the same result through either engine's RawHost (the Go code is shared).", ""},
	{"ui-el", "Elements created, set, bound and queried through wpmu.ui.el give the same tree and values in both engines.", ""},
	{"ui-target", "Items on windows and regions: the same address grammar, limits and permissions in both engines.", ""},
	{"slots", "Shell slot entries: the same specs, limits and errors.", "TestSlotSpecParityWithJS"},
	{"menu", "Menu items and sections add, update, list and remove the same way.", ""},
	{"dialog", "Dialogs prompt and deliver the same values and cancellations.", ""},
	{"screen", "Screens register, show and post the same events.", ""},
	{"exec", "The exec allowlist allows and refuses the same programs (client-level only).", ""},
	{"sessions", "Session calls reach the same host and answer the same.", ""},
	{"worlds-fields", "World fields register, read and write the same values (client-level only).", ""},
	{"items", "The item tree: add, get, find, enable, remove behave the same for the same inputs.", ""},
	{"scripts", "Triggers, timers, events and line edits fire in the same order with the same arguments.", ""},
	{"protocols", "GMCP subscriptions deliver the same messages.", ""},
	{"pkg", "Package settings read, write and notify the same.", ""},
	{"io", "Files, stores, requests and media give the same results.", ""},
	{"worlds", "The world list: names, ids and groups, for client-level extensions only.", ""},
	{"arrangement", "Window arrangements saved by builds before API 41 (client-level import).", ""},
	{"misc", "Calls without an area of their own answer the same.", ""},
}

// ContractByName finds a contract.
func ContractByName(name string) (Contract, bool) {
	for _, c := range Contracts {
		if c.Name == name {
			return c, true
		}
	}
	return Contract{}, false
}
