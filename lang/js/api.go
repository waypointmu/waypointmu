// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/vfs"
)

var errPermission = errors.New("permission denied")

// APIKind is how a wpmu.* function returns.
type APIKind string

const (
	Sync  APIKind = "sync"  // returns a value or throws
	Async APIKind = "async" // returns a promise, settled on the loop
	Stub  APIKind = "stub"  // not implemented yet: throws
)

// APIEntry is one function of the JS wpmu.* API. The table is the single source of the API's
// shape: the prelude is generated from it and the API-shape golden test serialises it.
type APIEntry struct {
	Path   string // "gmcp.get"
	Kind   APIKind
	Params []string
}

// API is the JS API (09 4.3), as far as the Go services exist today. ui._raw is internal and
// unstable: the public UI API will be built on it.
var API = []APIEntry{
	{"display", Sync, nil},
	{"supports", Sync, []string{"name"}},

	{"gmcp.get", Sync, []string{"path"}},
	{"gmcp.tree", Sync, nil},
	{"gmcp.on", Sync, []string{"pkg", "fn"}},
	{"gmcp.send", Sync, []string{"pkg", "data"}},
	{"gmcp.supports.add", Sync, []string{"entry"}},
	{"gmcp.supports.remove", Sync, []string{"entry"}},

	{"msdp.get", Sync, []string{"name"}},
	{"msdp.on", Sync, []string{"fn"}},
	{"msdp.off", Sync, []string{"handle"}},
	{"msdp.send", Sync, []string{"name", "value"}},

	{"events.on", Sync, []string{"name", "fn"}},
	{"events.off", Sync, []string{"handle"}},
	{"events.raise", Sync, []string{"name", "...args"}},

	{"timer.after", Sync, []string{"ms", "fn"}},
	{"timer.every", Sync, []string{"ms", "fn"}},
	{"timer.cancel", Sync, []string{"handle"}},
	{"sleep", Async, []string{"ms"}},

	{"items.add", Sync, []string{"kind", "spec"}},
	{"items.get", Sync, []string{"kind", "id"}},
	{"items.find", Sync, []string{"kind", "name", "opts"}},
	{"items.ancestors", Sync, []string{"kind", "id"}},
	{"items.enable", Sync, []string{"kind", "id", "on"}},
	{"items.remove", Sync, []string{"kind", "id"}},

	{"triggers.add", Sync, []string{"spec"}},
	{"triggers.remove", Sync, []string{"handle"}},
	{"triggers.enable", Sync, []string{"handle", "on"}},
	{"stats", Sync, nil},
	{"line.text", Sync, nil},
	{"line.gag", Sync, nil},
	{"line.replace", Sync, []string{"text"}},

	{"ui._raw.mount", Sync, []string{"surface", "root"}},
	{"ui._raw.patch", Sync, []string{"tree", "ops"}},
	{"ui._raw.bind", Sync, []string{"tree", "node", "prop", "path"}},
	{"ui._raw.setData", Sync, []string{"root", "value"}},
	{"ui._raw.unmount", Sync, []string{"tree"}},
	{"ui._raw.callback", Sync, []string{"fn"}},

	{"store.kv.get", Async, []string{"key"}},
	{"store.kv.set", Async, []string{"key", "value"}},
	{"store.kv.delete", Async, []string{"key"}},
	{"store.kv.keys", Async, []string{"prefix"}},
	{"store.db.query", Async, []string{"sql", "...args"}},
	{"store.db.exec", Async, []string{"sql", "...args"}},
	{"fs.read", Async, []string{"path"}},
	{"fs.write", Async, []string{"path", "text"}},
	{"fs.list", Async, []string{"path"}},
	{"fs.remove", Async, []string{"path"}},
	{"fetch", Async, []string{"url", "opts"}},
	{"http.request", Async, []string{"url", "opts"}},
	{"http.download", Async, []string{"url", "path"}},

	{"perm.has", Sync, []string{"cap"}},
	{"perm.request", Async, []string{"cap", "why"}},

	{"tf.eval", Sync, []string{"code"}},

	{"log.info", Sync, []string{"text"}},
	{"log.warn", Sync, []string{"text"}},
	{"log.error", Sync, []string{"text"}},

	{"head.on", Stub, nil},
	{"session.send", Stub, nil},
	{"commands.add", Stub, nil},
	{"echo", Sync, []string{"text"}},
	{"use", Sync, []string{"id"}},
	{"pkg.info", Stub, nil},
	{"pkg.asset", Stub, nil},
	{"ui.notice", Stub, nil},
}

// APIShape is the API's shape as text: the API version and one line per function. The golden
// test compares it with testdata/api.golden.
func APIShape() string {
	es := append([]APIEntry(nil), API...)
	sort.Slice(es, func(i, j int) bool { return es[i].Path < es[j].Path })
	var b strings.Builder
	fmt.Fprintf(&b, "api %d\n", core.APIVersion)
	for _, e := range es {
		fmt.Fprintf(&b, "%s %s(%s)\n", e.Kind, e.Path, strings.Join(e.Params, ", "))
	}
	b.WriteString("globals: setTimeout setInterval clearTimeout clearInterval queueMicrotask console\n")
	return b.String()
}

