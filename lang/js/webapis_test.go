//go:build !wpmu_nojs

package js

import (
	"strings"
	"testing"
)

// runWeb loads a package whose start() runs body, then returns the values it raised as "probe".
func runWeb(t *testing.T, body string) []any {
	t.Helper()
	g := newRig(t, nil)
	g.mustLoad("w", "web", "export function start() {\n"+body+"\n}")
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("probe")
	if !ok {
		t.Fatalf("no probe raised; logs %s", strings.Join(g.logs, "; "))
	}
	return e.args
}

func TestWebAPIsURLParsesAndResolves(t *testing.T) {
	got := runWeb(t, `
const u = new URL("https://user:pw@Example.com:443/a/./b/../c?x=1&y=two#frag");
const r = new URL("../d?q=1", "http://h.test/a/b/c");
const rootRel = new URL("/x/y", "https://h.test/p/q");
const sp = u.searchParams;
wpmu.events.raise("probe", u.href, u.protocol, u.host, u.hostname, u.port, u.pathname, u.search, u.hash, u.origin, u.username, u.password,
  sp.get("x"), sp.get("y"), sp.get("z"), r.href, rootRel.href, String(u) === u.href, typeof u.toJSON, JSON.stringify(u));
`)
	want := []any{
		"https://user:pw@example.com/a/c?x=1&y=two#frag", "https:", "example.com", "example.com", "", "/a/c",
		"?x=1&y=two", "#frag", "https://example.com", "user", "pw",
		"1", "two", nil, "http://h.test/a/d?q=1", "https://h.test/x/y", true, "undefined", "{}",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d values: %v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("value %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestWebAPIsURLRejectsMalformed(t *testing.T) {
	got := runWeb(t, `
const bad = [];
for (const s of ["http://[::1", "http://", "http://h:99999/", "no-scheme-no-base", "file:///etc/passwd"]) {
  try { new URL(s); bad.push("accepted " + s); } catch (e) { bad.push(e.name); }
}
let relNoBase = ""; try { new URL("/x"); } catch (e) { relNoBase = e.name; }
wpmu.events.raise("probe", bad, relNoBase);
`)
	bad := got[0].([]any)
	for _, n := range bad {
		if n != "TypeError" {
			t.Fatalf("malformed URLs: %v", bad)
		}
	}
	if got[1] != "TypeError" {
		t.Fatalf("relative URL without base: %v", got[1])
	}
}

func TestWebAPIsURLSearchParams(t *testing.T) {
	got := runWeb(t, `
const p = new URLSearchParams("?a=1&b=x+y&a=2&c=%E2%9C%93");
p.append("d", "é");
p.set("b", "z");
p.delete("a", "2");
p.sort();
wpmu.events.raise("probe", p.toString(), p.getAll("a"), p.has("c"), p.has("nope"), new URLSearchParams({k: 1, j: "v"}).toString(),
  Array.from(new URLSearchParams([["n", "1"]])), new URL("https://h.test/?q=1").searchParams.toString());
`)
	if got[0] != "a=1&b=z&c=%E2%9C%93&d=%C3%A9" {
		t.Errorf("toString: %v", got[0])
	}
	if a := got[1].([]any); len(a) != 1 || a[0] != "1" {
		t.Errorf("getAll: %v", got[1])
	}
	if got[2] != true || got[3] != false {
		t.Errorf("has: %v %v", got[2], got[3])
	}
	if got[4] != "k=1&j=v" || got[6] != "q=1" {
		t.Errorf("constructors: %v %v", got[4], got[6])
	}
}

func TestWebAPIsTextRoundTrip(t *testing.T) {
	got := runWeb(t, `
const s = "héllo ✓ \u{1D11E} end";
const bytes = new TextEncoder().encode(s);
const back = new TextDecoder().decode(bytes);
const invalid = new TextDecoder().decode(new Uint8Array([0x61, 0xff, 0x62]));
let fatal = "";
try { new TextDecoder("utf-8", { fatal: true }).decode(new Uint8Array([0xc3])); } catch (e) { fatal = e.name; }
let big = "";
try { new TextEncoder().encode("x".repeat(9 * 1024 * 1024)); } catch (e) { big = e.name; }
let bigDec = "";
try { new TextDecoder().decode(new Uint8Array(9 * 1024 * 1024)); } catch (e) { bigDec = e.name; }
wpmu.events.raise("probe", back === s, bytes instanceof Uint8Array, bytes.length, invalid, fatal, big, bigDec,
  new TextEncoder().encoding, new TextDecoder().encoding);
`)
	if got[0] != true || got[1] != true {
		t.Fatalf("round trip: %v", got)
	}
	// h(1) é(2) l l o(3) space(1) ✓(3) space(1) U+1D11E(4) space e n d(4) = 19 bytes
	if got[2] != float64(19) {
		t.Errorf("byte length: %v", got[2])
	}
	if got[3] != "a�b" {
		t.Errorf("invalid byte: %q", got[3])
	}
	if got[4] != "TypeError" || got[5] != "RangeError" || got[6] != "RangeError" {
		t.Errorf("fatal/limit errors: %v %v %v", got[4], got[5], got[6])
	}
	if got[7] != "utf-8" || got[8] != "utf-8" {
		t.Errorf("encoding: %v %v", got[7], got[8])
	}
}

func TestWebAPIsBase64(t *testing.T) {
	got := runWeb(t, `
const enc = btoa("hello, world ÿ");
const dec = atob(enc);
const noPad = atob("aGk");
const spaced = atob(" aG\nk= ");
const errs = [];
for (const s of ["a", "@@@@", "aGk=x", "€"]) {
  try { atob(s); errs.push("ok " + s); } catch (e) { errs.push(e.name); }
}
let btoaErr = "";
try { btoa("€"); } catch (e) { btoaErr = e.name; }
wpmu.events.raise("probe", enc, dec === "hello, world ÿ", noPad, spaced, errs, btoaErr, btoa(""), atob(""));
`)
	if got[0] != "aGVsbG8sIHdvcmxkIP8=" || got[1] != true {
		t.Errorf("btoa/atob round trip: %v %v", got[0], got[1])
	}
	if got[2] != "hi" || got[3] != "hi" {
		t.Errorf("unpadded or spaced input: %v %v", got[2], got[3])
	}
	errs := got[4].([]any)
	for _, e := range errs {
		if e != "InvalidCharacterError" {
			t.Errorf("invalid base64 accepted: %v", errs)
		}
	}
	if got[5] != "InvalidCharacterError" || got[6] != "" || got[7] != "" {
		t.Errorf("btoa non-Latin1 or empty: %v %v %v", got[5], got[6], got[7])
	}
}

func TestWebAPIsDoNotOverwriteGlobals(t *testing.T) {
	g := newRig(t, nil)
	r := g.mustLoad("w", "web", `export function start() {
  globalThis.__before = [URL, URLSearchParams, TextEncoder, TextDecoder, atob, btoa, setTimeout, console];
}`)
	g.loop.RunUntilIdle()
	// Running the installer again must leave every name as it was: it only fills names that are absent.
	if err := r.Eval(webAPIsPrelude); err != nil {
		t.Fatal(err)
	}
	if err := r.Eval(`wpmu.events.raise("probe", ...globalThis.__before.map((f, i) => [f === [URL, URLSearchParams, TextEncoder, TextDecoder, atob, btoa, setTimeout, console][i]]));`); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("probe")
	if !ok {
		t.Fatalf("no probe; logs %v", g.logs)
	}
	for i, v := range e.args {
		if v.([]any)[0] != true {
			t.Errorf("global %d was replaced by a second install", i)
		}
	}
}
