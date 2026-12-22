// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Contract scenarios: the language-neutral test format. A scenario file (testdata/contracts/<contract>.json)
// holds cases; a case is a list of steps (an ABI call with arguments, or a host operation such as
// advancing the clock) and what each must give. The same file is run by every engine that has the
// capability (package abitest renders a step into JS or Lua and compares the result), so "the
// two engines agree" is a test, not a claim.

//go:embed testdata/contracts/*.json
var contractFiles embed.FS

// ScenarioFile is the content of one scenario file.
type ScenarioFile struct {
	Contract string `json:"contract"`
	Cases    []Case `json:"cases"`
}

// Case is a sequence of steps run in one fresh engine.
type Case struct {
	Name string `json:"name"`
	// Engines that run it: nil means both "js" and "lua"; ["js"] is for ClientOnly and JS-only calls.
	Engines []string `json:"engines,omitempty"`
	// Rig names what the host must provide ("client", "wm", "menus", ...); each test package knows its tags.
	Rig   []string `json:"rig,omitempty"`
	Steps []Step   `json:"steps"`
}

// Runs reports whether the case runs in the engine.
func (c Case) Runs(engine string) bool {
	if len(c.Engines) == 0 {
		return true
	}
	for _, e := range c.Engines {
		if e == engine {
			return true
		}
	}
	return false
}

// HasRig reports whether the case asks for the rig tag.
func (c Case) HasRig(tag string) bool {
	for _, r := range c.Rig {
		if r == tag {
			return true
		}
	}
	return false
}

// Step is either a call (Call set) or a host operation (Host set) or a check of recorded callbacks (Calls set).
type Step struct {
	// Call is an ABI path under wpmu ("ui.menu.add"). Args is a JSON array; an argument may be
	// {"$fn":"name"} (a script function that records its invocations), {"$ref":"name"} (a value an
	// earlier step saved) or {"$ref":"name","path":"a.b"}.
	Call string `json:"call,omitempty"`
	Args []any  `json:"args,omitempty"`
	// Save stores the result (or its dotted SavePath) under a name for later $ref arguments.
	Save     string  `json:"save,omitempty"`
	SavePath string  `json:"savePath,omitempty"`
	Expect   *Expect `json:"expect,omitempty"`
	// Later: the call finishes after a later host step (a sleep, a request); its result is checked at the end of the case.
	Later bool `json:"later,omitempty"`
	// Bare runs a Lua call without pcall (a call that waits, like wpmu.sleep, cannot run under it); an error then fails the case.
	Bare bool `json:"bare,omitempty"`
	// Lua overrides the step for Lua (a deliberate difference: another call name, arguments or result).
	Lua *Step `json:"lua,omitempty"`
	// JS overrides the step for JS.
	JS *Step `json:"js,omitempty"`
	// Host is a host operation: "advance" (Ms), "line" (Text), "settle", or a rig-specific one.
	Host string         `json:"host,omitempty"`
	Ms   int            `json:"ms,omitempty"`
	Text string         `json:"text,omitempty"`
	Data map[string]any `json:"data,omitempty"`
	// Calls checks the invocations the function named so far recorded: Equals is the list of argument lists.
	Calls  string `json:"calls,omitempty"`
	Equals []any  `json:"equals,omitempty"`
	// CallsHave is Equals read as "contains" (see Expect.Has): the recorded argument lists, element by element.
	CallsHave []any `json:"callsHave,omitempty"`
	// Count checks only how many times the function was called.
	Count *int `json:"count,omitempty"`
	// Only restricts the step to these engines ("js", "lua").
	Only []string `json:"only,omitempty"`
	// Note says why (documentation of the case).
	Note string `json:"note,omitempty"`
}

// Expect is what a call must give. Exactly one field is normally set.
type Expect struct {
	// Ok: the result equals this JSON value (null members dropped, [] equals {}); Done: no result (JS undefined, Lua true or nothing).
	Ok   any  `json:"ok,omitempty"`
	Null bool `json:"null,omitempty"`
	Done bool `json:"done,omitempty"`
	// Has: the result contains this value (objects: every key listed matches, arrays: same length, element by element).
	Has any `json:"has,omitempty"`
	// Type: "string", "number", "boolean", "object", "array" or "null".
	Type string `json:"type,omitempty"`
	// Len: the length of the array, string or number of keys.
	Len *int `json:"len,omitempty"`
	// Err: the call fails and its message contains this text (case-insensitive); true: any failure.
	Err any `json:"err,omitempty"`
}

// Scenarios are the cases of one contract (nil when it has no file).
func Scenarios(contract string) []Case {
	b, err := contractFiles.ReadFile(path.Join("testdata/contracts", contract+".json"))
	if err != nil {
		return nil
	}
	var f ScenarioFile
	if err := json.Unmarshal(b, &f); err != nil {
		panic(fmt.Sprintf("abi: scenario file %s: %v", contract, err))
	}
	return f.Cases
}

// ScenarioContracts are the contracts that have a scenario file.
func ScenarioContracts() []string {
	es, _ := contractFiles.ReadDir("testdata/contracts")
	var out []string
	for _, e := range es {
		out = append(out, strings.TrimSuffix(e.Name(), ".json"))
	}
	sort.Strings(out)
	return out
}

// CoveredPaths are the ABI paths the scenarios of contract call, per engine ("js" or "lua").
func CoveredPaths(contract string) map[string]map[string]bool {
	out := map[string]map[string]bool{"js": {}, "lua": {}}
	for _, c := range Scenarios(contract) {
		for _, s := range c.Steps {
			if s.Call == "" {
				continue
			}
			for _, eng := range []string{"js", "lua"} {
				if c.Runs(eng) {
					p := s.Call
					if o := s.override(eng); o != nil && o.Call != "" {
						p = s.Call // the table path stays the key; the override only renames the call
					}
					out[eng][p] = true
				}
			}
		}
	}
	return out
}

func (s Step) override(engine string) *Step {
	if engine == "lua" {
		return s.Lua
	}
	return s.JS
}

// For is the step as engine runs it (the override's fields win over the step's).
func (s Step) For(engine string) Step {
	o := s.override(engine)
	if o == nil {
		return s
	}
	r := s
	if o.Call != "" {
		r.Call = o.Call
	}
	if o.Args != nil {
		r.Args = o.Args
	}
	if o.Expect != nil {
		r.Expect = o.Expect
	}
	if o.Equals != nil {
		r.Equals = o.Equals
	}
	if o.CallsHave != nil {
		r.CallsHave = o.CallsHave
	}
	if o.Later {
		r.Later = true
	}
	if o.Bare {
		r.Bare = true
	}
	if o.Later {
		r.Later = true
	}
	if o.Save != "" {
		r.Save = o.Save
	}
	if o.SavePath != "" {
		r.SavePath = o.SavePath
	}
	return r
}