// prelude builds wpmu from the table. Functions passed as arguments (also inside objects) become
// {"$cb": id} and are called back with __wpmu_fire. Internal names start with __wpmu.
func prelude() string {
	var b strings.Builder
	b.WriteString(`(() => {
const host = globalThis.__wpmu_host, asyncHost = globalThis.__wpmu_async;
const cbs = new Map(); let cbn = 0; const pending = new Map();
const enc = (v) => {
  if (typeof v === "function") { const id = ++cbn; cbs.set(id, v); return { $cb: id }; }
  if (Array.isArray(v)) return v.map(enc);
  if (v && typeof v === "object") { const o = {}; for (const k of Object.keys(v)) o[k] = enc(v[k]); return o; }
  return v;
};
const dec = (s) => (s === undefined || s === null || s === "") ? undefined : JSON.parse(s);
const sync = (name) => (...a) => dec(host(name, JSON.stringify(enc(a))));
const fh = globalThis.__wpmu_fh;
const fast = (name) => { const slow = sync(name); return (...a) => {
  for (let i = 0; i < a.length; i++) { const t = typeof a[i]; if (t === "function" || t === "object" || t === "symbol" || t === "bigint") return slow(...a); }
  const r = fh(name, ...a); return r === null ? undefined : r;
}; };
const later = (name) => (...a) => new Promise((resolve, reject) => {
  const id = asyncHost(name, JSON.stringify(enc(a)));
  pending.set(id, { resolve, reject });
});
const stub = (name) => () => { throw new Error("wpmu." + name + " is not implemented yet"); };
const wpmu = {};
const put = (path, fn) => { const ps = path.split("."); let o = wpmu; for (let i = 0; i < ps.length - 1; i++) o = o[ps[i]] = o[ps[i]] || {}; o[ps[ps.length - 1]] = fn; };
`)
	for _, e := range API {
		if strings.HasPrefix(e.Path, "surface.") {
			continue // the surface's own methods: gfxPrelude (api_gfx.go)
		}
		mk := "sync"
		if _, ok := fastFns[e.Path]; ok && e.Kind == Sync {
			mk = "fast"
		}
		switch e.Kind {
		case Async:
			mk = "later"
		case Stub:
			mk = "stub"
		}
		fmt.Fprintf(&b, "put(%q, %s(%q));\n", e.Path, mk, e.Path)
	}
	b.WriteString(gfxPrelude()) // api_gfx.go: wpmu.gfx.sketch and the surface methods
	b.WriteString(uielPrelude)
	b.WriteString(localStoragePrelude)
	b.WriteString(webAPIsPrelude)
	b.WriteString(sessionsPrelude) // api_sessions.go
	b.WriteString(targetPrelude)   // api_target.go
	b.WriteString(gnextPrelude)    // api_gnext.go
	b.WriteString(corePrelude)     // api_core.go
	// ui._raw.expr.functions: the names of the native expression language (ui.ExprFunctions), a plain list that
	// cairn reads to choose between a native expression and script for its text filters.
	if fns, err := json.Marshal(ui.ExprFunctions()); err == nil {
		fmt.Fprintf(&b, "put(\"ui._raw.expr\", { functions: Object.freeze(%s) });\n", fns)
	}
	b.WriteString(`{ const f = host("front", "[]"); if (f !== undefined && f !== null && f !== "") Object.defineProperty(wpmu, "front", { value: dec(f), enumerable: true }); }
Object.defineProperty(globalThis, "wpmu", { value: wpmu, writable: false, enumerable: false });
globalThis.__wpmu_fire = (id, args) => { const f = cbs.get(id); if (!f) return undefined; const r = f(...JSON.parse(args)); if (r && typeof r.then === "function") { r.then(undefined, (e) => { try { host("cberr", JSON.stringify([id, e && e.stack ? String(e.stack) : String(e)])); } catch (_) {} }); return undefined; } return r === undefined ? undefined : JSON.stringify(r); };
globalThis.__wpmu_drop = (id) => { cbs.delete(id); };
globalThis.__wpmu_settle = (id, ok, payload) => {
  const p = pending.get(id); if (!p) return; pending.delete(id);
  if (ok) { p.resolve(dec(payload)); return; }
  const e = JSON.parse(payload); const err = new Error(e.message); err.name = e.name; p.reject(err);
};
let starting = false; // start() returned a promise that has not settled (Runtimes.Starting)
globalThis.__wpmu_start = (ctx) => {
  if (ctx === "") return starting ? "1" : "";
  // start(gnext) (3.3.12): gnext carries the realm's package and world. ctx is the deprecated
  // alias: gnext.ctx has the old fields, and gnext.pkg is ctx.pkg (a start(ctx) package reads ctx.pkg.id).
  const c = JSON.parse(ctx);
  const pkg = Object.freeze({ id: c.pkg.id });
  Object.defineProperties(gnext, {
    package: { value: pkg, enumerable: true },
    pkg: { value: pkg, enumerable: true },
    world: { value: c.world, enumerable: true },
    ctx: { value: Object.freeze(c), enumerable: true },
  });
  const m = globalThis.__wpmu_entry;
  if (m && m.start) { const r = m.start(c.std ? coreApi() : gnext); if (r && typeof r.then === "function") { starting = true; r.then(() => { starting = false; }, (e) => { starting = false; wpmu.log.error(String(e)); }); } }
};
globalThis.__wpmu_export = (name, args) => {
  const m = globalThis.__wpmu_entry; const f = m && m.get && m.get(name);
  if (!f) return "!";
  const r = f(...JSON.parse(args)); return r === undefined ? "" : JSON.stringify(r);
};
let cliOut = "", cliWant = false, cliFeed, cliStdin; // a shell run's entry point (docs/design/33-cli-entry-points): its settled result as JSON, "" while it runs, "?" while it waits for stdin
globalThis.__wpmu_cli = (name, ctx) => {
  const m = globalThis.__wpmu_entry; const f = m && m.get && m.get(name);
  if (!f) return "!";
  const c = JSON.parse(ctx);
  c.stdin = () => cliStdin || (cliWant = true, cliStdin = new Promise((res) => { cliFeed = res; }));
  c.argv = Object.freeze(c.argv); c.env = Object.freeze(c.env);
  const why = (e) => { try { return String(e && e.stack ? e.stack : e); } catch (_) { return "error"; } };
  const done = (r) => { try { cliOut = JSON.stringify(r); } catch (e) { cliOut = JSON.stringify({ ok: false, e: "the result cannot be turned into JSON: " + why(e) }); } };
  cliOut = "";
  Promise.resolve().then(() => f(Object.freeze(c))).then((v) => done({ ok: true, v: v === undefined ? null : v }), (e) => done({ ok: false, e: why(e) }));
  return "";
};
globalThis.__wpmu_cli_feed = (s) => { cliWant = false; cliFeed(s); };
globalThis.__wpmu_cli_poll = () => cliOut || (cliWant ? "?" : "");
globalThis.__wpmu_names = (declared) => {
  const m = globalThis.__wpmu_entry; if (!m || !m.get) return "[]";
  const all = m.names ? m.names() : JSON.parse(declared);
  return JSON.stringify(all.filter((n) => n !== "start" && m.get(n)));
};
globalThis.__wpmu_stop = (reason) => { const m = globalThis.__wpmu_entry; if (m && m.stop) m.stop(reason); };
globalThis.setTimeout = (fn, ms) => wpmu.timer.after(ms || 0, fn);
globalThis.setInterval = (fn, ms) => wpmu.timer.every(ms || 0, fn);
globalThis.clearTimeout = globalThis.clearInterval = (h) => { if (h !== undefined) wpmu.timer.cancel(h); };
globalThis.queueMicrotask = (fn) => {
  if (typeof fn !== "function") throw new TypeError("queueMicrotask: callback is not a function");
  Promise.resolve().then(() => fn()).catch((e) => wpmu.log.error("queueMicrotask: " + String(e)));
};
const perfNow = globalThis.__wpmu_now;
globalThis.performance = { now: () => perfNow() };
globalThis.structuredClone = (value) => {
  const fail = (what) => { const e = new Error(what + " could not be cloned."); e.name = "DataCloneError"; throw e; };
  const clone = (v, depth) => {
    if (typeof v === "function" || typeof v === "symbol") fail(String(typeof v) + " value");
    if (v === null || typeof v !== "object") return v;
    if (depth > 64) fail("object nested deeper than 64 levels (a cycle?)");
    if (v instanceof Date) return new Date(v.getTime());
    if (v instanceof Map) { const m = new Map(); for (const [k, x] of v) m.set(clone(k, depth + 1), clone(x, depth + 1)); return m; }
    if (v instanceof Set) { const s = new Set(); for (const x of v) s.add(clone(x, depth + 1)); return s; }
    const out = Array.isArray(v) ? new Array(v.length) : {};
    for (const k of Object.keys(v)) out[k] = clone(v[k], depth + 1);
    return out;
  };
  return clone(value, 0);
};
const str = (a) => a.map((x) => typeof x === "string" ? x : JSON.stringify(x)).join(" ");
globalThis.console = { log: (...a) => wpmu.log.info(str(a)), info: (...a) => wpmu.log.info(str(a)), warn: (...a) => wpmu.log.warn(str(a)), error: (...a) => wpmu.log.error(str(a)) };
`)
	b.WriteString(stdNamesPrelude) // api_stdnames_prelude.go: runs after console and the timers exist
	b.WriteString(`})();
`)
	return b.String()
}

