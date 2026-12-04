// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

var update = flag.Bool("update", false, "rewrite the golden files (spec results, the inventory doc)")

// specTimeout is how long one test (or one setup or teardown step) of a spec file may run before
// it is stopped and recorded as failed ($MUDLET_SPEC_TIMEOUT overrides, e.g. "5s"). A spec that
// waits on behaviour we stub must fail, not hang the suite.
const specTimeout = 30 * time.Second

// Areas of Mudlet's spec files (testdata/mudlet-lua/tests). The claimed areas are what the layer
// implements: their results must not regress. The others need work not done yet (the mapper, the
// database, protocols, media, networking, speech, Discord, spawn); they run too and their results
// are recorded, but they say nothing about the upgrade.
const (
	areaPhase1   = "phase 1"   // output, triggers, aliases, timers, events, GMCP, files, db (luasql), Lua utilities
	areaPhase2   = "phase 2"   // windows, consoles by name, wrapping, labels, Geyser
	areaPackages = "packages"  // permanent items, keys, buttons, packages, addon commands
	areaLater    = "not built" // mapper, MXP/MSP/telnet, networking, media, stt, Discord, spawn
)

var specAreas = map[string]string{}

func init() {
	set := func(area string, names ...string) {
		for _, n := range names {
			specAreas[n+"_spec.lua"] = area
		}
	}
	set(areaPhase1, "Alias", "Trigger", "GMCP", "MudletBusted", "Miscallaneous", "StringUtils", "TableUtils",
		"DateTime", "DebugTools", "IDManager", "Other", "Regex", "InsertTextNewline", "GUIUtils",
		"EnableDisableByName", "TempItemOrder", "TriggerFlood", "LuaGlobal", "LuaApiContracts", "MudletObjectsApi",
		"HostApi", "AFreshProfile", "CursorShapes", "ServerEncoding", "TBufferEncoding", "DB")
	set(areaPhase2, "UI", "GeyserLabel", "GeyserButton", "GeyserAdjustableContainer", "GeyserStyleSheet", "TextEdit",
		"TBufferOSC", "ConsoleClearByName", "ConsoleClipboardByName", "ConsoleCursorByName", "ConsoleCursorPastLineEnd",
		"ConsoleEdges", "ConsoleFontsByName", "ConsoleLinksByName", "ConsoleScrollByName", "ConsoleSelectionByName",
		"ConsoleWrap", "ConsoleWrapByName", "EmptyBufferOps", "BufferManipFuzz", "MainConsoleEcho", "SubConsoleEcho",
		"SubConsoleGeometry", "MoveCursorPastEnd", "ReversedSelection", "WrapIndentBounds", "WrapWidth", "ServerWrap",
		"GeyserColor", "GeyserCommandLine", "GeyserContainer", "GeyserGauge", "GeyserHBox", "GeyserVBox",
		"GeyserMiniConsole", "GeyserScrollBox", "GeyserTextEdit", "GeyserUserWindow", "GeyserWindow",
		"WindowGeometry", "WindowSize", "WindowVisible", "ParentWindowChildren", "CommandLine", "TextEditSelection")
	set(areaPackages, "KeyBinds", "Package", "Actions", "TreeIndex", "TreeLinkage", "AddonCommand")
}

// specArea is a spec file's area; files not listed (new in a later Mudlet) are "not built" until
// sorted.
func specArea(file string) string {
	if a, ok := specAreas[file]; ok {
		return a
	}
	return areaLater
}

// yesAsker consents to every package install (the spec harness).
type yesAsker struct{}

func (yesAsker) Confirm(_ mpkg.Consent, answer func(bool)) { answer(true) }

type specResult struct {
	file, name, status, err string
}

