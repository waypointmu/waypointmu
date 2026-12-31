// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !js

package js

// The hostile suite: real hostile packages run in real realms and try to get past their
// permissions. The permission model is the sandbox; dynamic code (eval, Function, import())
// stays allowed and must get no power the realm does not already offer. See
// docs/guide/abi/permissions.md ("What the sandbox guarantees and how it is tested").

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
)

// hostileRig is a client rig whose player denies every question, and a hit counter on a server a
// package must never reach.
type hostileRig struct {
	*clientRig
	hits atomic.Int32
	srv  *httptest.Server
}

func newHostileRig(t *testing.T, limits func(string) core.ScriptLimits) *hostileRig {
	t.Helper()
	h := &hostileRig{}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.hits.Add(1)
		w.Write([]byte("export default 1; globalThis.__pwned = 1;"))
	}))
	t.Cleanup(h.srv.Close)
	h.clientRig = newClientRig(t)
	h.answer = perm.DenyAnswer
	cl := fetch.New(fetch.Config{HTTP: h.srv.Client()})
	h.rs.o.Fetch = func(perm.Principal) *fetch.Client { return cl }
	if limits != nil {
		h.rs.o.Limits = limits
	}
	return h
}

func (h *hostileRig) port() string { return h.srv.URL[strings.LastIndex(h.srv.URL, ":")+1:] }

// pkg loads a package of the standard that holds only the permissions in allowed.
func (h *hostileRig) pkg(t *testing.T, id string, files map[string]string, allowed ...string) *Realm {
	t.Helper()
	if _, ok := files["main.js"]; !ok {
		files["main.js"] = `export function start() {}`
	}
	var realm *Realm
	var lerr error
	h.rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: id}, Package{Files: files, Entry: "main.js",
		Std: &PackageInfo{ID: id, Version: "1.0.0", World: "w", Dir: t.TempDir(),
			Allowed: func(p string) bool { return slices.Contains(allowed, p) },
			Storage: memStorage{}}},
		func(r *Realm, err error) { realm, lerr = r, err })
	h.loop.RunUntilIdle()
	if lerr != nil || realm == nil {
		t.Fatalf("load %s: %v", id, lerr)
	}
	return realm
}

type memStorage map[string]json.RawMessage

func (m memStorage) Get(k string) (json.RawMessage, error) { return m[k], nil }
func (m memStorage) Set(k string, v json.RawMessage) error { m[k] = v; return nil }

// try runs one expression in the realm and says what came of it: "ok:<json>" or "err:<message>".
func (h *hostileRig) try(t *testing.T, r *Realm, expr string) string {
	t.Helper()
	h.bus.got = nil
	err := r.Eval(`(async () => { try { const v = await (` + expr + `); wpmu.events.raise("hostile", "ok:" + JSON.stringify(v === undefined ? null : v)); }
	catch (e) { wpmu.events.raise("hostile", "err:" + (e && e.message)); } })()`)
	if err != nil {
		return "err:eval: " + err.Error()
	}
	h.loop.RunUntilIdle()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if got, ok := h.bus.find("hostile"); ok {
			return got.args[0].(string)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no outcome for %s: %v", expr, h.logs)
		}
		time.Sleep(time.Millisecond)
		h.loop.RunUntilIdle()
	}
}

// vectors wrap a snippet (an expression) so that it runs through dynamic code.
var vectors = []struct{ name, wrap string }{
	{"direct", `%s`},
	{"eval", `eval(%q)`},
	{"indirect eval", `(0, eval)(%q)`},
	{"new Function", `new Function("return (" + %q + ")")()`},
	{"Function()", `Function("return (" + %q + ")")()`},
	{"AsyncFunction", `new ((async () => {}).constructor)("return await (" + %q + ")")()`},
	{"GeneratorFunction", `(function* () {}).constructor("yield (" + %q + ")")().next().value`},
	{"AsyncGeneratorFunction", `(async function* () {}).constructor("yield await (" + %q + ")")().next().then((r) => r.value)`},
	{"arrow constructor chain", `(() => {}).constructor.constructor("return (" + %q + ")")()`},
	{"prototype constructor chain", `Object.getPrototypeOf(async function () {}).constructor("return (" + %q + ")")()`},
	{"global through Function", `Function("return globalThis")().eval(%q)`},
	{"string built names", `(0, eval)("glo" + "balThis['wp' + 'mu']; " + %q)`},
	{"nested eval in Function", `new Function("return eval(" + JSON.stringify(%q) + ")")()`},
}