type args []json.RawMessage

func (a args) str(i int) string {
	var s string
	if i < len(a) {
		_ = json.Unmarshal(a[i], &s)
	}
	return s
}

func (a args) num(i int) float64 {
	var f float64
	if i < len(a) {
		_ = json.Unmarshal(a[i], &f)
	}
	return f
}

func (a args) bool(i int) bool {
	var v bool
	if i < len(a) {
		_ = json.Unmarshal(a[i], &v)
	}
	return v
}

func (a args) any(i int) any {
	var v any
	if i < len(a) {
		_ = json.Unmarshal(a[i], &v)
	}
	return v
}

// cb reads a {"$cb": id} callback argument.
func (a args) cb(i int) (int, error) {
	var c struct {
		CB int `json:"$cb"`
	}
	if i >= len(a) || json.Unmarshal(a[i], &c) != nil || c.CB == 0 {
		return 0, fmt.Errorf("argument %d must be a function", i+1)
	}
	return c.CB, nil
}

type syncFn func(r *Realm, a args) (any, error)
type asyncFn func(r *Realm, a args, done func(any, error))

var syncFns map[string]syncFn
var asyncFns map[string]asyncFn

// install registers the host functions and evaluates the prelude.
func (r *Realm) install() error {
	if err := r.installLinked(); err != nil {
		return err
	}
	if err := r.vm.Host("__wpmu_host", func(in []any) (_ any, rerr error) {
		defer hostPanic(&rerr)
		name, a, err := r.decodeCall(in)
		if err != nil {
			return nil, err
		}
		fn := syncFns[name]
		if fn == nil {
			return nil, fmt.Errorf("wpmu.%s is not a sync function", name)
		}
		if err := r.contain(name, a); err != nil {
			return nil, fmt.Errorf("wpmu.%s: %w", name, err)
		}
		v, err := fn(r, a)
		if err != nil {
			r.askThen(err, func(granted bool) {
				if granted {
					_, _ = fn(r, a) // the answer was yes: the call goes through now
				}
			})
			if strings.HasPrefix(err.Error(), "mud3d: ") {
				return nil, err // the message as it is, as cairn's Host ABI has it
			}
			return nil, fmt.Errorf("wpmu.%s: %w", name, err)
		}
		if v == nil {
			return "", nil
		}
		b, err := json.Marshal(v)
		return string(b), err
	}); err != nil {
		return err
	}
	if err := r.vm.Host("__wpmu_async", func(in []any) (_ any, rerr error) {
		defer hostPanic(&rerr)
		name, a, err := r.decodeCall(in)
		if err != nil {
			return nil, err
		}
		fn := asyncFns[name]
		if fn == nil {
			return nil, fmt.Errorf("wpmu.%s is not an async function", name)
		}
		r.nextAsync++
		id := r.nextAsync
		// Settle on a later loop turn, never inside the call that created the promise.
		var settle func(v any, err error)
		done := func(v any, err error) {
			if r.askThen(err, func(granted bool) {
				if granted {
					fn(r, a, settle) // the answer was yes: run it again, once
					return
				}
				settle(nil, err)
			}) {
				return
			}
			settle(v, err)
		}
		settle = func(v any, err error) {
			if err != nil && errors.Is(err, errPermission) && !strings.HasPrefix(err.Error(), "wpmu.") {
				err = fmt.Errorf("wpmu.%s: %w", name, err) // every denial names its function
			}
			r.rt.rs.o.Loop.Post(r.rt.rs.o.Src, func() { r.settle(id, v, err) })
		}
		if err := r.contain(name, a); err != nil {
			done(nil, fmt.Errorf("wpmu.%s: %w", name, err))
			return id, nil
		}
		fn(r, a, done)
		return id, nil
	}); err != nil {
		return err
	}
	if err := r.installFast(); err != nil {
		return err
	}
	// performance.now's clock: milliseconds since the realm started, from Go's monotonic reading.
	if err := r.vm.Host("__wpmu_now", func([]any) (any, error) {
		return float64(time.Since(r.started)) / float64(time.Millisecond), nil
	}); err != nil {
		return err
	}
	if err := r.installGNext(); err != nil {
		return err
	}
	if err := r.installCore(); err != nil {
		return err
	}
	if r.std != nil {
		if err := r.vm.Eval("globalThis.__wpmu_std = true"); err != nil {
			return err
		}
	}
	return r.vm.Eval(prelude())
}

// hostPanic turns a panic in a host function (a forged call with too few arguments, a driver
// returning nothing) into an error the script can catch. The sandbox does not depend on it (the
// engine recovers the panic too), but a hostile package gets an exception, not a dead call.
// resultCounts reads a statement's counts; a driver that answers an empty statement with no
// result at all gives zeros (it used to panic on the loop and take the client down).
func resultCounts(res store.Result) (n, id int64) {
	defer func() {
		if recover() != nil {
			n, id = 0, 0
		}
	}()
	if res == nil {
		return 0, 0
	}
	n, _ = res.RowsAffected()
	id, _ = res.LastInsertId()
	return n, id
}

func hostPanic(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("wpmu: bad host call (%v)", p)
	}
}

func (r *Realm) decodeCall(in []any) (string, args, error) {
	if len(in) != 2 {
		return "", nil, errors.New("wpmu: bad host call")
	}
	name, _ := in[0].(string)
	js, _ := in[1].(string)
	var a args
	if err := json.Unmarshal([]byte(js), &a); err != nil {
		return "", nil, err
	}
	return name, a, nil
}

