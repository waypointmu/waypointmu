//go:build !wpmu_nojs

package js

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// runStd is runWeb with the fake clock moved on (timers fire) between loop runs.
func runStd(t *testing.T, body string) []any {
	t.Helper()
	g := newRig(t, nil)
	g.mustLoad("w", "web", "export function start() {\n"+body+"\n}")
	for i := 0; i < 5; i++ {
		g.loop.RunUntilIdle()
		g.clk.Advance(2 * time.Second)
	}
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("probe")
	if !ok {
		t.Fatalf("no probe raised; logs %s", strings.Join(g.logs, "; "))
	}
	return e.args
}

// probeEq runs body and compares the values it raises as "probe" with want (fmt %v).
func probeEq(t *testing.T, body string, want ...any) {
	t.Helper()
	got := runStd(t, body)
	if len(got) != len(want) {
		t.Fatalf("got %d values %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if fmt.Sprint(got[i]) != fmt.Sprint(want[i]) {
			t.Errorf("value %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestStdSelfAndNoDOMGlobals(t *testing.T) {
	probeEq(t, `wpmu.events.raise("probe", self === globalThis, typeof window, typeof document, typeof navigator, typeof Blob, typeof File, typeof FormData, Object.keys(globalThis).includes("Blob"), typeof reportError);`,
		true, "undefined", "undefined", "object", "function", "function", "function", false, "function")
}

func TestStdDOMException(t *testing.T) {
	probeEq(t, `
const e = new DOMException("m", "AbortError"), d = new DOMException();
let c; try { structuredClone(() => 1); } catch (x) { c = [x instanceof DOMException, x.name, x.code]; }
wpmu.events.raise("probe", e.name, e.code, e.message, e instanceof Error, d.name, d.code, new DOMException("x","Weird").code, String(e), c[0], c[1], c[2], Object.keys(e).length);`,
		"AbortError", 20, "m", true, "Error", 0, 0, "AbortError: m", true, "DataCloneError", 25, 0)
}

func TestStdEventTargetOrderDedupOnceStop(t *testing.T) {
	probeEq(t, `
const t = new EventTarget(), log = [];
const a = () => log.push("a"), b = () => log.push("b");
t.addEventListener("x", a); t.addEventListener("x", b); t.addEventListener("x", a); // de-dup
t.addEventListener("x", () => log.push("once"), { once: true });
t.addEventListener("x", { handleEvent(e) { log.push("h:" + e.type + ":" + (e.target === t) + ":" + (e.currentTarget === t)); } });
t.addEventListener("x", () => log.push("cap"), true);
const ev = new Event("x", { cancelable: true });
t.addEventListener("x", (e) => { e.preventDefault(); });
const r1 = t.dispatchEvent(ev);
const r2 = t.dispatchEvent(new Event("x"));
const first = log.join(","); log.length = 0;
t.removeEventListener("x", a);
const t2 = new EventTarget(); const l2 = [];
t2.addEventListener("y", (e) => { l2.push(1); e.stopImmediatePropagation(); }); t2.addEventListener("y", () => l2.push(2));
t2.dispatchEvent(new Event("y"));
t.dispatchEvent(new Event("x")); 
// a listener throwing does not stop the others
const t3 = new EventTarget(); const l3 = [];
t3.addEventListener("z", () => { throw new Error("boom"); }); t3.addEventListener("z", () => l3.push("after"));
t3.dispatchEvent(new Event("z"));
// listener added during dispatch does not run in this dispatch
const t4 = new EventTarget(); const l4 = []; t4.addEventListener("w", () => { l4.push(1); t4.addEventListener("w", () => l4.push(2)); }); t4.dispatchEvent(new Event("w"));
// non-cancelable
const nc = new Event("q"); nc.preventDefault();
let reentrant; const t5 = new EventTarget(); const e5 = new Event("r"); t5.addEventListener("r", () => { try { t5.dispatchEvent(e5); } catch (x) { reentrant = x.name; } }); t5.dispatchEvent(e5);
wpmu.events.raise("probe", first, r1, r2, ev.defaultPrevented, nc.defaultPrevented, l2.join(), log.join(), l3.join(), l4.join(), reentrant, ev.target === t, ev.isTrusted);`,
		"cap,a,b,once,h:x:true:true,cap,a,b,h:x:true:true", false, true, true, false, "1", "cap,b,h:x:true:true", "after", "1", "InvalidStateError", true, false)
}

func TestStdEventTargetSignalAndCustomEvent(t *testing.T) {
	probeEq(t, `
const ac = new AbortController(), t = new EventTarget(); let n = 0;
t.addEventListener("x", () => n++, { signal: ac.signal });
t.dispatchEvent(new Event("x")); ac.abort(); t.dispatchEvent(new Event("x"));
const ce = new CustomEvent("c", { detail: { k: 1 } });
let bad; try { new Event(); } catch (e) { bad = e.name; }
class Emitter extends EventTarget { emit(n, d) { return this.dispatchEvent(new CustomEvent(n, { detail: d })); } }
const em = new Emitter(); let got; em.addEventListener("hi", (e) => { got = e.detail; }); em.emit("hi", 42);
wpmu.events.raise("probe", n, ce.detail.k, new CustomEvent("d").detail, bad, got);`,
		1, 1, nil, "TypeError", 42)
}

func TestStdAbort(t *testing.T) {
	probeEq(t, `
const ac = new AbortController(); const s = ac.signal; const seen = [];
s.onabort = () => seen.push("on"); s.addEventListener("abort", () => seen.push("ev"));
const before = [s.aborted, s.reason];
ac.abort(); ac.abort(new Error("second"));
let thrown; try { s.throwIfAborted(); } catch (e) { thrown = e.name; }
const pre = AbortSignal.abort("why"); 
const any = AbortSignal.any([new AbortController().signal, pre]);
const c2 = new AbortController(), c3 = new AbortController(); const any2 = AbortSignal.any([c2.signal, c3.signal]); c3.abort(7);
let ill; try { new AbortSignal(); } catch (e) { ill = e.name; }
let badAny; try { AbortSignal.any([{}]); } catch (e) { badAny = e.name; }
let badT; try { AbortSignal.timeout(-1); } catch (e) { badT = e.name; }
const to = AbortSignal.timeout(20); const tr = [];
to.addEventListener("abort", () => { tr.push(to.reason.name, to.reason.code); wpmu.events.raise("probe", before[0], before[1], seen.join(), s.reason.name, thrown, pre.aborted, pre.reason, any.aborted, any.reason, any2.aborted, any2.reason, ill, badAny, badT, tr.join()); });`,
		false, nil, "on,ev", "AbortError", "AbortError", true, "why", true, "why", true, 7, "TypeError", "TypeError", "TypeError", "TimeoutError,23")
}

func TestStdTimerArgsAndConsole(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "c", `export function start() {
  setTimeout((a, b) => wpmu.events.raise("probe", a + b), 10, 1, 2);
  console.debug("d", 1); console.assert(false, "bad"); console.assert(true, "fine");
  console.count(); console.count(); console.count("z"); console.time("t"); console.timeEnd("t"); console.timeEnd("nope");
  reportError(new Error("rep"));
}`)
	g.loop.RunUntilIdle()
	g.clk.Advance(time.Second)
	g.loop.RunUntilIdle()
	if e, ok := g.bus.find("probe"); !ok || fmt.Sprint(e.args[0]) != "3" {
		t.Fatalf("setTimeout args: %v %v", e, ok)
	}
	all := fmt.Sprint(g.logs)
	for _, w := range []string{"d 1", "Assertion failed: bad", "default: 2", "z: 1", "t: ", "Uncaught Error: rep"} {
		if !strings.Contains(all, w) {
			t.Errorf("log lacks %q: %s", w, all)
		}
	}
	if strings.Contains(all, "fine") || strings.Contains(all, "nope") {
		t.Errorf("unexpected log: %s", all)
	}
}

func TestStdCrypto(t *testing.T) {
	probeEq(t, `
const u8 = new Uint8Array(32); const r = crypto.getRandomValues(u8);
let zero = true; for (const x of u8) if (x) zero = false;
const id = crypto.randomUUID(); const id2 = crypto.randomUUID();
const e = (f) => { try { f(); return "ok"; } catch (x) { return x.name; } };
const big = e(() => crypto.getRandomValues(new Uint8Array(65537))), fl = e(() => crypto.getRandomValues(new Float32Array(2))), nn = e(() => crypto.getRandomValues([1,2])), edge = e(() => crypto.getRandomValues(new Uint32Array(16384))), empty = e(() => crypto.getRandomValues(new Uint8Array(0)));
const hex = (b) => Array.from(new Uint8Array(b), (x) => x.toString(16).padStart(2, "0")).join("");
Promise.all([crypto.subtle.digest("SHA-256", new TextEncoder().encode("abc")), crypto.subtle.digest({ name: "sha-1" }, new TextEncoder().encode("abc")), crypto.subtle.digest("SHA-512", new ArrayBuffer(0)), crypto.subtle.digest("SHA-384", new Uint8Array([97])),
  crypto.subtle.digest("MD5", new Uint8Array(1)).catch((x) => x.name), crypto.subtle.digest("SHA-256", "str").catch((x) => x.name), Promise.resolve(typeof crypto.subtle.encrypt)]).then((d) => {
  wpmu.events.raise("probe", r === u8, zero, id.length, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(id), id !== id2, big, fl, nn, edge, empty,
    hex(d[0]), hex(d[1]), hex(d[2]).slice(0, 16), hex(d[3]).slice(0, 16), d[4], d[5], d[6]);
});`,
		true, false, 36, true, true, "QuotaExceededError", "TypeMismatchError", "TypeMismatchError", "ok", "ok",
		"ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", "a9993e364706816aba3e25717850c26c9cd0d89d", "cf83e1357eefb8bd", "54a59b9f22b0b808", "NotSupportedError", "TypeError", "undefined")
}

func TestStdBlobFileFormData(t *testing.T) {
	probeEq(t, `
const b = new Blob(["héllo ", new Uint8Array([119, 111]), new Blob(["rld"])], { type: "Text/Plain" });
const s = b.slice(1, -3, "dev/x/y"), s2 = b.slice(-3), s3 = b.slice(5, 2);
const f = new File(["abc"], "a.txt", { type: "text/plain", lastModified: 5 });
const fd = new FormData(); fd.append("a", "1"); fd.append("a", "2"); fd.append("f", f); fd.append("b", new Blob(["z"])); fd.set("c", "x"); fd.set("a", "9"); fd.append("n", b, "named.bin");
const names = []; fd.forEach((v, k) => names.push(k + ":" + (typeof v === "string" ? v : v.name)));
const e = (fn) => { try { fn(); return "ok"; } catch (x) { return x.name; } };
const huge = e(() => new Blob([new Uint8Array(16 * 1024 * 1024 + 1)]));
Promise.all([b.text(), s.text(), s2.text(), b.arrayBuffer(), b.bytes()]).then(([t, st, st2, ab, by]) => {
wpmu.events.raise("probe", t, b.size, b.type, st, s.type, st2, s3.size, f.name, f.lastModified, f instanceof Blob, f.size, [...fd.keys()].join(), fd.getAll("a").join(), fd.get("zz"), fd.has("f"), fd.get("f") === f, fd.get("b").name, fd.get("b").type, names.join(), ab.byteLength, by.length, huge, e(() => new FormData(1)), e(() => new Blob(5)), Object.prototype.toString.call(b));
fd.delete("a"); wpmu.events.raise("probe", fd.has("a"));
});`,
		"héllo world", 12, "text/plain", "éllo wo", "dev/x/y", "rld", 0, "a.txt", 5, true, 3, "a,f,b,c,n", "9", nil, true, true, "blob", "", "a:9,f:a.txt,b:blob,c:x,n:named.bin", 12, 12, "QuotaExceededError", "TypeError", "TypeError", "[object Blob]")
}

func TestStdNavigator(t *testing.T) {
	probeEq(t, `const n = navigator; wpmu.events.raise("probe", n.userAgent.startsWith("WaypointMU"), n.language.length > 1, n.languages[0] === n.language, n.onLine, n.hardwareConcurrency, typeof n.platform, Object.isFrozen(n), Object.isFrozen(n.languages));`,
		true, true, true, true, 1, "string", true, true)
}

func TestStdNamesNotOverridden(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "o", `export function start() { wpmu.events.raise("probe", typeof Event, typeof AbortController, String(Object.getOwnPropertyDescriptor(globalThis, "Blob").get !== undefined)); Blob = 5; wpmu.events.raise("probe", Blob); }`)
	g.loop.RunUntilIdle()
	if e, ok := g.bus.find("probe"); !ok || fmt.Sprint(e.args) != "[function function true]" {
		t.Fatalf("%v", e)
	}
}

// A realm without a code cache (headless, a test host) still gives navigator a version.
func TestStdNavigatorVersionWithoutCache(t *testing.T) {
	got := runStd(t, `wpmu.events.raise("probe", navigator.userAgent);`)
	ua, _ := got[0].(string)
	if !strings.HasPrefix(ua, "WaypointMU/") || strings.HasPrefix(ua, "WaypointMU/ ") {
		t.Fatalf("userAgent %q has no version", ua)
	}
}