// preloadBusted registers luassert and say (testdata/busted) in package.preload.
func preloadBusted(t testing.TB, rt *lua.Runtime, m *Layer) {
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

func specTimeoutValue() time.Duration {
	if v := os.Getenv("MUDLET_SPEC_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return specTimeout
}

// runSpecFile runs one spec file in a fresh layer. The runner (testdata/runner.lua) loads the file
// and returns its steps; each step is its own call with its own wall-clock limit and memory budget,
// so a hung test fails alone and the rest of the file still runs. The file runs under the chunk
// name /mudlet-lua/tests/<file>, so a spec that finds its fixtures next to itself
// (debug.getinfo(1, "S").source) reads them, read-only, from the library folder.
func runSpecFile(t testing.TB, file string) []specResult {
	timeout := specTimeoutValue()
	loop := core.NewLoop(core.LoopOptions{})
	defer func() { _ = loop.Close() }()
	// The specs run against a package manager over a temporary data folder that says yes to
	// every install, and without the UI change rate: the harness's clock does not move, so every
	// change of a file would fall in one second.
	var pm *mpkg.Manager
	var target *Layer // the world's runtime, as a client gives the manager its layer
	layer := func(o *Options, home string) {
		pm = mpkg.NewManager(mpkg.Options{DataDir: t.TempDir(), MudletHome: func(string) string { return home },
			Asker: yesAsker{}, Output: func(string, string) {},
			Target: func(string) mpkg.Target {
				if target == nil {
					return nil
				}
				return target
			}})
		o.Packages = pm
		// Mudlet runs its specs in the "Mudlet self-test" profile (DebugTools.lua leaves errorc
		// global only there, for the specs to spy on)
		o.Profile = "Mudlet self-test"
		o.Limits = func() UILimits {
			l := UILimitsFrom(core.ScriptLimits{})
			l.Rate = math.MaxInt32
			// Mudlet's own specs read and set upvalues (debug.getupvalue, setupvalue): their test
			// profile has the reflection functions, so the harness turns lua_debug_reflection on
			l.DebugReflection = true
			return l
		}
	}
	port := ""
	if httpFixtureSpecs[filepath.Base(file)] {
		port = startHTTPFixture(t)
	}
	base := layer
	layer = func(o *Options, home string) {
		base(o, home)
		if port != "" {
			o.TestEnv = map[string]string{"MUDLET_TEST_HTTP_PORT": port}
		}
	}
	rt, m, h := newTestLayerWith(t, true, layer, func(o *lua.Options) {
		o.Watchdog = loop.Watchdog()
		lim := core.CallLimits{Hard: timeout}
		o.Limits = lua.Limits{Handler: lim, Alias: lim, Load: lim}
	})
	target = m
	h.net = newFakeNet(loop)
	preloadBusted(t, rt, m)
	runner, err := os.ReadFile("testdata/runner.lua")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Run(m.env, "runner", "@runner.lua", string(runner)); err != nil {
		t.Fatalf("runner: %v", err)
	}
	path := filepath.Join(testLib, "tests", file)
	chunk := "@" + libPrefix + "/tests/" + file
	if filepath.IsAbs(file) {
		path, chunk = file, "@tests/"+filepath.Base(file)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fail := func(name, msg string) []specResult {
		return []specResult{{file: file, name: name, status: "error", err: msg}}
	}
	planFn, _ := m.env.RawGetString("__planSpec").(*glua.LFunction)
	resFn, _ := m.env.RawGetString("__results").(*glua.LFunction)
	recFn, _ := m.env.RawGetString("__record").(*glua.LFunction)
	abortFn, _ := m.env.RawGetString("__abortTest").(*glua.LFunction)
	if planFn == nil || resFn == nil || recFn == nil || abortFn == nil {
		t.Fatal("runner did not define __planSpec, __results, __record and __abortTest")
	}
	ret, err := rt.Call(lua.CallLoad, "spec", "w", planFn, glua.LString(src), glua.LString(chunk))
	if err != nil {
		return fail("(runner)", err.Error())
	}
	steps, ok := ret.(*glua.LTable)
	if !ok {
		return fail("(runner)", "no steps")
	}
	n := steps.Len()
	for i := 1; i <= n; i++ {
		st := steps.RawGetInt(i).(*glua.LTable)
		fn := st.RawGetString("fn").(*glua.LFunction)
		name := st.RawGetString("name").String()
		_, err := rt.Call(lua.CallHandler, "spec", "w", fn)
		if err == nil {
			continue
		}
		msg := err.Error()
		if errors.Is(err, lua.ErrTimeout) {
			msg = fmt.Sprintf("timed out after %v (the harness stopped it)", timeout)
		}
		status := "error"
		if st.RawGetString("test") == glua.LTrue {
			status = "fail"
		}
		// a step stopped part way (a timeout, a limit no pcall catches) skipped its test's
		// after_each blocks and snapshot revert: run them, or what the test changed (a
		// before_each's replacement of a global, a stub) leaks into every test after it
		_, _ = rt.Call(lua.CallHandler, "spec", "w", abortFn)
		_, _ = rt.Call(lua.CallHandler, "spec", "w", recFn, glua.LString(name), glua.LString(status), glua.LString(msg))
	}
	ret, err = rt.Call(lua.CallHandler, "spec", "w", resFn)
	if err != nil {
		return fail("(runner results)", err.Error())
	}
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

// specFilter is $MUDLET_SPECS: comma-separated spec names or globs ("Alias", "Geyser*",
// "Console*ByName_spec.lua"); empty runs every file.
func specFilter() func(file string) bool {
	v := strings.TrimSpace(os.Getenv("MUDLET_SPECS"))
	if v == "" {
		return nil
	}
	var pats []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.HasSuffix(p, ".lua") {
			p += "_spec.lua"
		}
		pats = append(pats, p)
	}
	return func(file string) bool {
		for _, p := range pats {
			if ok, _ := filepath.Match(p, file); ok {
				return true
			}
		}
		return false
	}
}

// TestSpecs runs Mudlet's own specs (testdata/mudlet-lua/tests, unmodified) against the vendored
// library on our wrappers. The per-test outcome is a golden file (testdata/spec-results.txt):
// any change, better or worse, fails until it is reviewed and recorded with -update. With
// $MUDLET_SPECS set only those files run, and only their lines of the golden are compared (or
// rewritten with -update).
func TestSpecs(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(testLib, "tests", "*_spec.lua"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	keep := specFilter()
	var names []string
	for _, f := range files {
		if b := filepath.Base(f); keep == nil || keep(b) {
			names = append(names, b)
		}
	}
	// Files run one at a time, each in its own layer: the heap budget is measured on the whole
	// process, so files run side by side trip each other's heavy tests.
	byFile := make([][]specResult, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 1)
	for i, f := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			byFile[i] = runSpecFileSafe(f)
		}()
	}
	wg.Wait()
	var all []specResult
	for _, r := range byFile {
		all = append(all, r...)
	}
	report(t, all)
	golden := "testdata/spec-results.txt"
	got := resultLines(all)
	if out := os.Getenv("MUDLET_SPEC_RESULTS"); out != "" {
		// the result lines of this run, for a driver that runs files in separate processes
		if err := os.WriteFile(out, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	old, err := os.ReadFile(golden)
	if err != nil && !*update {
		t.Fatalf("%v (run with -update to record)", err)
	}
	want := string(old)
	if keep != nil {
		// compare and rewrite only the filtered files' lines
		var kept, others []string
		for _, l := range strings.SplitAfter(want, "\n") {
			if l == "" {
				continue
			}
			if keep(lineFile(l)) {
				kept = append(kept, l)
			} else {
				others = append(others, l)
			}
		}
		want = strings.Join(kept, "")
		if *update {
			merged := others
			for _, l := range strings.SplitAfter(got, "\n") {
				if l != "" {
					merged = append(merged, l)
				}
			}
			sort.SliceStable(merged, func(a, b int) bool { return lineFile(merged[a]) < lineFile(merged[b]) })
			got = strings.Join(merged, "")
		}
	}
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want != got {
		t.Errorf("spec results differ from %s:\n%s", golden, diffLines(want, got))
	}
}

func lineFile(l string) string {
	if parts := strings.SplitN(l, "\t", 3); len(parts) == 3 {
		return parts[1]
	}
	return ""
}

// runSpecFileSafe runs one file off the test's goroutine: a Fatal inside becomes an error row.
func runSpecFileSafe(file string) (out []specResult) {
	ft := &fatalT{}
	func() {
		defer func() {
			if r := recover(); r != nil && r != errFatal {
				out = []specResult{{file: file, name: "(harness)", status: "error", err: fmt.Sprint(r)}}
			}
		}()
		out = runSpecFile(ft, file)
	}()
	ft.cleanup()
	if ft.msg != "" {
		return []specResult{{file: file, name: "(harness)", status: "error", err: ft.msg}}
	}
	return out
}

func resultLines(all []specResult) string {
	var b strings.Builder
	for _, r := range all {
		name := strings.ReplaceAll(r.name, "\n", " ")
		fmt.Fprintf(&b, "%s\t%s\t%s\n", r.status, r.file, name)
	}
	return b.String()
}

type tally struct{ pass, fail, pending int }

func (t *tally) add(status string) {
	switch status {
	case "pass":
		t.pass++
	case "pending":
		t.pending++
	default:
		t.fail++
	}
}

// report logs per-file and per-area counts, and in -v the failures of the claimed areas.
func report(t *testing.T, all []specResult) {
	per := map[string]*tally{}
	areas := map[string]*tally{}
	for _, r := range all {
		if per[r.file] == nil {
			per[r.file] = &tally{}
		}
		per[r.file].add(r.status)
		a := specArea(r.file)
		if areas[a] == nil {
			areas[a] = &tally{}
		}
		areas[a].add(r.status)
	}
	var names []string
	for f := range per {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		tl := per[f]
		t.Logf("%-38s pass %4d  fail %4d  pending %3d  (%s)", f, tl.pass, tl.fail, tl.pending, specArea(f))
	}
	for _, a := range []string{areaPhase1, areaPhase2, areaPackages, areaLater} {
		if tl := areas[a]; tl != nil {
			t.Logf("%-10s specs: pass %d, fail %d, pending %d", a, tl.pass, tl.fail, tl.pending)
		}
	}
	if testing.Verbose() {
		for _, r := range all {
			if a := specArea(r.file); r.status != "pass" && r.status != "pending" && a != areaLater {
				t.Logf("FAIL %s: %s\n    %s", r.file, r.name, firstLines(r.err, 8))
			}
		}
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

// fatalT is a testing.TB for a spec file run off the test goroutine: Fatal records the message
// and stops the run; cleanups run when it is done.
type fatalT struct {
	testing.TB
	mu       sync.Mutex
	msg      string
	cleanups []func()
}

var errFatal = errors.New("fatal")

func (f *fatalT) Helper() {}
func (f *fatalT) Fatal(a ...any) {
	f.msg = fmt.Sprint(a...)
	panic(errFatal)
}
func (f *fatalT) Fatalf(format string, a ...any) {
	f.msg = fmt.Sprintf(format, a...)
	panic(errFatal)
}
func (f *fatalT) Errorf(format string, a ...any) { f.msg = fmt.Sprintf(format, a...) }
func (f *fatalT) Logf(string, ...any)            {}
func (f *fatalT) Cleanup(fn func()) {
	f.mu.Lock()
	f.cleanups = append(f.cleanups, fn)
	f.mu.Unlock()
}
func (f *fatalT) TempDir() string {
	d, err := os.MkdirTemp("", "mudlet-spec-")
	if err != nil {
		panic(err)
	}
	f.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}
func (f *fatalT) cleanup() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}