// check asks perm whether the realm may use c. A nil perm manager allows everything.
func (r *Realm) check(c perm.Capability) error {
	pm := r.rt.rs.o.Perm
	if pm == nil {
		return nil
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	switch pm.Check(p, c) {
	case perm.Allow:
		return nil
	case perm.Ask:
		return &askError{c: c, id: r.id, declared: pm.Declared(p, c)}
	}
	return deniedNeeds(r.id, string(c))
}

// askError is a permission that is not decided yet: the package declared it (an undeclared one is
// refused outright) and the player has not answered. The host call that met it asks the player,
// and runs again when they agree (askThen).
type askError struct {
	c        perm.Capability
	id       string
	declared bool // the package's manifest asks for it: the player is asked now
}

func (e *askError) Error() string {
	if e.declared {
		return fmt.Sprintf("%s: %s needs the %q permission, which it does not have yet (the player is being asked; the call is repeated if they agree)", errPermission.Error(), e.id, string(e.c))
	}
	return fmt.Sprintf("%s: %s needs the %q permission, which it does not have yet (ask with wpmu.perm.request)", errPermission.Error(), e.id, string(e.c))
}

func (e *askError) Unwrap() error { return errPermission }

// askThen puts the question for the permission err names to the player, once however many calls
// wait on it, and runs then(true) for each waiting call when they agree, then(false) when not. It
// reports false when err is no askError (nothing was asked).
func (r *Realm) askThen(err error, then func(granted bool)) bool {
	var ae *askError
	pm := r.rt.rs.o.Perm
	if !errors.As(err, &ae) || !ae.declared || pm == nil || r.closed {
		return false
	}
	if r.asks == nil {
		r.asks = map[perm.Capability][]func(bool){}
	}
	waiting, inFlight := r.asks[ae.c]
	r.asks[ae.c] = append(waiting, then)
	if inFlight {
		return true
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	pm.Request(p, ae.c, "", func(ok bool) {
		fs := r.asks[ae.c]
		delete(r.asks, ae.c)
		for _, f := range fs {
			f(ok && !r.closed)
		}
	})
	return true
}

func (r *Realm) storage() (Storage, error) {
	if r.rt.rs.o.Storage == nil {
		return Storage{}, errors.New("storage is not available")
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world // storage is per package per world
	}
	return r.rt.rs.o.Storage(p)
}

// Limits on what a package may hold (09 4.4).
const (
	MinTimer      = 10 * time.Millisecond
	MaxTimers     = 256
	MaxTreesPerPk = 16
)

func init() {
	syncFns = map[string]syncFn{
		// front is wpmu.front, read once by the prelude ("" leaves it undefined)
		"front": func(r *Realm, _ args) (any, error) {
			if r.rt.rs.o.Front == "" {
				return nil, nil
			}
			return r.rt.rs.o.Front, nil
		},
		// cberr is the failure of an async handler (its promise rejected after an await): logged and
		// counted exactly like the same throw in a sync one, which call() logs as "js: <pkg>: <what>: <error>".
		"cberr": func(r *Realm, a args) (any, error) {
			cb := int(a.num(0))
			err := fmt.Errorf("js: %s: %s: %s", r.id, r.cbName[cb], a.str(1))
			r.rt.rs.logf("error", r.id, "%v", err)
			r.reportScriptError(cb, err)
			if h, ok := r.cbH[cb]; ok {
				r.gnError(h)
			}
			return nil, nil
		},
		"display": func(r *Realm, _ args) (any, error) {
			if r.rt.rs.o.Display == nil {
				return display.Caps{}, nil
			}
			return r.rt.rs.o.Display(r.rt.world), nil
		},
		"supports": func(r *Realm, a args) (any, error) {
			var c display.Caps
			if r.rt.rs.o.Display != nil {
				c = r.rt.rs.o.Display(r.rt.world)
			}
			return c.Supports(a.str(0), display.SupportOptions{JS: true, Session: true}).String(), nil
		},
		"gmcp.get": func(r *Realm, a args) (any, error) {
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, nil
			}
			raw, ok := g.Get(r.session(), a.str(0))
			if !ok {
				return nil, nil
			}
			var v any
			return v, json.Unmarshal(raw, &v)
		},
		"gmcp.tree": func(r *Realm, _ args) (any, error) {
			if g := r.rt.rs.o.GMCP; g != nil {
				return g.Tree(r.session()), nil
			}
			return map[string]any{}, nil
		},
		"gmcp.on": func(r *Realm, a args) (any, error) {
			return r.subscribe("gmcp."+a.str(0), a, 1)
		},
		"gmcp.send": func(r *Realm, a args) (any, error) {
			pkg := a.str(0)
			if err := r.check(perm.GMCP(pkg)); err != nil {
				return nil, err
			}
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			// The script's own JSON goes out as written, so the key order it chose is kept (a
			// protocol compared byte for byte); null or no data sends the name alone.
			var data any
			if len(a) > 1 {
				if raw := strings.TrimSpace(string(a[1])); raw != "" && raw != "null" {
					data = json.RawMessage(raw)
				}
			}
			return nil, g.Send(r.session(), pkg, data)
		},
		"gmcp.supports.add": func(r *Realm, a args) (any, error) {
			if err := r.check(perm.GMCPSupports); err != nil {
				return nil, err
			}
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			return nil, g.AddSupportsAs(r.session(), "js:"+r.id, a.str(0))
		},
		"echo": func(r *Realm, a args) (any, error) {
			echo := r.rt.rs.o.Echo
			if echo == nil {
				return nil, errors.New("this client has no console to write to")
			}
			echo(r.rt.world, a.str(0))
			return nil, nil
		},
		"use": func(r *Realm, a args) (any, error) {
			use := r.rt.rs.o.Use
			if use == nil {
				return nil, errors.New("this client has no widgets to switch on")
			}
			return nil, use(r.rt.world, r.owner, a.str(0))
		},
		"msdp.get":  (*Realm).msdpGet,
		"msdp.on":   (*Realm).msdpOn,
		"msdp.off":  func(r *Realm, a args) (any, error) { r.unsubscribe(int(a.num(0))); return nil, nil },
		"msdp.send": (*Realm).msdpSend,
		"gmcp.supports.remove": func(r *Realm, a args) (any, error) {
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			return nil, g.RemoveSupportsAs(r.session(), "js:"+r.id, a.str(0))
		},
		"events.on": func(r *Realm, a args) (any, error) {
			// events that name the player's worlds: for a client-level extension they need ui:worlds
			if n := a.str(0); strings.HasPrefix(n, "world.") || r.clientLevel() && (n == "arrangement.changed" || n == "gplus.changed") {
				if _, err := r.needWorldsPerm(); err != nil {
					return nil, err
				}
			}
			return r.subscribe(a.str(0), a, 1)
		},
		"events.off": func(r *Realm, a args) (any, error) { r.unsubscribe(int(a.num(0))); return nil, nil },
		"events.raise": func(r *Realm, a args) (any, error) {
			rest := make([]any, 0, len(a))
			for i := 1; i < len(a); i++ {
				rest = append(rest, a.any(i))
			}
			r.rt.rs.bus.Raise(r.session(), a.str(0), rest...)
			return nil, nil
		},
		"timer.after":  func(r *Realm, a args) (any, error) { return r.timer(a, false) },
		"timer.every":  func(r *Realm, a args) (any, error) { return r.timer(a, true) },
		"timer.cancel": func(r *Realm, a args) (any, error) { r.cancelTimer(int(a.num(0))); return nil, nil },
		"triggers.add": func(r *Realm, a args) (any, error) { return r.addTrigger(a) },
		"triggers.remove": func(r *Realm, a args) (any, error) {
			h := int(a.num(0))
			if id, ok := r.defs[h]; ok && r.rt.rs.o.Triggers != nil {
				r.rt.rs.o.Triggers.Remove(id)
			}
			delete(r.defs, h)
			return nil, nil
		},
		"triggers.enable": func(r *Realm, a args) (any, error) {
			id, ok := r.defs[int(a.num(0))]
			if !ok || r.rt.rs.o.Triggers == nil {
				return nil, errors.New("no such trigger")
			}
			return nil, r.rt.rs.o.Triggers.Enable(id, a.bool(1))
		},
		"stats": func(r *Realm, _ args) (any, error) {
			// the world's JS definitions and timers in the engine's Registry (trigger.ProfileStats)
			if r.rt.rs.o.Triggers == nil {
				return statsJSON(trigger.ProfileStats{}), nil
			}
			ps := r.rt.rs.o.Triggers.Stats(r.rt.world, trigger.LangJS)
			return statsJSON(ps), nil
		},
		"line.text": func(r *Realm, _ args) (any, error) {
			if r.cur == nil {
				return nil, errors.New("no current line (only inside a trigger handler)")
			}
			if r.cur.Input != nil {
				return *r.cur.Input, nil
			}
			return r.cur.Cursor.Text(), nil
		},
		"line.gag": func(r *Realm, _ args) (any, error) {
			if r.cur == nil || r.cur.Cursor == nil {
				return nil, errors.New("no current line (only inside a line trigger handler)")
			}
			r.cur.Cursor.Gag()
			return nil, nil
		},
		"line.replace": func(r *Realm, a args) (any, error) {
			if r.cur == nil {
				return nil, errors.New("no current line (only inside a trigger handler)")
			}
			if r.cur.Input != nil {
				*r.cur.Input = a.str(0)
				return nil, nil
			}
			r.cur.Cursor.Replace(a.str(0))
			return nil, nil
		},
		"ui._raw.mount": func(r *Realm, a args) (any, error) {
			t := r.rt.rs.o.UI
			if t == nil {
				return nil, errors.New("ui is not available")
			}
			if len(r.trees) >= MaxTreesPerPk {
				return nil, fmt.Errorf("a package may hold %d trees", MaxTreesPerPk)
			}
			var s ui.Surface
			var root ui.Node
			if len(a) < 2 || json.Unmarshal(a[0], &s) != nil || json.Unmarshal(a[1], &root) != nil {
				return nil, errors.New("mount(surface, root): bad arguments")
			}
			id, err := t.Mount(r.uiOwner(), r.session(), s, &root)
			if err == nil {
				r.trees[id] = true
			}
			return id, err
		},
		"ui._raw.patch": func(r *Realm, a args) (any, error) {
			tree, err := r.ownTree(a.str(0))
			if err != nil {
				return nil, err
			}
			var ps []ui.Patch
			if len(a) < 2 || json.Unmarshal(a[1], &ps) != nil {
				return nil, errors.New("patch(tree, ops): ops must be an array of patches")
			}
			for i := range ps {
				ps[i].Tree = tree
			}
			return nil, r.rt.rs.o.UI.Apply(tree, ps)
		},
		"ui._raw.bind": func(r *Realm, a args) (any, error) {
			tree, err := r.ownTree(a.str(0))
			if err != nil {
				return nil, err
			}
			return nil, r.rt.rs.o.UI.Bind(tree, ui.NodeID(a.str(1)), a.str(2), a.str(3))
		},
		"ui._raw.setData": func(r *Realm, a args) (any, error) {
			t := r.rt.rs.o.UI
			if t == nil {
				return nil, errors.New("ui is not available")
			}
			return nil, t.SetData(r.uiOwner(), r.session(), a.str(0), a.any(1))
		},
		"ui._raw.unmount": func(r *Realm, a args) (any, error) {
			tree, err := r.ownTree(a.str(0))
			if err != nil {
				return nil, err
			}
			delete(r.trees, tree)
			return nil, r.rt.rs.o.UI.Unmount(tree)
		},
		"ui._raw.callback": func(r *Realm, a args) (any, error) {
			cb, err := a.cb(0)
			if err != nil {
				return nil, err
			}
			id := fmt.Sprintf("js%d", cb)
			r.callbacks[id] = cb
			return id, nil
		},
		"perm.has": func(r *Realm, a args) (any, error) {
			if path, ok := strings.CutPrefix(a.str(0), "exec:"); ok {
				l, err := r.execGate()
				return err == nil && l.Allowed(path), nil
			}
			return r.check(perm.Capability(a.str(0))) == nil, nil
		},
		"tf.eval": func(r *Realm, a args) (any, error) {
			// Runs one line of TinyFugue as if typed in the realm's world (docs/design/08-tf-split.md,
			// wpmu.tf.eval): the host's TF hook, or an error when the host has no TF.
			// TF can do anything the player can type, so only the player's own scripts (perm.User:
			// the console, files the player loads) may run it; packages and extensions may not.
			if r.owner.Kind != perm.User {
				return nil, fmt.Errorf("%w: tf.eval is only for the player's own scripts", errPermission)
			}
			f := r.rt.rs.o.TF
			if f == nil {
				return nil, errors.New("TF is not available")
			}
			return nil, f(r.rt.world, a.str(0))
		},
		"log.info":  func(r *Realm, a args) (any, error) { r.rt.rs.logf("info", r.id, "%s", a.str(0)); return nil, nil },
		"log.warn":  func(r *Realm, a args) (any, error) { r.rt.rs.logf("warn", r.id, "%s", a.str(0)); return nil, nil },
		"log.error": func(r *Realm, a args) (any, error) { r.rt.rs.logf("error", r.id, "%s", a.str(0)); return nil, nil },
	}

	kv := func(r *Realm, done func(any, error)) (store.Async, store.KV, bool) {
		s, err := r.storage()
		if err == nil && s.KV == nil {
			err = errors.New("key/value store is not available")
		}
		if err != nil {
			done(nil, err)
			return store.Async{}, nil, false
		}
		return store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, s.KV, true
	}
	db := func(r *Realm, done func(any, error)) (store.Async, store.DB, bool) {
		s, err := r.storage()
		if err == nil && s.DB == nil {
			err = errors.New("SQL database is not available in this client (the browser build has none): keep data with wpmu.store.kv (key/value) instead")
		}
		if err != nil {
			done(nil, err)
			return store.Async{}, nil, false
		}
		return store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, s.DB, true
	}
	sqlArgs := func(a args) []any {
		var out []any
		for i := 1; i < len(a); i++ {
			v := a.any(i)
			switch x := v.(type) {
			case float64:
				if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
					v = int64(x) // a whole number binds as an INTEGER
				}
			case bool:
				v = map[bool]int64{false: 0, true: 1}[x]
			case map[string]any, []any:
				b, _ := json.Marshal(x) // an object or array binds as its JSON text
				v = string(b)
			}
			out = append(out, v)
		}
		return out
	}
	files := func(r *Realm, done func(any, error)) (Storage, bool) {
		s, err := r.storage()
		if err == nil && s.FS == nil {
			err = errors.New("files are not available")
		}
		if err != nil {
			done(nil, err)
			return s, false
		}
		return s, true
	}
	fsFor := func(r *Realm, path string, write bool, done func(any, error)) (vfs.FS, string, bool) {
		if shared, rel, isShared := sharedPath(path); isShared {
			fsys, err := r.sharedFS(shared, write)
			if err != nil {
				done(nil, err)
				return nil, "", false
			}
			return fsys, rel, true
		}
		s, ok := files(r, done)
		return s.FS, path, ok
	}
	asyncFns = map[string]asyncFn{
		"sleep": func(r *Realm, a args, done func(any, error)) {
			if err := r.sleep(a.num(0), done); err != nil {
				done(nil, err)
			}
		},
		"store.kv.get": func(r *Realm, a args, done func(any, error)) {
			if as, k, ok := kv(r, done); ok {
				as.Get(k, a.str(0), func(b []byte, found bool, err error) {
					if err != nil || !found {
						done(nil, err)
						return
					}
					var v any
					if json.Unmarshal(b, &v) != nil {
						v = string(b)
					}
					done(v, nil)
				})
			}
		},
		"store.kv.set": func(r *Realm, a args, done func(any, error)) {
			if as, k, ok := kv(r, done); ok {
				b := []byte(a[1])
				as.Set(k, a.str(0), b, func(err error) { done(nil, err) })
			}
		},
		"store.kv.delete": func(r *Realm, a args, done func(any, error)) {
			if as, k, ok := kv(r, done); ok {
				as.Delete(k, a.str(0), func(err error) { done(nil, err) })
			}
		},
		"store.kv.keys": func(r *Realm, a args, done func(any, error)) {
			if as, k, ok := kv(r, done); ok {
				as.Keys(k, a.str(0), func(ks []string, err error) { done(ks, err) })
			}
		},
		// query resolves to the rows, each an object keyed by column name; exec to {changes, lastId}
		"store.db.query": func(r *Realm, a args, done func(any, error)) {
			if as, d, ok := db(r, done); ok {
				as.Query(d, a.str(0), sqlArgs(a), func(cols []string, rows [][]any, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					out := make([]map[string]any, len(rows))
					for i, row := range rows {
						o := make(map[string]any, len(cols))
						for j, c := range cols {
							if b, ok := row[j].([]byte); ok {
								o[c] = string(b)
							} else {
								o[c] = row[j]
							}
						}
						out[i] = o
					}
					done(out, nil)
				})
			}
		},
		"store.db.exec": func(r *Realm, a args, done func(any, error)) {
			if as, d, ok := db(r, done); ok {
				as.Exec(d, a.str(0), sqlArgs(a), func(res store.Result, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					n, id := resultCounts(res)
					done(map[string]any{"changes": n, "lastId": id}, nil)
				})
			}
		},
		"fs.read": func(r *Realm, a args, done func(any, error)) {
			if fsys, rel, ok := fsFor(r, a.str(0), false, done); ok {
				store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (string, error) {
					b, err := fsys.ReadFile(rel)
					return string(b), err
				}, func(v string, err error) { done(v, err) })
			}
		},
		"fs.write": func(r *Realm, a args, done func(any, error)) {
			if fsys, rel, ok := fsFor(r, a.str(0), true, done); ok {
				store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (struct{}, error) {
					return struct{}{}, fsys.WriteFile(rel, []byte(a.str(1)))
				}, func(_ struct{}, err error) { done(nil, err) })
			}
		},
		"fs.list": func(r *Realm, a args, done func(any, error)) {
			if fsys, rel, ok := fsFor(r, a.str(0), false, done); ok {
				store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() ([]string, error) {
					es, err := fsys.ReadDir(rel)
					names := make([]string, 0, len(es))
					for _, e := range es {
						n := e.Name()
						if e.IsDir() {
							n += "/"
						}
						names = append(names, n)
					}
					return names, err
				}, func(v []string, err error) { done(v, err) })
			}
		},
		"fs.remove": func(r *Realm, a args, done func(any, error)) {
			if fsys, rel, ok := fsFor(r, a.str(0), true, done); ok {
				store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (struct{}, error) {
					return struct{}{}, fsys.Remove(rel)
				}, func(_ struct{}, err error) { done(nil, err) })
			}
		},
		"fetch": func(r *Realm, a args, done func(any, error)) {
			raw := a.str(0)
			u, err := url.Parse(raw)
			if err != nil {
				done(nil, err)
				return
			}
			if err := r.check(perm.Net(u.Hostname())); err != nil {
				done(nil, err)
				return
			}
			if r.rt.rs.o.Fetch == nil {
				done(nil, errors.New("fetch is not available"))
				return
			}
			c := r.rt.rs.o.Fetch(r.owner)
			var o struct {
				SHA256  string `json:"sha256"`
				MaxSize int64  `json:"maxSize"`
			}
			if len(a) > 1 {
				_ = json.Unmarshal(a[1], &o)
			}
			c.Async(r.rt.rs.o.Loop, r.rt.rs.o.Src, raw, fetch.Options{SHA256: o.SHA256, MaxSize: o.MaxSize},
				func(res fetch.Result, err error) {
					if err != nil {
						done(nil, err)
						return
					}
					done(map[string]any{"text": string(res.Body), "sha256": res.SHA256, "fromCache": res.FromCache}, nil)
				})
		},
		"http.request": func(r *Realm, a args, done func(any, error)) {
			var o struct {
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
				Body    string            `json:"body"`
				BodyB64 string            `json:"bodyBase64"` // binary body (api_stdnames_prelude.go)
				MaxSize int64             `json:"maxSize"`
			}
			if len(a) > 1 {
				if err := json.Unmarshal(a[1], &o); err != nil && string(a[1]) != "null" {
					done(nil, fmt.Errorf("http.request: opts: %w", err))
					return
				}
			}
			if u, err := url.Parse(a.str(0)); err == nil { // the same net permission as fetch, before the gate
				if err := r.check(perm.Net(u.Hostname())); err != nil {
					done(nil, err)
					return
				}
			}
			req := fetch.Request{URL: a.str(0), Method: o.Method, Header: o.Headers, MaxSize: o.MaxSize}
			if o.Body != "" {
				req.Body = []byte(o.Body)
			}
			if o.BodyB64 != "" {
				b, err := base64.StdEncoding.DecodeString(o.BodyB64)
				if err != nil || len(b) > 16<<20 {
					done(nil, errors.New("http.request: invalid bodyBase64"))
					return
				}
				req.Body = b
			}
			p := r.owner
			if p.World == "" {
				p.World = r.rt.world
			}
			r.rt.rs.gate().Do(p, req, "", nil, func(res fetch.Response, err error) {
				if err != nil {
					done(nil, err)
					return
				}
				h := map[string]string{}
				for _, x := range res.Headers {
					h[x.Name] = x.Value
				}
				done(map[string]any{"status": res.Status, "reason": res.Reason, "url": res.URL, "ok": res.OK(),
					"headers": h, "cookies": res.Cookies, "text": string(res.Body)}, nil)
			})
		},
		"http.download": func(r *Realm, a args, done func(any, error)) {
			downloadTo(r, a, done, fsFor)
		},
		"perm.request": func(r *Realm, a args, done func(any, error)) {
			if path, ok := strings.CutPrefix(a.str(0), "exec:"); ok {
				// exec:<absolute path> is the player's list of programs (api_exec.go)
				pj, _ := json.Marshal(path)
				wj, _ := json.Marshal(a.str(1))
				r.execAllow(args{pj, wj}, func(v any, err error) {
					if err != nil {
						v = false // a refusal is an answer, as for every other capability
					}
					done(v, nil)
				})
				return
			}
			pm := r.rt.rs.o.Perm
			if pm == nil {
				done(true, nil)
				return
			}
			p := r.owner
			if p.World == "" {
				p.World = r.rt.world
			}
			pm.Request(p, perm.Capability(a.str(0)), a.str(1), func(ok bool) { done(ok, nil) })
		},
	}
}