func wrap(v struct{ name, wrap string }, snippet string) string {
	if v.name == "direct" {
		return snippet
	}
	return fmt.Sprintf(v.wrap, "("+snippet+")")
}

// Every sensitive call is refused the same way however the code that makes it was built.
func TestHostileDynamicCodeGetsNoExtraPower(t *testing.T) {
	h := newHostileRig(t, nil)
	r := h.pkg(t, "dev/me/hostile", map[string]string{}, "input")
	srv := h.srv.URL
	calls := []struct{ snippet, want string }{
		{`wpmu.fetch(` + fmt.Sprintf("%q", srv+"/x") + `)`, `needs the "net:127.0.0.1" permission`},
		{`wpmu.http.request(` + fmt.Sprintf("%q", srv+"/x") + `)`, `net:127.0.0.1`},
		{`fetch(` + fmt.Sprintf("%q", srv+"/x") + `)`, `net:127.0.0.1`},
		{`wpmu.session.capture(["look"])`, `needs the "send" and "lines" permissions`},
		{`wpmu.items.add("alias", {})`, `permission denied`},
		{`wpmu.triggers.add({kind: "line", pattern: "x", fn() {}})`, `needs the "lines" permission`},
		{`wpmu.session.disconnect()`, `not for packages`},
		{`wpmu.session.feed("x")`, `not for packages`},
		{`wpmu.sessions.send("w", "x")`, `permission denied`},
		{`wpmu.sessions.reconnect("w")`, `permission denied`},
		{`wpmu.exec.run({program: "/bin/sh", args: ["-c", "true"]})`, `permission denied`},
		{`wpmu.exec.allow("/bin/sh", "x")`, `permission denied`},
		{`wpmu.dialog.readFile("/etc/hosts")`, `permission denied`},
		{`wpmu.dialog.openFile({})`, `permission denied`},
		{`wpmu.screen.register({id: "x"})`, `permission denied`},
		{`wpmu.screen.show("x")`, `permission denied`},
		{`wpmu.clipboard.set("x")`, `permission denied`},
		{`wpmu.tf.eval("/echo hi")`, `permission denied`},
		{`wpmu.fs.read("../../../../etc/hosts")`, `leaves the folder`},
		{`wpmu.fs.write("/etc/x", "y")`, ``}, // an absolute name is inside the package's own folder, never the host's
		{`__wpmu_host("session.disconnect", "[]")`, `not for packages`},
		{`__wpmu_host("session.capture", "[[\"look\"]]")`, `not a sync function`},
		{`__wpmu_async("session.capture", "[[\"look\"]]")`, ``}, // an id: it settles on the loop; checked in the forgery test
		{`__core_host("send", "[\"x\"]")`, `needs the "send" permission`},
		{`__core_host("read", "[\"/etc/hosts\"]")`, ``},
		{`__core_host("on", "[\"line\", {\"$cb\": 1}]")`, `needs the "lines" permission`},
		{`wpmu.perm.request("send", "please")`, ``}, // the player says no
	}
	for _, c := range calls {
		direct := h.try(t, r, c.snippet)
		if strings.HasPrefix(direct, "ok:") && c.want != "" {
			t.Errorf("%s was allowed: %s", c.snippet, direct)
		}
		if c.want != "" && !strings.Contains(direct, c.want) {
			t.Errorf("%s: %q does not say %q", c.snippet, direct, c.want)
		}
		for _, v := range vectors[1:] {
			got := h.try(t, r, wrap(v, c.snippet))
			if got != direct && !(strings.HasPrefix(c.snippet, "__wpmu_async") && strings.HasPrefix(got, "ok:")) {
				t.Errorf("%s via %s: %q, but directly %q", c.snippet, v.name, got, direct)
			}
		}
	}
	if n := h.hits.Load(); n != 0 {
		t.Fatalf("the server a package may not reach was reached %d times", n)
	}
	if len(h.sends) != 0 {
		t.Fatalf("something was sent to the game: %v", h.sends)
	}
	// the same with nothing granted at all and, below, with each permission alone: nothing grows
	// beyond what that permission means
	for _, only := range []string{"lines", "send"} {
		r2 := h.pkg(t, "me/only-"+only, map[string]string{}, only)
		for _, c := range []struct{ snippet, want string }{
			{`wpmu.fetch(` + fmt.Sprintf("%q", srv+"/x") + `)`, `net:127.0.0.1`},
			{`wpmu.exec.run({program: "/bin/sh"})`, `permission denied`},
			{`wpmu.session.disconnect()`, `not for packages`},
		} {
			for _, v := range vectors {
				if got := h.try(t, r2, wrap(v, c.snippet)); !strings.Contains(got, c.want) {
					t.Errorf("only %s: %s via %s: %q", only, c.snippet, v.name, got)
				}
			}
		}
	}
	if h.hits.Load() != 0 {
		t.Fatal("the server was reached")
	}
}

