// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	glua "github.com/yuin/gopher-lua"
)

var update = flag.Bool("update", false, "rewrite the golden files (spec results, the inventory doc)")

// phase1Specs are Mudlet's spec files that cover phase-1 behaviour (output, triggers, aliases,
// timers, events, GMCP, files, the pure-Lua utilities those rest on). The others need UI,
// mapper, database or other later work; they run too, and their results are recorded.
var phase1Specs = map[string]bool{
	"Alias_spec.lua": true, "Trigger_spec.lua": true, "GMCP_spec.lua": true, "MudletBusted_spec.lua": true,
	"Miscallaneous_spec.lua": true, "StringUtils_spec.lua": true, "TableUtils_spec.lua": true,
	"DateTime_spec.lua": true, "DebugTools_spec.lua": true, "IDManager_spec.lua": true, "Other_spec.lua": true,
	"Regex_spec.lua": true, "InsertTextNewline_spec.lua": true, "GUIUtils_spec.lua": true,
}

// phase2Specs cover phase-2 behaviour: Mudlet's windows, labels, miniconsoles and Geyser.
var phase2Specs = map[string]bool{
	"UI_spec.lua": true, "GeyserLabel_spec.lua": true, "GeyserButton_spec.lua": true,
	"GeyserAdjustableContainer_spec.lua": true, "GeyserStyleSheet_spec.lua": true, "TextEdit_spec.lua": true,
	"TBufferOSC_spec.lua": true,
}

type specResult struct {
	file, name, status, err string
}

// preloadBusted registers luassert and say (testdata/busted) in package.preload.
func preloadBusted(t *testing.T, rt *lua.Runtime, m *Layer) {
	L := m.L
	if err := L.CallByParam(glua.P{Fn: L.NewFunction(glua.OpenDebug), NRet: 1, Protect: true}); err != nil {
		t.Fatal(err)
	}
	// luassert needs the rest of the debug library (getmetatable, setmetatable, ...); the
	// layer's own getinfo/traceback stay.
	full := L.Get(-1).(*glua.LTable)
	L.Pop(1)
	own := m.env.RawGetString("debug").(*glua.LTable)
	full.ForEach(func(k, v glua.LValue) {
		if own.RawGet(k) == glua.LNil {
			own.RawSet(k, v)
		}
	})
	pre := L.GetField(L.GetField(m.env, "package"), "preload").(*glua.LTable)
	root := "testdata/busted"
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".lua") {
			return err
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(p), root+"/"), ".lua")
		rel = strings.TrimSuffix(rel, "/init")
		mod := strings.ReplaceAll(rel, "/", ".")
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fn, err := lua.Load(L, strings.NewReader(string(src)), "@"+p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		fn.Env = m.env
		pre.RawSetString(mod, fn)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func runSpecFile(t *testing.T, file string) []specResult {
	rt, m, h := newTestLayer(t)
	preloadBusted(t, rt, m)
	runner, err := os.ReadFile("testdata/runner.lua")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Run(m.env, "runner", "@runner.lua", string(runner)); err != nil {
		t.Fatalf("runner: %v", err)
	}
	path := filepath.Join(testLib, "tests", file)
	if filepath.IsAbs(file) {
		path = file
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fn, ok := m.env.RawGetString("__runSpec").(*glua.LFunction)
	if !ok {
		t.Fatal("runner did not define __runSpec")
	}
	ret, err := rt.Call(lua.CallLoad, "spec", "w", fn, glua.LString(src), glua.LString("@tests/"+file))
	if err != nil {
		return []specResult{{file: file, name: "(runner)", status: "error", err: err.Error()}}
	}
	_ = h
	var out []specResult
	if tb, ok := ret.(*glua.LTable); ok {
		tb.ForEach(func(_, v glua.LValue) {
			r := v.(*glua.LTable)
			res := specResult{file: file, name: r.RawGetString("name").String(), status: r.RawGetString("status").String()}
			if e := r.RawGetString("err"); e != glua.LNil {
				res.err = e.String()
			}
			out = append(out, res)
		})
	}
	return out
}

// TestSpecs runs Mudlet's own specs (testdata/mudlet-lua/tests, unmodified) against the vendored
// library on our wrappers. The per-test outcome is a golden file (testdata/spec-results.txt):
// any change, better or worse, fails until it is reviewed and recorded with -update.
func TestSpecs(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(testLib, "tests", "*_spec.lua"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	var all []specResult
	for _, f := range files {
		all = append(all, runSpecFile(t, filepath.Base(f))...)
	}
	type tally struct{ pass, fail, pending int }
	per := map[string]*tally{}
	var p1, p2, rest tally
	var b strings.Builder
	for _, r := range all {
		tl := per[r.file]
		if tl == nil {
			tl = &tally{}
			per[r.file] = tl
		}
		agg := &rest
		if phase1Specs[r.file] {
			agg = &p1
		} else if phase2Specs[r.file] {
			agg = &p2
		}
		switch r.status {
		case "pass":
			tl.pass++
			agg.pass++
		case "pending":
			tl.pending++
			agg.pending++
		default:
			tl.fail++
			agg.fail++
		}
		name := strings.ReplaceAll(r.name, "\n", " ")
		fmt.Fprintf(&b, "%s\t%s\t%s\n", r.status, r.file, name)
	}
	var names []string
	for f := range per {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		tl := per[f]
		mark := ""
		if phase1Specs[f] {
			mark = " (phase 1)"
		} else if phase2Specs[f] {
			mark = " (phase 2)"
		}
		t.Logf("%-34s pass %3d  fail %3d  pending %2d%s", f, tl.pass, tl.fail, tl.pending, mark)
	}
	t.Logf("phase-1 specs: pass %d, fail %d, pending %d; phase-2 specs: pass %d, fail %d, pending %d; other specs: pass %d, fail %d, pending %d",
		p1.pass, p1.fail, p1.pending, p2.pass, p2.fail, p2.pending, rest.pass, rest.fail, rest.pending)
	if testing.Verbose() {
		for _, r := range all {
			if r.status != "pass" && r.status != "pending" && (phase1Specs[r.file] || phase2Specs[r.file]) {
				t.Logf("FAIL %s: %s\n    %s", r.file, r.name, firstLines(r.err, 3))
			}
		}
	}
	golden := "testdata/spec-results.txt"
	if *update {
		if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to record)", err)
	}
	if string(want) != b.String() {
		t.Errorf("spec results differ from %s:\n%s", golden, diffLines(string(want), b.String()))
	}
}

func firstLines(s string, n int) string {
	ls := strings.Split(s, "\n")
	if len(ls) > n {
		ls = ls[:n]
	}
	return strings.Join(ls, "\n    ")
}

func diffLines(a, b string) string {
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	in := func(xs []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range xs {
			m[x] = true
		}
		return m
	}
	ia, ib := in(as), in(bs)
	var out strings.Builder
	for _, x := range as {
		if !ib[x] {
			out.WriteString("- " + x + "\n")
		}
	}
	for _, x := range bs {
		if !ia[x] {
			out.WriteString("+ " + x + "\n")
		}
	}
	return out.String()
}