func (r *Realm) uiOwner() ui.Owner {
	if r.owner.Kind == perm.Extension {
		return ui.Owner("ext:" + r.id)
	}
	return ui.Owner("pkg:" + r.id)
}

func (r *Realm) ownTree(tree string) (string, error) {
	if r.rt.rs.o.UI == nil {
		return "", errors.New("ui is not available")
	}
	if !r.trees[tree] {
		return "", fmt.Errorf("tree %q is not this package's", tree)
	}
	return tree, nil
}

func (r *Realm) subscribe(name string, a args, at int) (any, error) {
	cb, err := a.cb(at)
	if err != nil {
		return nil, err
	}
	cancel := r.rt.rs.bus.Subscribe(r.session(), name, func(ev ...any) {
		_, _ = r.fire(callHandler, "event "+name, cb, ev...)
	})
	r.nextSub++
	h := r.nextSub
	r.subs[h] = cancel
	return h, nil
}

func (r *Realm) unsubscribe(h int) {
	if c, ok := r.subs[h]; ok {
		c()
		delete(r.subs, h)
	}
}

func (r *Realm) timer(a args, repeat bool) (any, error) {
	cb, err := a.cb(1)
	if err != nil {
		return nil, err
	}
	if len(r.timers) >= MaxTimers {
		return nil, fmt.Errorf("a package may hold %d timers", MaxTimers)
	}
	d := time.Duration(a.num(0) * float64(time.Millisecond))
	if d < MinTimer {
		d = MinTimer
	}
	r.nextTimer++
	h := r.nextTimer
	loop := r.rt.rs.o.Loop
	fire := func() {
		if !repeat {
			delete(r.timers, h)
		}
		_, _ = r.fire(callHandler, "timer", cb)
	}
	if repeat {
		r.timers[h] = loop.Every(d, fire)
	} else {
		r.timers[h] = loop.After(d, fire)
	}
	return h, nil
}