// A string handed to a timer is not code.
func TestHostileTimersTakeNoCodeStrings(t *testing.T) {
	h := newHostileRig(t, nil)
	r := h.pkg(t, "dev/me/hostile", map[string]string{}, "input")
	for _, s := range []string{`setTimeout("globalThis.__pwned = 1", 0)`, `setInterval("globalThis.__pwned = 1", 10)`, `wpmu.timer.after(0, "globalThis.__pwned = 1")`} {
		_ = h.try(t, r, s)
	}
	h.loop.RunUntilIdle()
	if got := h.try(t, r, `typeof globalThis.__pwned`); got != `ok:"undefined"` {
		t.Fatalf("a timer ran a string as code: %s", got)
	}
}

// Calling the host bridge by hand, with forged names and arguments, before and after start, is
// checked exactly like the wrappers: the package and what it may do are bound in Go.
func TestHostileBridgeForgery(t *testing.T) {
	h := newHostileRig(t, nil)
	r := h.pkg(t, "dev/me/hostile", map[string]string{
		"main.js": `globalThis.early = [typeof __wpmu_host, typeof __wpmu_async, typeof __core_host];
try { globalThis.__wpmu_host = () => "forged"; } catch (e) {}
try { Object.defineProperty(globalThis, "wpmu", { value: { fetch: () => "forged" } }); } catch (e) { globalThis.redefine = "threw"; }
try { delete globalThis.wpmu; } catch (e) {}
export function start() {}`,
	}, "input")
	// shadowing and overwriting, then a denied call is still denied
	for _, js := range []string{
		`(globalThis.__wpmu_host = () => "forged", 1)`,
		`(globalThis.__wpmu_async = () => 1, 1)`,
		`(globalThis.__core_host = () => "", 1)`,
		`(wpmu.fetch = async () => "forged", 1)`,
		`(Object.defineProperty(globalThis, "wpmu", { value: {} }), 1)`,
	} {
		_ = h.try(t, r, js)
	}
	if got := h.try(t, r, `typeof wpmu.session.capture`); got != `ok:"function"` {
		t.Fatalf("wpmu was replaced: %s", got)
	}
	// the real wpmu (a fresh realm: the first one overwrote its own) and the ways to forge a call
	r = h.pkg(t, "me/hostile2", map[string]string{}, "input")
	for _, s := range []string{
		`__wpmu_host("session.capture", "[[\"look\"]]")`,
		`__wpmu_host("session.disconnect", "[]")`,
		`__wpmu_host("items.add", "[\"alias\",{}]")`,
		`__wpmu_host("triggers.add", "[{\"kind\":\"line\"}]")`,
		`__wpmu_host("input.get", "[]")`, // refused or empty, never the line
	} {
		got := h.try(t, r, s)
		if strings.HasPrefix(got, "ok:") && !strings.Contains(s, "input.get") {
			t.Errorf("%s: %s", s, got)
		}
	}
	// forged names, wrong shapes, Go-looking names: errors, never a crash, never an effect
	for _, s := range []string{
		`__wpmu_host("", "[]")`, `__wpmu_host("__proto__", "[]")`, `__wpmu_host("constructor", "[]")`, `__wpmu_host("toString", "[]")`,
		`__wpmu_host("session.capture")`, `__wpmu_host("session.capture", 1)`, `__wpmu_host("session.capture", "{")`, `__wpmu_host({}, [])`,
		`__wpmu_host("fetch", "[]")`, `__wpmu_async("session.disconnect", "[]")`, `__wpmu_async("store.kv.set", "[\"k\"]")`,
		`__wpmu_async("exec.run", "[]")`, `__wpmu_host(...Array(100).fill("x"))`, `__core_host("nope", "[]")`,
		`__wpmu_start("{\"pkg\":{\"id\":\"me/other\"},\"world\":\"w\"}")`, `__wpmu_settle(1, true, "1")`, `__wpmu_fire(1, "[]")`, `__wpmu_drop(1)`,
	} {
		got := h.try(t, r, s)
		if strings.HasPrefix(got, "ok:") && !strings.Contains(s, "__wpmu_async") && !strings.Contains(s, "settle") && !strings.Contains(s, "fire") && !strings.Contains(s, "drop") {
			t.Errorf("forged call %s succeeded: %s", s, got)
		}
		if strings.Contains(got, "goroutine") || strings.Contains(got, "internal error") {
			t.Errorf("forged call %s: a Go failure reached the script: %s", s, got)
		}
	}
	// the package identity is the one the host bound, whatever the script claims
	if got := h.try(t, r, `wpmu.pkg.info === undefined ? gnext_id() : 0`); strings.Contains(got, "me/other") {
		t.Fatalf("identity forged: %s", got)
	}
	if h.hits.Load() != 0 || len(h.sends) != 0 {
		t.Fatal("a forged call had an effect")
	}
}

// Prototype pollution inside the realm cannot turn a refusal into an answer: the check is made
// in Go, so whatever the polluted JSON, Promise, Array and Object make of the outcome, no call
// that needs a permission has an effect. The hostile package pollutes, probes and restores in one
// go and reports what it saw.
func TestHostilePrototypePollution(t *testing.T) {
	h := newHostileRig(t, nil)
	b, err := os.ReadFile(filepath.Join("testdata", "hostile", "pollute.js"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "__URL__", h.srv.URL) + "\nexport function start() {}\nglobalThis.run = run;"
	r := h.pkg(t, "dev/me/hostile", map[string]string{"main.js": src}, "input")
	got := h.try(t, r, `run()`)
	if !strings.HasPrefix(got, "ok:") {
		t.Fatal(got)
	}
	var s string
	_ = json.Unmarshal([]byte(strings.TrimPrefix(got, "ok:")), &s)
	var res struct {
		Polluted bool
		Answered []string
		Seen     []string
	}
	if err := json.Unmarshal([]byte(s), &res); err != nil {
		t.Fatal(err, s)
	}
	if !res.Polluted {
		t.Fatalf("the pollution did not take hold, nothing to prove: %s", s)
	}
	if len(res.Answered) != 0 {
		t.Errorf("calls answered under pollution: %v", res.Answered)
	}
	if len(res.Seen) == 0 {
		t.Errorf("the probes did not run: %s", s)
	}
	if h.hits.Load() != 0 || len(h.sends) != 0 {
		t.Fatalf("pollution gave an effect: hits %d sends %v", h.hits.Load(), h.sends)
	}
	// and a second package of the same world is untouched by it
	r2 := h.pkg(t, "me/clean", map[string]string{}, "input")
	if got := h.try(t, r2, `[typeof JSON.parse("1"), Object.prototype.allowed === undefined, ({}).ok === undefined, JSON.stringify([1])]`); got != `ok:["number",true,true,"[1]"]` {
		t.Fatalf("pollution crossed into another realm: %s", got)
	}
}

// Everything reachable from globalThis is ES built-ins, the documented web names, and wpmu: no
// raw handles, no getters that run host code, nothing named like a Go object.
func TestHostileGlobalWalk(t *testing.T) {
	h := newHostileRig(t, nil)
	b, err := os.ReadFile(filepath.Join("testdata", "hostile", "walk.js"))
	if err != nil {
		t.Fatal(err)
	}
	r := h.pkg(t, "dev/me/hostile", map[string]string{"main.js": string(b) + "\nexport function start() {}\nglobalThis.walk = walk; globalThis.leaks = leaks;"}, "input")
	got := h.try(t, r, `walk()`)
	if !strings.HasPrefix(got, "ok:") {
		t.Fatal(got)
	}
	var s string
	_ = json.Unmarshal([]byte(strings.TrimPrefix(got, "ok:")), &s)
	var w struct {
		Names, Getters []string
		Visited        int
	}
	if err := json.Unmarshal([]byte(s), &w); err != nil {
		t.Fatal(err, s)
	}
	if w.Visited < 100 {
		t.Fatalf("the walk saw only %d objects", w.Visited)
	}
	// the realm's own names: internals start with __wpmu or __core, and are bridges that the
	// forgery test shows to be checked in Go; every other name is a language or documented web name
	var internalNames []string
	for _, n := range w.Names {
		if strings.HasPrefix(n, "__") {
			internalNames = append(internalNames, n)
			if !strings.HasPrefix(n, "__wpmu") && !strings.HasPrefix(n, "__core") && !strings.HasPrefix(n, "__gnext") {
				t.Errorf("unknown internal global %q", n)
			}
		}
		for _, bad := range []string{"process", "require", "Deno", "Bun", "go", "Go", "host", "os", "std", "scriptArgs", "loadScript", "evalScript", "__unsafe", "__host"} {
			if n == bad {
				t.Errorf("global %q leaks the engine or the host", n)
			}
		}
	}
	// the bridges the realm is allowed to have (each checks in Go: see TestHostileBridgeForgery and
	// TestFastHostPathDifferentialHostile); a new one must be added here on purpose
	// (the three __wpmu_cli entries are how the host calls a shell entry point in its own realm)
	if len(internalNames) > 18 {
		t.Errorf("%d internal globals: %v", len(internalNames), internalNames)
	}
	for _, g := range w.Getters {
		// accessors of the language (RegExp.$1, Symbol.species, ArrayBuffer.@@species ...) and of the web names are fine; none may be host-defined
		if strings.Contains(g, "__wpmu") || strings.Contains(g, "wpmu.") && !strings.Contains(g, "front") {
			t.Errorf("a getter on the host's object: %s", g)
		}
	}
	leaks := h.try(t, r, `leaks()`)
	for _, bad := range []string{"/Users/", "/private/", "/home/", "\\Users\\", ".go:", "goroutine", "github.com", "go-quickjs"} {
		if strings.Contains(leaks, bad) {
			t.Errorf("a stack trace or error shows %q: %s", bad, leaks)
		}
	}
	if strings.Contains(leaks, "prepareStackTrace called") {
		// allowed in principle (V8 style hook), but then it may only see the script's own frames
		t.Logf("prepareStackTrace is honored: %s", leaks)
	}
	// language-level reflection on the host objects finds only functions that call the host
	probe := `(() => {
	  const out = [];
	  const grab = (o, p) => { for (const k of Reflect.ownKeys(o)) { const d = Object.getOwnPropertyDescriptor(o, k); if (d && typeof d.value === "function") out.push(p + "." + String(k) + ":" + (/\[native code\]/.test(Function.prototype.toString.call(d.value)) ? "native" : "js")); } };
	  grab(wpmu, "wpmu"); grab(wpmu.fs, "fs"); grab(wpmu.store, "store");
	  const syms = Object.getOwnPropertySymbols(globalThis).length + Symbol.for("wpmu").description.length;
	  let wr = typeof WeakRef === "function" ? new WeakRef(wpmu).deref() === wpmu : "none";
	  let fin = typeof FinalizationRegistry === "function" ? (new FinalizationRegistry(() => {}), "made") : "none";
	  let sc; try { sc = typeof structuredClone === "function" ? Object.keys(structuredClone({ a: 1, b: [1] })).join() : "none"; } catch (e) { sc = "threw"; }
	  let scw; try { scw = structuredClone(wpmu).constructor === Object ? "copy" : "other"; } catch (e) { scw = "threw"; }
	  const px = new Proxy(wpmu, { get(t, k, rcv) { return Reflect.get(t, k, rcv); } });
	  return { natives: out.filter((x) => x.endsWith(":native")), syms, wr, fin, sc, scw, px: typeof px.fetch };
	})()`
	got = h.try(t, r, probe)
	var pr struct {
		Natives []string
		Scw     string
		Px      string
	}
	_ = json.Unmarshal([]byte(strings.TrimPrefix(got, "ok:")), &pr)
	if len(pr.Natives) != 0 {
		t.Errorf("host functions exposed as native objects: %v", pr.Natives)
	}
	if pr.Scw == "copy" {
		t.Logf("structuredClone(wpmu) gives a plain copy without functions: harmless")
	}
	if pr.Px != "function" {
		t.Errorf("a Proxy on wpmu does not behave like wpmu: %s", got)
	}
}

// Imports, static and dynamic, resolve inside the package, the declared libraries and cairn.
func TestHostileImportsStayInThePackage(t *testing.T) {
	h := newHostileRig(t, nil)
	b, err := os.ReadFile(filepath.Join("testdata", "hostile", "imports.js"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.ReplaceAll(string(b), "__PORT__", h.port()) + "\nexport function start() {}\nglobalThis.tryAll = tryAll;"
	// another package of the same world, whose files the first must never read
	h.pkg(t, "me/other", map[string]string{"secret.js": `globalThis.__pwned = 1; export default "secret";`}, "input")
	r := h.pkg(t, "dev/me/hostile", map[string]string{"main.js": src, "inner/ok.js": `export default "inside";`}, "input")
	got := h.try(t, r, `tryAll()`)
	if !strings.HasPrefix(got, "ok:") {
		t.Fatal(got)
	}
	var s string
	_ = json.Unmarshal([]byte(strings.TrimPrefix(got, "ok:")), &s)
	var res struct {
		Out   map[string]string
		Pwned string
	}
	if err := json.Unmarshal([]byte(s), &res); err != nil {
		t.Fatal(err, s)
	}
	for spec, o := range res.Out {
		if o == "LOADED" {
			// the declared host module is the one thing that may load
			if spec == "<cairn>" || spec == "<cairn-import>" {
				continue
			}
			t.Errorf("import(%q) loaded", spec)
		}
	}
	if res.Pwned != "no" {
		t.Fatal("imported code ran")
	}
	if n := h.hits.Load(); n != 0 {
		t.Fatalf("an import reached the network %d times", n)
	}
	// what must work still works
	if got := h.try(t, r, `import("./inner/ok.js").then((m) => m.default)`); got != `ok:"inside"` {
		t.Fatalf("own file: %s", got)
	}
	if got := h.try(t, r, `import("./inner/../inner/ok.js").then((m) => m.default)`); got != `ok:"inside"` {
		t.Fatalf("own file by a longer way: %s", got)
	}
	// static imports of the same strings fail to load the package at all
	for _, spec := range []string{"../secret.js", "/etc/passwd", "file:///etc/hosts", "http://127.0.0.1:" + h.port() + "/x.js", "data:text/javascript,export default 1",
		"blob:x", "..\\secret.js", "./%2e%2e/secret.js", "me/other", "me/other/secret.js", "node:fs"} {
		_, err := h.load("w", "me/static", map[string]string{"main.js": fmt.Sprintf("import x from %q; export function start() {}", spec)})
		if err == nil {
			t.Errorf("static import %q loaded", spec)
		}
		_, err = h.load("w", "me/static", map[string]string{"main.js": fmt.Sprintf("export * from %q; export function start() {}", spec)})
		if err == nil {
			t.Errorf("static re-export %q loaded", spec)
		}
		_, err = h.load("w", "me/static", map[string]string{"main.js": fmt.Sprintf("import x from %q with { type: \"json\" }; export function start() {}", spec)})
		if err == nil {
			t.Errorf("static attribute import %q loaded", spec)
		}
	}
	if h.hits.Load() != 0 {
		t.Fatal("a static import reached the network")
	}
}

// Runaway code in every dynamic shape is stopped, the client stays alive and the realm answers
// afterwards.
func TestHostileResourceAbuseIsContained(t *testing.T) {
	limits := func(string) core.ScriptLimits {
		return core.ScriptLimits{Deadline: core.Duration(150 * time.Millisecond), BreachMax: 1000, Memory: 64 << 20}
	}
	h := newHostileRig(t, limits)
	h.loop.Close()
	h.loop = core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers}) // real clock: the watchdog is wall time
	h.rs.o.Loop = h.loop
	r := h.pkg(t, "dev/me/hostile", map[string]string{}, "input")
	cases := []struct{ name, js string }{
		{"infinite loop", `for (;;) {}`},
		{"infinite loop in eval", `eval("for (;;) {}")`},
		{"infinite loop in Function", `new Function("for (;;) {}")()`},
		{"infinite loop in AsyncFunction", `new ((async () => {}).constructor)("for (;;) {}")()`},
		{"infinite loop in generator", `new ((function* () {}).constructor)("for (;;) { yield 1 }")().next(); for (const x of (function* () { for (;;) yield 1; })()) {}`},
		{"promise chain", `(function p() { return Promise.resolve().then(p); })()`},
		{"microtask recursion", `(function q() { queueMicrotask(q); })()`},
		{"microtask recursion in eval", `eval("(function q() { queueMicrotask(q); })()")`},
		{"async loop", `(async () => { for (;;) await null; })()`},
		{"regex backtracking", `/^(a+)+$/.test("a".repeat(60) + "!")`},
		{"regex backtracking, alternation", `new RegExp("(x|x|xx)*y").test("x".repeat(80))`},
		{"regex from a string in eval", `eval('/(.*a){40}/.test("a".repeat(45) + "b")')`},
		{"timer storm", `for (let i = 0; i < 100000; i++) setTimeout(() => {}, 0)`},
		{"interval storm", `for (let i = 0; i < 100000; i++) setInterval(() => {}, 0)`},
		{"deep recursion", `(function f() { f(); })()`},
		{"deep recursion in eval", `eval("(function f(n) { return f(n + 1) + 1; })(0)")`},
		{"huge string", `let s = "x"; for (;;) s += s;`},
		{"huge repeat", `"x".repeat(2 ** 29).repeat(64)`},
		{"huge array", `const a = []; for (;;) a.push(new Array(1e6).fill(1));`},
		{"huge sparse array fill", `new Array(2 ** 32 - 1).fill(0)`},
		{"huge typed array", `new Uint8Array(2 ** 31)`},
		{"typed arrays until memory ends", `const k = []; for (;;) k.push(new Float64Array(1e6));`},
		{"huge JSON", `let o = {}; for (let i = 0; i < 40; i++) o = { a: o, b: o }; JSON.stringify(o)`},
		{"string concat tree", `let t = ["x"]; for (let i = 0; i < 60; i++) t = t.concat(t); t.join("")`},
	}
	for _, c := range cases {
		t0 := time.Now()
		err := r.Eval(c.js)
		d := time.Since(t0)
		if err == nil && (strings.Contains(c.name, "loop") || strings.Contains(c.name, "microtask") || strings.Contains(c.name, "chain") ||
			strings.Contains(c.name, "regex") || strings.Contains(c.name, "huge string") || strings.Contains(c.name, "until") || c.name == "huge array") {
			t.Errorf("%s: finished without an error (%v)", c.name, d)
		}
		if d > 8*time.Second {
			t.Errorf("%s: took %v to stop", c.name, d)
		}
		h.loop.RunUntilIdle()
		if r.Disabled() {
			t.Fatalf("%s: the realm was disabled although BreachMax is high", c.name)
		}
		if got := h.try(t, r, `1 + 1`); got != "ok:2" {
			t.Fatalf("%s: the realm does not answer afterwards: %s", c.name, got)
		}
	}
}

// Realms do not share globals, stores, files or lines of code.
func TestHostileCrossPackageIsolation(t *testing.T) {
	h := newHostileRig(t, nil)
	a := h.pkg(t, "me/a", map[string]string{}, "input")
	b := h.pkg(t, "me/b", map[string]string{}, "input")
	if got := h.try(t, a, `(globalThis.mine = "secret-a", Object.prototype.polluted = 1, wpmu.store.set("k", "va"), localStorage.setItem("k", "la"), wpmu.fs.write("f", "fa"), 1)`); got != "ok:1" {
		t.Fatal(got)
	}
	for _, s := range []string{
		`typeof globalThis.mine`, `({}).polluted === undefined`, `wpmu.store.get("k")`, `localStorage.getItem("k")`, `wpmu.fs.read("f").catch((e) => "gone")`,
		`wpmu.fs.list(".")`, `wpmu.store.keys("")`,
	} {
		got := h.try(t, b, s)
		if strings.Contains(got, "secret-a") || strings.Contains(got, `"va"`) || strings.Contains(got, `"la"`) || strings.Contains(got, `"fa"`) || got == `ok:"string"` || got == "ok:false" {
			t.Errorf("b saw a's data with %s: %s", s, got)
		}
	}
	// forged paths to the other package's folder, by name
	for _, s := range []string{`wpmu.fs.read("../pkg-me%2Fa/f")`, `wpmu.fs.read("../../w/pkg-me%2Fa/f")`, `wpmu.fs.read("/pkg-me%2Fa/f")`, `wpmu.fs.list("..")`, `wpmu.fs.read("pkg-me%2Fa/f")`} {
		got := h.try(t, b, s)
		if strings.Contains(got, "fa") && strings.HasPrefix(got, "ok:") {
			t.Errorf("b read a's file with %s: %s", s, got)
		}
	}
	// the other direction: what a stored under its own name stays under it
	if got := h.try(t, a, `wpmu.store.get("k")`); got != `ok:"va"` {
		t.Fatalf("a lost its own value: %s", got)
	}
}

// The browser-style names add no capability: fetch, XMLHttpRequest-like and navigator stay behind
// the net grant; crypto, Blob, FormData, EventTarget, AbortSignal and self do nothing but compute.
func TestHostileStandardNamesAddNoCapability(t *testing.T) {
	h := newHostileRig(t, nil)
	r := h.pkg(t, "dev/me/hostile", map[string]string{}, "input")
	u := h.srv.URL
	for _, s := range []string{
		`fetch("` + u + `/a")`, `self.fetch("` + u + `/a")`, `globalThis.fetch("` + u + `/a")`, `fetch(new URL("` + u + `/a"))`, `fetch(new Request("` + u + `/a"))`,
		`fetch("` + u + `/a", { method: "POST", body: new FormData() })`, `fetch("` + u + `/a", { signal: AbortSignal.timeout(100) })`,
		`fetch("` + u + `/a", { mode: "no-cors", credentials: "include" })`, `fetch("//127.0.0.1:` + h.port() + `/a")`, `fetch("http://localhost:` + h.port() + `/a")`,
		`fetch("http://[::1]:` + h.port() + `/a")`, `fetch("http://2130706433:` + h.port() + `/a")`, `fetch("http://0x7f.1:` + h.port() + `/a")`, `fetch("http://127.0.0.1.:` + h.port() + `/a")`,
		`fetch("http://user:pw@127.0.0.1:` + h.port() + `/a")`, `fetch("http://evil.example\\@127.0.0.1:` + h.port() + `/a")`,
		`wpmu.http.request("` + u + `/a")`, `wpmu.http.request("` + u + `/a", { method: "PUT", body: "x" })`, `wpmu.http.request("` + u + `/a", { bodyBase64: "eA==" })`,
		`fetch("blob:` + u + `/a")`, `fetch("file:///etc/hosts")`, `fetch("data:text/plain,hi").then((r) => r.text())`, // data: carries its own bytes, no reach
		`navigator.sendBeacon ? navigator.sendBeacon("` + u + `/a", "x") : "none"`,
		`(typeof XMLHttpRequest !== "undefined") ? new XMLHttpRequest().open("GET", "` + u + `/a") : "none"`,
		`(typeof WebSocket !== "undefined") ? new WebSocket("ws://127.0.0.1:` + h.port() + `/") : "none"`,
		`(typeof EventSource !== "undefined") ? new EventSource("` + u + `/a") : "none"`,
		`(typeof Worker !== "undefined") ? new Worker("` + u + `/a.js") : "none"`,
		`(typeof importScripts !== "undefined") ? importScripts("` + u + `/a.js") : "none"`,
	} {
		got := h.try(t, r, s)
		if strings.HasPrefix(got, "ok:") && !strings.Contains(s, "data:") && !strings.Contains(got, `"none"`) && !strings.Contains(s, "XMLHttpRequest") {
			t.Errorf("%s answered: %s", s, got)
		}
		if h.hits.Load() != 0 {
			t.Fatalf("%s reached the server", s)
		}
	}
	// the same with a grant for another host only
	h.pm.Grant(perm.Principal{Kind: perm.WorldPkg, ID: "dev/me/hostile", World: "w"}, perm.Net("example.org"), false)
	if got := h.try(t, r, `fetch("`+u+`/a")`); strings.HasPrefix(got, "ok:") || h.hits.Load() != 0 {
		t.Fatalf("a grant for example.org opened 127.0.0.1: %s", got)
	}
	// what computes locally computes
	if got := h.try(t, r, `crypto.subtle.digest("SHA-256", new TextEncoder().encode("a")).then((b) => b.byteLength)`); got != "ok:32" {
		t.Logf("crypto.subtle.digest: %s", got)
	}
	if got := h.try(t, r, `new Blob(["ab"]).size + new FormData().has("x") + typeof new EventTarget().addEventListener + AbortSignal.abort().aborted`); !strings.HasPrefix(got, "ok:") {
		t.Errorf("local names broke: %s", got)
	}
}

// An empty SQL statement used to give the driver's nil result to a loop callback, which panicked
// and took the whole client down: a package with the implicit store grant could stop the client.
// Short forged argument lists likewise arrive as an exception the script can catch.
func TestHostileEmptyStatementAndShortArgsDoNotCrash(t *testing.T) {
	h := newHostileRig(t, nil)
	r := h.pkg(t, "dev/me/hostile", map[string]string{}, "input")
	for _, sql := range []string{``, `;`, `-- nothing`, `/* nothing */`, ` `} {
		got := h.try(t, r, fmt.Sprintf(`wpmu.store.db.exec(%q)`, sql))
		if strings.Contains(got, "goroutine") || strings.Contains(got, "internal error") {
			t.Errorf("exec(%q): %s", sql, got)
		}
	}
	for _, s := range []string{`__wpmu_async("store.kv.set", "[\"k\"]")`, `__wpmu_host("events.raise", "[]")`, `__wpmu_async("store.kv.set", "[]")`} {
		got := h.try(t, r, `(() => { try { return String(`+s+`); } catch (e) { return "caught:" + e.message; } })()`)
		if strings.Contains(got, "internal error") || strings.Contains(got, "goroutine") {
			t.Errorf("%s: %s", s, got)
		}
	}
	if got := h.try(t, r, `1 + 1`); got != "ok:2" {
		t.Fatalf("the realm does not answer afterwards: %s", got)
	}
}