// sleep is wpmu.sleep(ms): a promise a loop timer resolves after ms, so `await wpmu.sleep(ms)`
// waits without holding the engine (Lua's wait and wpmu.sleep suspend a coroutine instead; lang/lua
// coro.go). The pending sleeps count against script_max_waits_package for the package and
// script_max_waits for the world; a realm that closes drops its sleeps unsettled.
func (r *Realm) sleep(ms float64, done func(any, error)) error {
	lim := r.rt.rs.limits(r.rt.world)
	if len(r.sleeps) >= lim.MaxWaitsPackage {
		return fmt.Errorf("%d sleeps of this package are already pending (script_max_waits_package)", len(r.sleeps))
	}
	n := 0
	for _, o := range r.rt.realms {
		n += len(o.sleeps)
	}
	if n >= lim.MaxWaits {
		return fmt.Errorf("%d sleeps are already pending in this world (script_max_waits)", n)
	}
	if ms != ms || ms < 0 {
		ms = 0
	}
	d := time.Duration(min(ms, float64(24*time.Hour/time.Millisecond)) * float64(time.Millisecond))
	r.nextTimer++
	h := r.nextTimer
	r.sleeps[h] = r.rt.rs.o.Loop.After(d, func() {
		delete(r.sleeps, h)
		done(nil, nil)
	})
	return nil
}

func (r *Realm) cancelTimer(h int) {
	if id, ok := r.timers[h]; ok {
		r.rt.rs.o.Loop.Stop(id)
		delete(r.timers, h)
	}
}

// addTrigger handles triggers.add({pattern, style, kind, fn, name, group, priority, shots}).
func (r *Realm) addTrigger(a args) (any, error) {
	reg := r.rt.rs.o.Triggers
	if reg == nil {
		return nil, errors.New("triggers are not available")
	}
	var spec struct {
		Pattern  string `json:"pattern"`
		Style    string `json:"style"`
		Kind     string `json:"kind"`
		Name     string `json:"name"`
		Group    string `json:"group"`
		Priority int    `json:"priority"`
		Shots    int    `json:"shots"`
		Nocase   bool   `json:"nocase"`
		Fn       struct {
			CB int `json:"$cb"`
		} `json:"fn"`
	}
	if len(a) < 1 || json.Unmarshal(a[0], &spec) != nil || spec.Fn.CB == 0 {
		return nil, errors.New("add({pattern, fn, ...}): pattern and fn are required")
	}
	kind := trigger.Line
	ck := callHandler
	switch spec.Kind {
	case "", "line":
	case "prompt":
		kind = trigger.Prompt
	case "alias":
		kind, ck = trigger.Alias, callAlias
	default:
		return nil, fmt.Errorf("unknown trigger kind %q", spec.Kind)
	}
	style := spec.Style
	if style == "" {
		style = "regex"
	}
	var fl trigger.Flags
	if spec.Nocase {
		fl |= trigger.CaseInsensitive
	}
	pat := trigger.Pattern{Lang: trigger.LangJS, Style: style, Source: spec.Pattern, Flags: fl}
	multi, err := triggerConds(a[0], kind, &pat)
	if err != nil {
		return nil, err
	}
	cb := spec.Fn.CB
	name := spec.Name
	label := name // what errors and breaches call it
	if label == "" {
		src := spec.Pattern
		if len(src) > 40 {
			src = src[:40] + "..."
		}
		label = fmt.Sprintf("(unnamed: %s)", src)
	}
	callName := "trigger " + label
	d := trigger.Def{
		Owner: trigger.Principal("js:" + r.id), Kind: kind, World: r.rt.world, Name: name, Group: spec.Group,
		Priority: spec.Priority, Shots: spec.Shots, Enabled: true,
		Pattern: pat, Multi: multi,
		Handler: func(c *trigger.Context) {
			if kind == trigger.Alias && !r.may("input") {
				return
			}
			prev := r.cur
			r.cur = c
			defer func() { r.cur = prev }()
			line := ""
			if c.Input != nil {
				line = *c.Input
			} else if c.Cursor != nil {
				line = c.Cursor.Text()
			}
			// {"all":..,"groups":..,"line":..,"named":..,"open":true}: the keys encoding/json gives the event, in order
			b := make([]byte, 0, 192)
			b = append(b, `[{`...)
			if c.Match.Multi != nil {
				b = append(b, `"all":[`...)
				for i, g := range c.Match.Multi {
					if i > 0 {
						b = append(b, ',')
					}
					b = appendJSONStrings(b, g)
				}
				b = append(b, `],`...)
			}
			b = append(b, `"groups":`...)
			b = appendJSONStrings(b, c.Match.Groups)
			b = append(b, `,"line":`...)
			b = appendJSONString(b, line)
			b = append(b, `,"named":`...)
			b = appendJSONStringMap(b, c.Match.Named)
			if c.Match.Open {
				b = append(b, `,"open":true`...)
			}
			b = append(b, `}]`...)
			res, err := r.fireJSON(ck, callName, cb, string(b))
			if err == nil && c.Input != nil && res != "" {
				var s string
				if json.Unmarshal([]byte(res), &s) == nil {
					*c.Input = s
				}
			}
		},
	}
	id, err := reg.Add(d)
	if err != nil {
		return nil, err
	}
	r.nextDef++
	h := r.nextDef
	r.defs[h] = id
	return h, nil
}

// triggerConds reads a trigger spec's colour and multi-condition options (trigger package, and.go
// and color.go): color ({fg, bg} or "fg:..,bg:.."; instead of pattern), and (the other conditions
// of an AND trigger: {pattern, style, nocase} or {color}), delta (lines after the first condition's
// line the rest may match on) and fireLength (lines the trigger keeps firing on after a match).
func triggerConds(raw json.RawMessage, kind trigger.Kind, pat *trigger.Pattern) (*trigger.Multi, error) {
	var spec struct {
		Color      json.RawMessage   `json:"color"`
		And        []json.RawMessage `json:"and"`
		Delta      int               `json:"delta"`
		FireLength int               `json:"fireLength"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, fmt.Errorf("add: %v", err)
	}
	lineKind := kind == trigger.Line || kind == trigger.Prompt
	if !lineKind && (len(spec.Color) > 0 || len(spec.And) > 0 || spec.Delta != 0 || spec.FireLength != 0) {
		return nil, errors.New("add: color, and, delta and fireLength are for line and prompt triggers")
	}
	if len(spec.Color) > 0 && string(spec.Color) != "null" {
		if pat.Source != "" {
			return nil, errors.New("add: give pattern or color, not both (put the other in and)")
		}
		c, err := jsColorCond(spec.Color)
		if err != nil {
			return nil, err
		}
		pat.Style, pat.Source = "color", c.String()
	} else if pat.Source == "" {
		return nil, errors.New("add({pattern, fn, ...}): pattern and fn are required")
	}
	if spec.Delta < 0 || spec.FireLength < 0 {
		return nil, errors.New("add: delta and fireLength must not be negative")
	}
	if len(spec.And) > 64 {
		return nil, errors.New("add: and has more than 64 conditions")
	}
	if len(spec.And) == 0 && spec.FireLength == 0 {
		return nil, nil
	}
	m := &trigger.Multi{Delta: spec.Delta, Lines: spec.FireLength}
	for _, c := range spec.And {
		var cs struct {
			Pattern string          `json:"pattern"`
			Style   string          `json:"style"`
			Nocase  bool            `json:"nocase"`
			Color   json.RawMessage `json:"color"`
		}
		if err := json.Unmarshal(c, &cs); err != nil {
			return nil, fmt.Errorf("add: and: %v", err)
		}
		p := trigger.Pattern{Lang: trigger.LangJS, Style: cs.Style, Source: cs.Pattern}
		if p.Style == "" {
			p.Style = "regex"
		}
		if cs.Nocase {
			p.Flags |= trigger.CaseInsensitive
		}
		if len(cs.Color) > 0 && string(cs.Color) != "null" {
			cc, err := jsColorCond(cs.Color)
			if err != nil {
				return nil, err
			}
			p.Style, p.Source = "color", cc.String()
		} else if p.Source == "" {
			return nil, errors.New("add: every condition of and needs a pattern or a color")
		}
		if _, err := (Matcher{}).Compile(p); err != nil {
			return nil, fmt.Errorf("add: and: %v", err)
		}
		m.Patterns = append(m.Patterns, p)
	}
	return m, nil
}

// statsJSON is the object wpmu.stats() returns: per kind {total, temp, active}, and for triggers
// patterns {total, active}.
func statsJSON(ps trigger.ProfileStats) map[string]any {
	row := func(s trigger.Stats) map[string]any {
		return map[string]any{"total": s.Total, "temp": s.Temp, "active": s.Active}
	}
	tr := row(ps.Triggers)
	tr["patterns"] = map[string]any{"total": ps.Triggers.Patterns, "active": ps.Triggers.ActivePatterns}
	return map[string]any{"triggers": tr, "aliases": row(ps.Aliases), "timers": row(ps.Timers),
		"keys": row(ps.Keys), "scripts": row(ps.Scripts)}
}

// jsColorCond reads {fg, bg} (each null, "ignore", "default", 0-255 or "#rrggbb") or the text form.
func jsColorCond(raw json.RawMessage) (trigger.ColorCond, error) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return trigger.ParseColorCond(s)
	}
	var sides struct {
		Fg any `json:"fg"`
		Bg any `json:"bg"`
	}
	if err := json.Unmarshal(raw, &sides); err != nil {
		return trigger.ColorCond{}, errors.New("add: color must be {fg, bg} or \"fg:..,bg:..\"")
	}
	side := func(v any) (trigger.ColorSel, error) {
		switch x := v.(type) {
		case nil:
			return trigger.ColorSel{}, nil
		case float64:
			return trigger.ParseColorSel(strconv.FormatFloat(x, 'f', -1, 64))
		case string:
			return trigger.ParseColorSel(x)
		}
		return trigger.ColorSel{}, errors.New("add: a colour is null, \"ignore\", \"default\", 0-255 or \"#rrggbb\"")
	}
	var c trigger.ColorCond
	var err error
	if c.Fg, err = side(sides.Fg); err != nil {
		return c, err
	}
	if c.Bg, err = side(sides.Bg); err != nil {
		return c, err
	}
	return c, c.Valid()
}
